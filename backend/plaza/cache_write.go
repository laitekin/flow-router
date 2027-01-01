package plaza

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/storage"
)

// 大缓存写的判断结果。
const (
	CacheSwitched = "switch"  // 同一段对话刚刚还读得到缓存，这次一点都没读到：换号池了
	CacheMaybe    = "maybe"   // 会话编号变了，但上下文几乎一样长，也没读到缓存
	CacheChanged  = "changed" // 开头还读得到，说明号池没换，是请求内容或设置变了
	CacheShrunk   = "shrunk"  // 上下文突然变短：压缩了对话或另起了一段
	CacheExpired  = "expired" // 隔太久，缓存自然过期
	CacheNew      = "new"     // 之前没有可以对照的缓存
)

const (
	defaultCacheWriteTokens = 100_000
	minCacheWriteTokens     = 10_000
	cacheTTLShort           = 5 * time.Minute
	cacheTTLLong            = time.Hour
	// 读到的比这还少，等于没读到
	cacheReadNothing = 1024
	// 上下文缩到上次的七成以下，就不是同一段内容了
	cacheShrinkRatio = 0.7

	cacheScanOverlap  = 10 * time.Minute // sub2api 是请求结束后才记账的，往回多看一点
	cacheScanBackfill = 7 * 24 * time.Hour
	cacheScanPages    = 40
	cacheScanPageSize = 500
	// 更早的只进列表，不推送：第一次扫描会翻出好几天前的
	cacheNotifyWithin = 2 * time.Hour
)

// usageRow sub2api 的一条用量，只取判断要用的字段。
type usageRow struct {
	ID             int64     `json:"id"`
	UserID         int64     `json:"user_id"`
	APIKeyID       int64     `json:"api_key_id"`
	Model          string    `json:"model"`
	SessionID      string    `json:"session_id"`
	InputTokens    int       `json:"input_tokens"`
	WriteTokens    int       `json:"cache_creation_tokens"`
	Write5m        int       `json:"cache_creation_5m_tokens"`
	Write1h        int       `json:"cache_creation_1h_tokens"`
	ReadTokens     int       `json:"cache_read_tokens"`
	OutputTokens   int       `json:"output_tokens"`
	FirstTokenMS   *int64    `json:"first_token_ms"`
	IPAddress      string    `json:"ip_address"`
	WriteCost      float64   `json:"cache_creation_cost"`
	ReadCost       float64   `json:"cache_read_cost"`
	TotalCost      float64   `json:"total_cost"`
	ActualCost     float64   `json:"actual_cost"`
	RateMultiplier float64   `json:"rate_multiplier"`
	SubscriptionID *int64    `json:"subscription_id"`
	DurationMS     int64     `json:"duration_ms"`
	CreatedAt      time.Time `json:"created_at"`
	User           struct {
		Email    string `json:"email"`
		Username string `json:"username"`
	} `json:"user"`
}

func (r *usageRow) context() int { return r.InputTokens + r.WriteTokens + r.ReadTokens }
func (r *usageRow) cached() int  { return r.WriteTokens + r.ReadTokens }
func (r *usageRow) startedAt() time.Time {
	return r.CreatedAt.Add(-time.Duration(r.DurationMS) * time.Millisecond)
}

// ttl 这条请求写下的缓存能留多久；只读没写时看不出来，返回 0。
// 两种都有时看哪种写得多：按短的算宁可少判，也不把自然过期的算成换号池。
func (r *usageRow) ttl() time.Duration {
	switch {
	case r.Write1h > r.Write5m:
		return cacheTTLLong
	case r.Write5m > 0:
		return cacheTTLShort
	}
	return 0
}

type cacheVerdict struct {
	kind     string
	previous *usageRow
}

