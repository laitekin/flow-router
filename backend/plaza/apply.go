package plaza

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

// ErrChanged 预览之后 sub2api 那边又变了，或者要撤销的内容后来又改过。
var ErrChanged = errors.New("sub2api 里的设置刚刚被改过，请重新预览")

const applyTimeout = 60 * time.Second

// Change 一次修改的记录。
type Change struct {
	ID        uint          `json:"id"`
	Status    string        `json:"status"`
	Error     string        `json:"error,omitempty"`
	RevertsID *uint         `json:"reverts_id,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
	Groups    []ChangeGroup `json:"groups"`
}

// ChangeGroup 一个分组改了什么。Before 是改之前的原值，撤销时原样写回。
type ChangeGroup struct {
	GroupID int64          `json:"group_id"`
	Name    string         `json:"name"`
	Lines   []PlanLine     `json:"lines"`
	Done    bool           `json:"done"`
	Before  map[string]any `json:"before,omitempty"`
	After   map[string]any `json:"after,omitempty"`
}

// Preview 只计算，不写入。
func (s *Service) Preview(ctx context.Context, edits Edits) (*Plan, error) {
	_, p, err := s.plan(ctx, edits)
	return p, err
}

// plan 用刚从 sub2api 读到的值计算。
func (s *Service) plan(ctx context.Context, edits Edits) (*client, *Plan, error) {
	c, err := s.client()
	if err != nil {
		return nil, nil, err
	}
	cat, err := s.load(ctx, true)
	if err != nil {
		return nil, nil, err
	}
	defaults := map[string]*Pricing{}
	for _, e := range edits.Models {
		if e.Price == nil && !e.ResetPrice {
			continue
		}
		key := canonical(e.Model)
		if _, ok := defaults[key]; ok {
			continue
		}
		raw, err := c.defaultPrice(ctx, e.Model)
		if err != nil {
			return nil, nil, err
		}
		defaults[key], _ = raw.split()
	}
	p, err := plan(cat.groups, defaults, edits)
	return c, p, err
}

// Apply 写入 sub2api。fingerprint 必须是这次预览的，保证写进去的就是看到的。
func (s *Service) Apply(ctx context.Context, edits Edits, fingerprint string) (*Change, error) {
	// 写到一半不能因为浏览器关了就停下
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyTimeout)
	defer cancel()
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	c, p, err := s.plan(ctx, edits)
	if err != nil {
		return nil, err
	}
	if p.Fingerprint != fingerprint {
		return nil, ErrChanged
	}
	groups := make([]ChangeGroup, 0, len(p.Groups))
	for _, g := range p.Groups {
		groups = append(groups, ChangeGroup{GroupID: g.GroupID, Name: g.Name, Lines: g.Lines, Before: g.before, After: g.patch})
	}
	return s.write(ctx, c, groups, nil)
}

// write 先落库再写入，写完重新读一遍核对。
func (s *Service) write(ctx context.Context, c *client, groups []ChangeGroup, reverts *uint) (*Change, error) {
	record := &storage.Sub2APIChange{Status: storage.Sub2APIChangePending, SiteURL: c.baseURL, RevertsID: reverts}
	save := func() error {
		raw, err := json.Marshal(groups)
		if err != nil {
			return err
		}
		record.GroupsJSON = string(raw)
		return s.changes.Save(record)
	}
	if err := save(); err != nil {
		return nil, fmt.Errorf("没有修改：记录原来的设置失败：%w", err)
	}

	var problem error
	done := 0
	for i := range groups {
		if err := c.updateGroup(ctx, groups[i].GroupID, groups[i].After); err != nil {
			problem = fmt.Errorf("「%s」没有改成功：%w", groups[i].Name, err)
			break
		}
		groups[i].Done = true
		done++
	}
	// 以 sub2api 实际保存的为准：核对，并作为以后撤销时的比较依据
	if done > 0 {
		if err := s.confirm(ctx, c, groups); err != nil && problem == nil {
			problem = err
		}
	}
	switch {
	case done == 0:
		record.Status = storage.Sub2APIChangeFailed
	case done < len(groups):
		record.Status = storage.Sub2APIChangePartial
	default:
		record.Status = storage.Sub2APIChangeApplied
	}
	if problem != nil {
		record.Error = problem.Error()
	}
	if err := save(); err != nil {
		s.log.Error("plaza: sub2api was changed but the record could not be updated", "change", record.ID, "err", err)
	}
	s.dropProfit()
	if _, err := s.load(ctx, true); err != nil {
		s.log.Warn("plaza: refresh after a change failed", "err", err)
	}
	return changeView(record)
}

func (s *Service) confirm(ctx context.Context, c *client, groups []ChangeGroup) error {
	fresh, err := c.groups(ctx)
	if err != nil {
		return fmt.Errorf("已经写入，但没能重新读取核对：%w", err)
	}
	byID := map[int64]*adminGroup{}
	for i := range fresh {
		byID[fresh[i].ID] = &fresh[i]
	}
	var wrong []string
	for i := range groups {
		g := &groups[i]
		now := byID[g.GroupID]
		if !g.Done || now == nil {
			continue
		}
		current := now.fields()
		for field, want := range g.After {
			if !matches(want, current[field]) {
				wrong = append(wrong, g.Name)
			}
			g.After[field] = current[field]
		}
	}
	if len(wrong) > 0 {
		return fmt.Errorf("sub2api 保存的内容和提交的不一样，请检查：%s", strings.Join(wrong, "、"))
	}
	return nil
}

// Revert 把一次修改涉及的设置写回原来的值。之后又改过的不动，免得盖掉新的修改。
func (s *Service) Revert(ctx context.Context, id uint) (*Change, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyTimeout)
	defer cancel()
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	record, err := s.changes.Find(id)
	if err != nil {
		return nil, &InputError{"找不到这条修改记录"}
	}
	if record.Status == storage.Sub2APIChangeReverted || record.Status == storage.Sub2APIChangeFailed {
		return nil, &InputError{"这次修改没有可以撤销的内容"}
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	if c.baseURL != record.SiteURL {
		return nil, &InputError{"这次修改是在另一个 sub2api 上做的"}
	}
	var old []ChangeGroup
	if err := json.Unmarshal([]byte(record.GroupsJSON), &old); err != nil {
		return nil, fmt.Errorf("修改记录读不出来：%w", err)
	}
	fresh, err := c.groups(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*adminGroup{}
	for i := range fresh {
		byID[fresh[i].ID] = &fresh[i]
	}
	var groups []ChangeGroup
	for _, g := range old {
		now := byID[g.GroupID]
		if now == nil {
			if g.Done {
				return nil, &InputError{fmt.Sprintf("分组「%s」已经不存在了，不能撤销", g.Name)}
			}
			continue
		}
		current := now.fields()
		if !unchanged(g.After, current) {
			if !g.Done {
				continue // 当时就没写进去
			}
			return nil, &InputError{fmt.Sprintf("「%s」在这之后又改过，不能直接撤销，请手动修改", g.Name)}
		}
		lines := make([]PlanLine, 0, len(g.Lines))
		for _, l := range g.Lines {
			if l.Before == "" {
				lines = append(lines, PlanLine{Title: "撤销「" + l.Title + "」", After: l.After})
			} else {
				lines = append(lines, PlanLine{Title: l.Title, Before: l.After, After: l.Before})
			}
		}
		groups = append(groups, ChangeGroup{GroupID: g.GroupID, Name: g.Name, Lines: lines, Before: pick(current, g.Before), After: g.Before})
	}
	if len(groups) == 0 {
		return nil, &InputError{"这次修改没有可以撤销的内容"}
	}
	change, err := s.write(ctx, c, groups, &record.ID)
	if err != nil {
		return nil, err
	}
	if change.Status == storage.Sub2APIChangeApplied {
		record.Status = storage.Sub2APIChangeReverted
		if err := s.changes.Save(record); err != nil {
			s.log.Error("plaza: reverted, but the old record could not be marked", "change", record.ID, "err", err)
		}
	}
	return change, nil
}

// pick 取 current 里和 like 同名的几项。
func pick(current, like map[string]any) map[string]any {
	out := make(map[string]any, len(like))
	for field := range like {
		out[field] = current[field]
	}
	return out
}

// unchanged recorded 里的每一项，现在是不是还是那个值。
func unchanged(recorded, current map[string]any) bool {
	for field, value := range recorded {
		if !matches(value, current[field]) {
			return false
		}
	}
	return true
}

// matches 比较两边的值。经过一次 JSON 往返后类型会变，先统一；
// 定价里 null 和没有这个键是一回事，价格允许浮点误差。
func matches(a, b any) bool { return same(plain(a), plain(b)) }

func plain(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func same(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		diff := x - y
		return ok && diff*diff <= x*x*1e-18
	case []any:
		y, ok := b.([]any)
		if !ok {
			return len(x) == 0 && b == nil
		}
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if !same(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return false
		}
		for k := range y {
			if _, exists := x[k]; !exists && !empty(y[k]) {
				return false
			}
		}
		for k, v := range x {
			if _, exists := y[k]; !exists {
				if !empty(v) {
					return false
				}
				continue
			}
			if !same(v, y[k]) {
				return false
			}
		}
		return true
	}
	if a == nil {
		return empty(b)
	}
	return reflect.DeepEqual(a, b)
}

func empty(v any) bool {
	if list, ok := v.([]any); ok {
		return len(list) == 0
	}
	return v == nil
}

// Changes 最近的修改记录。
func (s *Service) Changes() ([]Change, error) {
	list, err := s.changes.Recent(50)
	if err != nil {
		return nil, err
	}
	out := make([]Change, 0, len(list))
	for i := range list {
		view, err := changeView(&list[i])
		if err != nil {
			return nil, err
		}
		out = append(out, *view)
	}
	return out, nil
}

func changeView(record *storage.Sub2APIChange) (*Change, error) {
	out := &Change{ID: record.ID, Status: record.Status, Error: record.Error, RevertsID: record.RevertsID, CreatedAt: record.CreatedAt}
	if err := json.Unmarshal([]byte(record.GroupsJSON), &out.Groups); err != nil {
		return nil, fmt.Errorf("修改记录 %d 读不出来：%w", record.ID, err)
	}
	for i := range out.Groups { // 原值只留在库里，页面用不到
		out.Groups[i].Before, out.Groups[i].After = nil, nil
	}
	return out, nil
}