// judgeCacheWrite 判断 rows[at] 为什么重写缓存。rows 按时间从早到晚。
func judgeCacheWrite(rows []usageRow, at int) cacheVerdict {
	cur := &rows[at]
	var (
		best, bigger, expired *usageRow // 同一段对话里可以对照的 / 比现在长得多的 / 已经过期的
		cousin                *usageRow // 别的会话里，上下文几乎一样长的
	)
	for i := at - 1; i >= 0; i-- {
		prev := &rows[i]
		if prev.UserID != cur.UserID || prev.APIKeyID != cur.APIKeyID || prev.Model != cur.Model || prev.cached() == 0 {
			continue
		}
		// 还没结束的请求写的缓存，这次用不上
		if prev.CreatedAt.After(cur.startedAt()) {
			continue
		}
		alive := cur.startedAt().Sub(prev.startedAt()) <= cacheLifetime(rows, i)
		similar := float64(prev.cached())*cacheShrinkRatio <= float64(cur.context())
		if prev.SessionID != cur.SessionID {
			if cousin == nil && alive && similar && float64(prev.cached()) >= cacheShrinkRatio*float64(cur.context()) {
				cousin = prev
			}
			continue
		}
		if !alive {
			if expired == nil {
				expired = prev
			}
			break
		}
		if !similar {
			// 再往前是压缩之前的内容，和现在没关系
			bigger = prev
			break
		}
		if best == nil || prev.cached() > best.cached() {
			best = prev
		}
	}
	nothing := cur.ReadTokens < cacheReadNothing
	switch {
	// 同一会话里还会有小的子任务请求，太小的不能当作上一次
	case best != nil && best.cached() >= cur.context()/4:
		if nothing {
			return cacheVerdict{CacheSwitched, best}
		}
		return cacheVerdict{CacheChanged, best}
	case bigger != nil:
		return cacheVerdict{CacheShrunk, bigger}
	case cousin != nil && nothing:
		return cacheVerdict{CacheMaybe, cousin}
	case expired != nil:
		return cacheVerdict{CacheExpired, expired}
	}
	return cacheVerdict{CacheNew, nil}
}

// cacheLifetime 第 i 条请求的缓存能留多久：自己没写就看同一段对话最近一次写的是哪种。
func cacheLifetime(rows []usageRow, i int) time.Duration {
	row := &rows[i]
	for ; i >= 0; i-- {
		r := &rows[i]
		if r.UserID == row.UserID && r.APIKeyID == row.APIKeyID && r.Model == row.Model && r.SessionID == row.SessionID && r.ttl() > 0 {
			return r.ttl()
		}
	}
	return cacheTTLShort
}

// readPrice 这个模型读缓存的单价：优先用最近真实扣过的，没有再用价目表。
func (s *Service) readPrice(rows []usageRow, at int) float64 {
	for i := at; i >= 0; i-- {
		if r := &rows[i]; r.Model == rows[at].Model && r.ReadTokens > 0 && r.ReadCost > 0 {
			return r.ReadCost / float64(r.ReadTokens)
		}
	}
	for i := at + 1; i < len(rows); i++ {
		if r := &rows[i]; r.Model == rows[at].Model && r.ReadTokens > 0 && r.ReadCost > 0 {
			return r.ReadCost / float64(r.ReadTokens)
		}
	}
	if s.listPrice != nil {
		p := s.listPrice(rows[at].Model)
		return cmp.Or(p.CacheRead, p.Input*0.1)
	}
	return 0
}

func (s *Service) cacheWriteEvent(rows []usageRow, at int, group *UserGroup) storage.CacheWriteEvent {
	row := &rows[at]
	verdict := judgeCacheWrite(rows, at)
	multiplier := row.RateMultiplier
	if row.TotalCost > 0 {
		multiplier = row.ActualCost / row.TotalCost
	}
	e := storage.CacheWriteEvent{
		UsageID: row.ID, GroupID: group.ID, GroupName: group.Name, UserID: row.UserID, UserEmail: cmp.Or(row.User.Email, row.User.Username),
		Model: row.Model, OccurredAt: row.CreatedAt, WriteTokens: row.WriteTokens, ReadTokens: row.ReadTokens,
		Charged: row.WriteCost * multiplier, Subscription: row.SubscriptionID != nil, Verdict: verdict.kind, Status: storage.CacheWriteSkipped,
	}
	if prev := verdict.previous; prev != nil {
		e.PreviousTokens = prev.cached()
		e.GapSeconds = int(max(0, row.startedAt().Sub(prev.CreatedAt)).Seconds())
	}
	switch verdict.kind {
	case CacheSwitched, CacheMaybe, CacheChanged:
		// 比上次多出来的是新内容，本来就要写，不算多扣
		e.LostTokens = max(0, min(e.PreviousTokens-row.ReadTokens, row.WriteTokens))
		unit := row.WriteCost/float64(row.WriteTokens) - s.readPrice(rows, at)
		e.Suggested = math.Round(max(0, float64(e.LostTokens)*unit*multiplier)*100) / 100
	}
	// 订阅用户扣的是额度，补余额没有意义
	if (verdict.kind == CacheSwitched || verdict.kind == CacheMaybe) && !e.Subscription && e.Suggested > 0 {
		e.Status = storage.CacheWritePending
	}
	return e
}

// ---- 扫描 ----

type cacheNotifier func(ctx context.Context, msg notify.Message) error

// UseCacheWrites 接上大缓存写的存储和通知。
func (s *Service) UseCacheWrites(repo *storage.CacheWrites, send cacheNotifier) {
	s.cacheWrites, s.cacheNotify = repo, send
}

var cacheWatchDefault = regexp.MustCompile(`(?i)max`)

func (s *Service) cacheSite() (string, error) {
	site, err := s.sites.Get()
	if err != nil {
		return "", err
	}
	if site == nil || s.cacheWrites == nil {
		return "", ErrNotConfigured
	}
	return site.BaseURL, nil
}

// cacheWatch 读设置；第一次用时默认盯名字里带 max 的 Claude 分组。
func (s *Service) cacheWatch(ctx context.Context, site string, groups []UserGroup) (*storage.CacheWriteWatch, error) {
	w, err := s.cacheWrites.Watch(site)
	if err != nil || w != nil {
		return w, err
	}
	ids := []int64{}
	for _, g := range groups {
		if g.Active && g.Platform == "anthropic" && cacheWatchDefault.MatchString(g.Name) {
			ids = append(ids, g.ID)
		}
	}
	raw, _ := json.Marshal(ids)
	w = &storage.CacheWriteWatch{SiteURL: site, GroupsJSON: string(raw), MinTokens: defaultCacheWriteTokens}
	return w, s.cacheWrites.SaveWatch(w)
}

func watchedGroups(w *storage.CacheWriteWatch) []int64 {
	ids := []int64{}
	_ = json.Unmarshal([]byte(w.GroupsJSON), &ids)
	return ids
}

// ScanCacheWrites 看一遍新的用量，把大缓存写记下来并提醒。
func (s *Service) ScanCacheWrites(ctx context.Context) {
	site, err := s.cacheSite()
	if err != nil {
		if !errors.Is(err, ErrNotConfigured) {
			s.log.Warn("cache writes: read site", "err", err)
		}
		return
	}
	if err := s.scanCacheWrites(ctx, site); err != nil {
		s.log.Warn("cache writes: scan failed", "err", err)
	}
}

func (s *Service) scanCacheWrites(ctx context.Context, site string) error {
	s.cacheScanMu.Lock()
	defer s.cacheScanMu.Unlock()
	groups, err := s.UserGroups(ctx)
	if err != nil {
		return err
	}
	w, err := s.cacheWatch(ctx, site, groups)
	if err != nil {
		return err
	}
	now := s.now()
	since := now.Add(-cacheScanBackfill)
	if w.ScannedAt != nil && w.ScannedAt.Add(-cacheScanOverlap).After(since) {
		since = w.ScannedAt.Add(-cacheScanOverlap)
	}
	events := []storage.CacheWriteEvent{}
	for _, id := range watchedGroups(w) {
		at := slices.IndexFunc(groups, func(g UserGroup) bool { return g.ID == id })
		if at < 0 {
			continue // 分组已经删了
		}
		found, err := s.groupCacheWrites(ctx, &groups[at], since, w.MinTokens)
		if err != nil {
			_ = s.cacheWrites.SetScanned(w.ID, nil, err.Error())
			return err
		}
		events = append(events, found...)
	}
	for i := range events {
		events[i].SiteURL = site
	}
	added, err := s.cacheWrites.AddNew(events)
	// 已经存下的先提醒：下一轮它们就不算新的了
	s.announceCacheWrites(ctx, added, now)
	if err != nil {
		return err
	}
	return s.cacheWrites.SetScanned(w.ID, &now, "")
}

func (s *Service) groupCacheWrites(ctx context.Context, group *UserGroup, since time.Time, minTokens int) ([]storage.CacheWriteEvent, error) {
	// 要对照之前的缓存，所以再往前多看一个缓存有效期
	rows, err := s.usageSince(ctx, group.ID, since.Add(-cacheTTLLong-cacheScanOverlap))
	if err != nil {
		return nil, err
	}
	out := []storage.CacheWriteEvent{}
	for i := range rows {
		if rows[i].WriteTokens >= minTokens && rows[i].CreatedAt.After(since) {
			out = append(out, s.cacheWriteEvent(rows, i, group))
		}
	}
	return out, nil
}

// usageSince 一个分组（0 表示全部）从某个时间起的用量，按时间从早到晚。
func (s *Service) usageSince(ctx context.Context, groupID int64, since time.Time) ([]usageRow, error) {
	q := url.Values{
		"start_date": {since.UTC().Format("2006-01-02")}, "timezone": {"UTC"},
		"page_size": {strconv.Itoa(cacheScanPageSize)}, "sort_by": {"created_at"}, "sort_order": {"desc"},
	}
	if groupID > 0 {
		q.Set("group_id", strconv.FormatInt(groupID, 10))
	}
	byID := map[int64]usageRow{} // 翻页期间有新记录进来，同一条会出现两次
	for page := 1; ; page++ {
		if page > cacheScanPages {
			return nil, fmt.Errorf("分组 %d 的用量太多，%d 页还没看完", groupID, cacheScanPages)
		}
		q.Set("page", strconv.Itoa(page))
		data, err := s.read(ctx, "/usage?"+q.Encode())
		if err != nil {
			return nil, err
		}
		var got struct {
			Items []usageRow `json:"items"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			return nil, fmt.Errorf("解析用量：%w", err)
		}
		done := len(got.Items) < cacheScanPageSize
		for _, row := range got.Items {
			if row.CreatedAt.Before(since) {
				done = true
				continue
			}
			byID[row.ID] = row
		}
		if done {
			break
		}
	}
	rows := make([]usageRow, 0, len(byID))
	for _, row := range byID {
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b usageRow) int { return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID)) })
	return rows, nil
}

var cacheVerdictText = map[string]string{
	CacheSwitched: "换号池，缓存全没读到", CacheMaybe: "可能换号池，会话编号也变了",
}

func (s *Service) announceCacheWrites(ctx context.Context, events []storage.CacheWriteEvent, now time.Time) {
	var lines []string
	total := 0.0
	for _, e := range events {
		if e.Status != storage.CacheWritePending || now.Sub(e.OccurredAt) > cacheNotifyWithin {
			continue
		}
		total += e.Suggested
		lines = append(lines, fmt.Sprintf("**%s** 建议补 $%.2f\n%s · %s · 重写了 %.1f 万 token，%s",
			e.UserEmail, e.Suggested, e.OccurredAt.Local().Format("01-02 15:04"), e.Model, float64(e.LostTokens)/10000, cacheVerdictText[e.Verdict]))
	}
	if len(lines) == 0 || s.cacheNotify == nil {
		return
	}
	msg := notify.Message{
		Event:   storage.EventCacheWrite,
		Subject: fmt.Sprintf("【大缓存写】%d 笔待处理，建议共补 $%.2f", len(lines), total),
		Body:    strings.Join(lines, "\n\n") + "\n\n到后台「大缓存写」里处理。",
	}
	if err := s.cacheNotify(ctx, msg); err != nil {
		s.log.Warn("cache writes: notify failed", "err", err)
	}
}

// ---- 查看和处理 ----

type CacheWriteSettings struct {
	Groups    []int64    `json:"groups"`
	MinTokens int        `json:"min_tokens"`
	ScannedAt *time.Time `json:"scanned_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type CacheWriteList struct {
	Items    []storage.CacheWriteEvent `json:"items"`
	Settings *CacheWriteSettings       `json:"settings"` // 还没扫描过就是空的
}

var cacheWriteViews = map[string][]string{
	"pending": {storage.CacheWritePending, storage.CacheWriteCrediting},
	"handled": {storage.CacheWriteCredited, storage.CacheWriteIgnored},
	"skipped": {storage.CacheWriteSkipped},
}

func (s *Service) CacheWrites(view string) (*CacheWriteList, error) {
	statuses, ok := cacheWriteViews[view]
	if !ok {
		return nil, &InputError{"没有这种列表"}
	}
	site, err := s.cacheSite()
	if err != nil {
		return nil, err
	}
	list, err := s.cacheWrites.List(site, statuses, 300)
	if err != nil {
		return nil, err
	}
	w, err := s.cacheWrites.Watch(site)
	if err != nil {
		return nil, err
	}
	out := &CacheWriteList{Items: list}
	if w != nil {
		out.Settings = &CacheWriteSettings{Groups: watchedGroups(w), MinTokens: w.MinTokens, ScannedAt: w.ScannedAt, Error: w.Error}
	}
	return out, nil
}

// CacheWriteSummary 给侧栏和弹窗用。没连接 sub2api 就是零。
func (s *Service) CacheWriteSummary() (storage.CacheWriteSummary, error) {
	site, err := s.cacheSite()
	if errors.Is(err, ErrNotConfigured) {
		return storage.CacheWriteSummary{}, nil
	}
	if err != nil {
		return storage.CacheWriteSummary{}, err
	}
	return s.cacheWrites.Summary(site)
}

// SaveCacheWriteSettings 改了盯的分组或门槛，就从头再看一遍最近几天。
func (s *Service) SaveCacheWriteSettings(ctx context.Context, groups []int64, minTokens int) error {
	if minTokens < minCacheWriteTokens || minTokens > 2_000_000 {
		return &InputError{"门槛要在 1 万到 200 万 token 之间"}
	}
	site, err := s.cacheSite()
	if err != nil {
		return err
	}
	s.cacheScanMu.Lock()
	defer s.cacheScanMu.Unlock()
	w, err := s.cacheWrites.Watch(site)
	if err != nil {
		return err
	}
	if w == nil {
		w = &storage.CacheWriteWatch{SiteURL: site}
	}
	if groups == nil {
		groups = []int64{}
	}
	raw, _ := json.Marshal(groups)
	w.GroupsJSON, w.MinTokens, w.ScannedAt, w.Error = string(raw), minTokens, nil, ""
	return s.cacheWrites.SaveWatch(w)
}

// cacheCreditMark 写进余额记录的备注里，用来查有没有补过。
func cacheCreditMark(e *storage.CacheWriteEvent) string {
	return fmt.Sprintf("缓存补偿#%d", e.UsageID)
}

// CreditCacheWrite 给用户补余额。同一条只会补一次：中途断了可以放心再点。
func (s *Service) CreditCacheWrite(ctx context.Context, id uint, amount float64) (*storage.CacheWriteEvent, error) {
	if !(amount > 0) || amount > 1000 {
		return nil, &InputError{"金额要在 0 到 1000 美元之间"}
	}
	site, err := s.cacheSite()
	if err != nil {
		return nil, err
	}
	e, err := s.cacheWrites.Find(site, id)
	if err != nil {
		return nil, &InputError{"找不到这条记录"}
	}
	from := e.Status
	switch from {
	case storage.CacheWriteCredited:
		return nil, &InputError{fmt.Sprintf("这条已经补过 $%.2f 了", e.Credited)}
	case storage.CacheWriteCrediting:
		// 上次没得到回音：先去余额记录里查，没有才再补，而且只能按原来的金额
		done, err := s.cacheCreditRecorded(ctx, e)
		if err != nil {
			return nil, err
		}
		if done {
			return s.finishCacheCredit(site, id)
		}
		amount = e.Credited
	default:
		moved, err := s.cacheWrites.Move(id, []string{storage.CacheWritePending, storage.CacheWriteSkipped, storage.CacheWriteIgnored},
			map[string]any{"status": storage.CacheWriteCrediting, "credited": amount, "error": ""})
		if err != nil {
			return nil, err
		}
		if !moved {
			return nil, &InputError{"这条刚被处理过，请刷新"}
		}
	}
	edit := BalanceEdit{Amount: amount, Operation: "add", Notes: fmt.Sprintf("%s %s %s", cacheCreditMark(e), e.OccurredAt.Local().Format("01-02 15:04"), e.Model)}
	if _, err := s.AdjustBalance(ctx, e.UserID, edit, fmt.Sprintf("cache-write-%d-%d", e.ID, e.UsageID)); err != nil {
		var remote *RemoteError
		updates := map[string]any{"error": err.Error()}
		// 只有明确被拒绝才退回去；断线、超时、对方出错都可能已经补上了
		if !errors.As(err, &remote) || remote.Status < http.StatusInternalServerError {
			updates["status"], updates["credited"] = from, 0
		}
		if from == storage.CacheWriteCrediting {
			delete(updates, "status")
			delete(updates, "credited")
		}
		if _, saveErr := s.cacheWrites.Move(id, []string{storage.CacheWriteCrediting}, updates); saveErr != nil {
			s.log.Error("cache writes: save credit failure", "id", id, "err", saveErr)
		}
		return nil, err
	}
	return s.finishCacheCredit(site, id)
}

func (s *Service) finishCacheCredit(site string, id uint) (*storage.CacheWriteEvent, error) {
	if _, err := s.cacheWrites.Move(id, []string{storage.CacheWriteCrediting},
		map[string]any{"status": storage.CacheWriteCredited, "handled_at": s.now(), "error": ""}); err != nil {
		return nil, err
	}
	return s.cacheWrites.Find(site, id)
}

func (s *Service) cacheCreditRecorded(ctx context.Context, e *storage.CacheWriteEvent) (bool, error) {
	data, err := s.UserBalanceHistory(ctx, e.UserID, url.Values{"page_size": {"200"}})
	if err != nil {
		return false, err
	}
	var got struct {
		Items []struct {
			Notes string `json:"notes"`
		} `json:"items"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		return false, fmt.Errorf("解析余额记录：%w", err)
	}
	for _, item := range got.Items {
		if item.Notes == cacheCreditMark(e) || strings.HasPrefix(item.Notes, cacheCreditMark(e)+" ") {
			return true, nil
		}
	}
	return false, nil
}

// IgnoreCacheWrite 决定不补，或者反悔放回待处理。
func (s *Service) IgnoreCacheWrite(id uint, ignored bool) error {
	site, err := s.cacheSite()
	if err != nil {
		return err
	}
	if _, err := s.cacheWrites.Find(site, id); err != nil {
		return &InputError{"找不到这条记录"}
	}
	from, updates := []string{storage.CacheWriteIgnored}, map[string]any{"status": storage.CacheWritePending, "handled_at": nil}
	if ignored {
		from, updates = []string{storage.CacheWritePending}, map[string]any{"status": storage.CacheWriteIgnored, "handled_at": s.now()}
	}
	moved, err := s.cacheWrites.Move(id, from, updates)
	if err == nil && !moved {
		return &InputError{"这条刚被处理过，请刷新"}
	}
	return err
}
