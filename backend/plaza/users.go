package plaza

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/bejix/upstream-ops/backend/storage"
)

// 用户管理：读写都直接落在 sub2api，这里不存用户资料，只记下从这里做过的修改。
// 只开放下面这些操作，不做通用转发：管理员密钥能做的事远不止管用户。

const (
	maxBatchUsers  = 500
	maxDeleteUsers = 20 // 逐个删，一次太多会超时
)

// RemoteError sub2api 拒绝了这次操作。Status 是可以直接回给浏览器的状态码。
type RemoteError struct {
	Status  int
	Message string
}

func (e *RemoteError) Error() string { return e.Message }

// UseUserChanges 接上修改记录的存储。没接时不能修改用户。
func (s *Service) UseUserChanges(repo *storage.Sub2APIUserChanges) { s.userChanges = repo }

// UserChangeLine 一项改动。值是 sub2api 的原始 JSON，由页面负责显示。
type UserChangeLine struct {
	Field  string `json:"field"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

// reasonText sub2api 的错误码 → 给人看的说明
var reasonText = map[string]string{
	"ADMIN_DELETE_FORBIDDEN":            "管理员账号不能删除，先把角色改成普通用户",
	"ADMIN_DISABLE_FORBIDDEN":           "管理员账号不能停用，先把角色改成普通用户",
	"LAST_ADMIN_DEMOTE_FORBIDDEN":       "这是最后一个管理员，不能改成普通用户",
	"STEP_UP_ADMIN_API_KEY_FORBIDDEN":   "sub2api 开启了二次验证，设为管理员只能在 sub2api 后台操作",
	"EMAIL_EXISTS":                      "这个邮箱已经注册过了",
	"USER_NOT_FOUND":                    "用户不存在，可能已经被删除",
	"BALANCE_NEGATIVE":                  "余额不够扣",
	"ATTRIBUTE_VALIDATION_FAILED":       "自定义字段的内容不符合要求",
	"ATTRIBUTE_KEY_EXISTS":              "这个字段标识已经用过了",
	"ATTRIBUTE_DEFINITION_NOT_FOUND":    "这个自定义字段已经不存在",
	"INVALID_ATTRIBUTE_TYPE":            "不支持这种字段类型",
	"IDEMPOTENCY_KEY_CONFLICT":          "这次操作和刚才的重复了，请刷新后再试",
	"IDEMPOTENCY_IN_PROGRESS":           "上一次操作还在处理，请稍等",
	"GROUP_NOT_FOUND":                   "分组不存在，可能已经被删除",
	"API_KEY_NOT_FOUND":                 "密钥不存在，可能已经被删除",
	"ADMIN_SCOPE_DENIED":                "保存的管理员密钥没有这项权限，请换成完整权限的密钥",
	"SUBSCRIPTION_GROUP_NOT_ASSIGNABLE": "订阅分组不能直接指定给密钥",
}

func remoteError(err error) error {
	var status *statusError
	if !errors.As(err, &status) {
		return err
	}
	message := reasonText[status.reason]
	if message == "" && strings.Contains(status.message, "cannot demote yourself") {
		message = "不能把这个管理员密钥所属的账号改成普通用户"
	}
	switch {
	case status.status == http.StatusUnauthorized, status.status == http.StatusForbidden && message == "":
		// 不能原样回 401：前端会当成自己的登录过期
		return &RemoteError{http.StatusBadGateway, "sub2api 不接受保存的管理员密钥，请到连接设置里重新填写"}
	case status.status == http.StatusTooManyRequests:
		return &RemoteError{http.StatusTooManyRequests, "sub2api 提示操作太频繁，过一会儿再试"}
	case message != "":
		return &RemoteError{http.StatusBadRequest, message}
	case status.status < 500:
		return &RemoteError{http.StatusBadRequest, "sub2api 没有接受：" + status.message}
	}
	return &RemoteError{http.StatusBadGateway, status.Error()}
}

func (c *client) raw(ctx context.Context, method, path string, header http.Header, in any) (json.RawMessage, error) {
	h := http.Header{"X-Api-Key": {c.adminKey}}
	for k, v := range header {
		h[k] = v
	}
	var out json.RawMessage
	err := c.do(ctx, method, "/api/v1/admin"+path, h, in, &out)
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	return out, remoteError(err)
}

func (s *Service) read(ctx context.Context, path string) (json.RawMessage, error) {
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	return c.raw(ctx, http.MethodGet, path, nil, nil)
}

func userPath(id int64, rest string) string { return "/users/" + strconv.FormatInt(id, 10) + rest }

// ---- 读 ----

var userListParams = []string{"page", "page_size", "status", "role", "search", "group_name", "api_key_group_id", "sort_by", "sort_order"}

// Users 用户列表。只透传认识的筛选条件。
func (s *Service) Users(ctx context.Context, in url.Values) (json.RawMessage, error) {
	q := url.Values{"include_subscriptions": {"true"}}
	for _, k := range userListParams {
		if v := in.Get(k); v != "" {
			q.Set(k, v)
		}
	}
	for k := range in { // attr[3]=xx：按自定义字段筛选
		if id, ok := strings.CutPrefix(k, "attr["); ok && in.Get(k) != "" {
			if n, err := strconv.Atoi(strings.TrimSuffix(id, "]")); err == nil && n > 0 {
				q.Set(fmt.Sprintf("attr[%d]", n), in.Get(k))
			}
		}
	}
	return s.read(ctx, "/users?"+q.Encode())
}

func (s *Service) User(ctx context.Context, id int64) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, ""))
}

func pageQuery(in url.Values, extra ...string) string {
	q := url.Values{}
	for _, k := range append([]string{"page", "page_size"}, extra...) {
		if v := in.Get(k); v != "" {
			q.Set(k, v)
		}
	}
	return "?" + q.Encode()
}

func (s *Service) UserBalanceHistory(ctx context.Context, id int64, in url.Values) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, "/balance-history"+pageQuery(in, "type")))
}

func (s *Service) UserUsage(ctx context.Context, id int64, period string) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, "/usage?"+url.Values{"period": {period}}.Encode()))
}

func (s *Service) UserRPMStatus(ctx context.Context, id int64) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, "/rpm-status"))
}

func (s *Service) UserSubscriptions(ctx context.Context, id int64) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, "/subscriptions"))
}

func (s *Service) UserQuotas(ctx context.Context, id int64) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, "/platform-quotas"))
}

func (s *Service) UserAttributes(ctx context.Context, id int64) (json.RawMessage, error) {
	return s.read(ctx, userPath(id, "/attributes"))
}

func (s *Service) AttributeDefinitions(ctx context.Context) (json.RawMessage, error) {
	return s.read(ctx, "/user-attributes")
}

// UserKeys 用户的密钥。完整的密钥不离开这台服务器。
func (s *Service) UserKeys(ctx context.Context, id int64, in url.Values) (any, error) {
	data, err := s.read(ctx, userPath(id, "/api-keys"+pageQuery(in, "sort_by", "sort_order")))
	if err != nil {
		return nil, err
	}
	var page struct {
		Items []map[string]json.RawMessage `json:"items"`
		Total int                          `json:"total"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, fmt.Errorf("解析用户密钥：%w", err)
	}
	type item map[string]json.RawMessage
	items := make([]item, 0, len(page.Items))
	for _, k := range page.Items {
		out := item{"key": json.RawMessage(`"…"`)}
		for _, f := range []string{"id", "name", "status", "group_id", "quota", "quota_used", "expires_at", "last_used_at", "created_at",
			"rate_limit_5h", "rate_limit_1d", "rate_limit_7d", "usage_5h", "usage_1d", "usage_7d"} {
			if v, ok := k[f]; ok {
				out[f] = v
			}
		}
		var secret string
		if json.Unmarshal(k["key"], &secret) == nil {
			out["key"], _ = json.Marshal(maskKey(secret))
		}
		items = append(items, out)
	}
	return map[string]any{"items": items, "total": page.Total}, nil
}

func maskKey(key string) string {
	if len(key) < 16 {
		return "…"
	}
	return key[:7] + "…" + key[len(key)-4:]
}

// UserGroup 用户管理里要用到的分组信息
type UserGroup struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	Active         bool    `json:"active"`
	IsExclusive    bool    `json:"is_exclusive"`
	Subscription   bool    `json:"subscription"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

func (s *Service) UserGroups(ctx context.Context) ([]UserGroup, error) {
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	groups, err := c.groups(ctx)
	if err != nil {
		return nil, remoteError(err)
	}
	out := make([]UserGroup, 0, len(groups))
	for _, g := range groups {
		rate := 1.0
		if g.RateMultiplier != nil {
			rate = *g.RateMultiplier
		}
		out = append(out, UserGroup{g.ID, g.Name, g.Platform, g.Status == "active", g.IsExclusive, g.SubscriptionType == "subscription", rate})
	}
	return out, nil
}

// UsersExtra 当前页用户的用量和自定义字段，一次取回。
func (s *Service) UsersExtra(ctx context.Context, ids []int64, usage, attributes bool) (map[string]json.RawMessage, error) {
	if err := checkIDs(ids, maxBatchUsers); err != nil {
		return nil, err
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	body := map[string]any{"user_ids": ids}
	if usage {
		if out["usage"], err = c.raw(ctx, http.MethodPost, "/dashboard/users-usage", nil, body); err != nil {
			return nil, err
		}
	}
	if attributes {
		if out["attributes"], err = c.raw(ctx, http.MethodPost, "/user-attributes/batch", nil, body); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// BlacklistedUsers 在用的普通用户里，邮箱（含别名）命中名单的。只查，不改。
func (s *Service) BlacklistedUsers(ctx context.Context, emails []string) (json.RawMessage, error) {
	if len(emails) == 0 {
		return nil, &InputError{"请填写邮箱或域名"}
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	return c.raw(ctx, http.MethodPost, "/users/blacklist-matches", nil, map[string]any{"emails": emails})
}

// ---- 写 ----

func checkIDs(ids []int64, limit int) error {
	if len(ids) == 0 {
		return &InputError{"请先选择用户"}
	}
	if len(ids) > limit {
		return &InputError{fmt.Sprintf("一次最多选 %d 个用户", limit)}
	}
	for _, id := range ids {
		if id <= 0 {
			return &InputError{"用户编号不对"}
		}
	}
	return nil
}

type userWrite struct {
	action string
	userID int64
	email  string
	lines  []UserChangeLine
}

// uncertain 连接中断时不知道对方写没写，报错要说清楚。
func uncertain(err error) error {
	var remote *RemoteError
	if err == nil || errors.As(err, &remote) {
		return err
	}
	return &RemoteError{http.StatusBadGateway, "连接中断，不确定有没有改成功，请刷新后核对：" + err.Error()}
}

// writeUser 执行一次修改，成功或失败都记下来。
func (s *Service) writeUser(ctx context.Context, c *client, w *userWrite, method, path string, header http.Header, in any) (json.RawMessage, error) {
	if s.userChanges == nil {
		return nil, errors.New("没有修改记录的存储，不能修改用户")
	}
	out, err := c.raw(ctx, method, path, header, in)
	err = uncertain(err)
	s.record(c, w, err)
	return out, err
}

func (s *Service) record(c *client, w *userWrite, failure error) {
	detail, _ := json.Marshal(w.lines)
	change := &storage.Sub2APIUserChange{SiteURL: c.baseURL, Action: w.action, UserID: w.userID, UserEmail: w.email, Detail: string(detail)}
	if failure != nil {
		change.Error = failure.Error()
	}
	// 已经写进 sub2api 了，记录失败不能让用户以为没成功
	if err := s.userChanges.Add(change); err != nil {
		s.log.Error("record sub2api user change", "action", w.action, "user_id", w.userID, "err", err)
	}
}

type remoteUser struct {
	Email   string  `json:"email"`
	Balance float64 `json:"balance"`
	fields  map[string]any
}

func parseUser(data json.RawMessage) (*remoteUser, error) {
	var u remoteUser
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, fmt.Errorf("解析用户：%w", err)
	}
	return &u, json.Unmarshal(data, &u.fields)
}

func (s *Service) currentUser(ctx context.Context, id int64) (*client, *remoteUser, error) {
	c, err := s.client()
	if err != nil {
		return nil, nil, err
	}
	data, err := c.raw(ctx, http.MethodGet, userPath(id, ""), nil, nil)
	if err != nil {
		return nil, nil, err
	}
	u, err := parseUser(data)
	return c, u, err
}

// UserEdit 新建和编辑用户时可以填的内容。没传的字段不动。
type UserEdit struct {
	Email                *string             `json:"email,omitempty"`
	Password             *string             `json:"password,omitempty"`
	Username             *string             `json:"username,omitempty"`
	Notes                *string             `json:"notes,omitempty"`
	Role                 *string             `json:"role,omitempty"`
	Status               *string             `json:"status,omitempty"`
	Balance              *float64            `json:"balance,omitempty"` // 仅新建；改余额走 AdjustBalance
	Concurrency          *int                `json:"concurrency,omitempty"`
	RPMLimit             *int                `json:"rpm_limit,omitempty"`
	AllowedGroups        *[]int64            `json:"allowed_groups,omitempty"`
	RestrictPublicGroups *bool               `json:"restrict_public_groups,omitempty"`
	GroupRates           map[string]*float64 `json:"group_rates,omitempty"` // 值为 null 表示取消专属倍率
}

func (e *UserEdit) check(create bool) error {
	if e.Email != nil {
		*e.Email = strings.TrimSpace(*e.Email)
	}
	switch {
	case create && (e.Email == nil || *e.Email == ""), !create && e.Email != nil && *e.Email == "":
		return &InputError{"请填写邮箱"}
	case create && (e.Password == nil || *e.Password == ""):
		return &InputError{"请填写密码"}
	case e.Password != nil && len(*e.Password) < 6:
		return &InputError{"密码至少 6 位"}
	case e.Concurrency != nil && *e.Concurrency < 0, e.RPMLimit != nil && *e.RPMLimit < 0:
		return &InputError{"并发数和每分钟请求数不能是负数"}
	case !create && e.Balance != nil:
		return &InputError{"改余额请用充值或扣款"}
	case e.Balance != nil && (*e.Balance < 0 || math.IsInf(*e.Balance, 0) || math.IsNaN(*e.Balance)):
		return &InputError{"余额不能是负数"}
	}
	for _, rate := range e.GroupRates {
		if rate != nil && !(*rate >= 0 && *rate <= 1000) {
			return &InputError{"专属倍率要在 0 到 1000 之间"}
		}
	}
	return nil
}

func (s *Service) CreateUser(ctx context.Context, in UserEdit) (json.RawMessage, error) {
	if err := in.check(true); err != nil {
		return nil, err
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	if s.userChanges == nil {
		return nil, errors.New("没有修改记录的存储，不能修改用户")
	}
	w := &userWrite{action: "create", email: *in.Email}
	if in.Balance != nil && *in.Balance > 0 {
		w.lines = append(w.lines, UserChangeLine{"balance", nil, *in.Balance})
	}
	data, err := c.raw(ctx, http.MethodPost, "/users", nil, in)
	err = uncertain(err)
	var created struct {
		ID int64 `json:"id"`
	}
	if err == nil {
		_ = json.Unmarshal(data, &created)
		w.userID = created.ID
	}
	s.record(c, w, err)
	return data, err
}

// diffFields 编辑后逐项比较的字段
var diffFields = []string{"email", "username", "notes", "role", "status", "concurrency", "rpm_limit", "allowed_groups", "restrict_public_groups", "group_rates"}

func (s *Service) UpdateUser(ctx context.Context, id int64, in UserEdit) (json.RawMessage, error) {
	if err := in.check(false); err != nil {
		return nil, err
	}
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: "update", userID: id, email: before.Email, lines: wantedLines(before, in)}
	return s.writeUser(ctx, c, w, http.MethodPut, userPath(id, ""), nil, in)
}

// wantedLines 这次想改什么：和当前值不同的字段。密码只记「改过」。
func wantedLines(before *remoteUser, in UserEdit) []UserChangeLine {
	data, _ := json.Marshal(in)
	var want map[string]any
	_ = json.Unmarshal(data, &want)
	lines := []UserChangeLine{}
	for _, f := range diffFields {
		after, ok := want[f]
		if !ok {
			continue
		}
		was := before.fields[f]
		if f == "group_rates" { // 只传了要改的分组
			old, _ := was.(map[string]any)
			from, to := map[string]any{}, map[string]any{}
			for id, rate := range after.(map[string]any) {
				if !reflect.DeepEqual(old[id], rate) {
					from[id], to[id] = old[id], rate
				}
			}
			if len(to) > 0 {
				lines = append(lines, UserChangeLine{f, from, to})
			}
			continue
		}
		if f == "allowed_groups" {
			was, after = sortedIDs(was), sortedIDs(after)
		}
		if isZero(was) && isZero(after) || reflect.DeepEqual(was, after) {
			continue
		}
		lines = append(lines, UserChangeLine{f, was, after})
	}
	if in.Password != nil {
		lines = append(lines, UserChangeLine{Field: "password"})
	}
	return lines
}

func sortedIDs(v any) any {
	list, _ := v.([]any)
	out := append([]any{}, list...)
	sort.Slice(out, func(i, j int) bool { a, _ := out[i].(float64); b, _ := out[j].(float64); return a < b })
	return out
}

func isZero(v any) bool {
	if list, ok := v.([]any); ok {
		return len(list) == 0
	}
	return v == nil || v == "" || v == false || v == float64(0)
}

func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return err
	}
	w := &userWrite{action: "delete", userID: id, email: before.Email, lines: []UserChangeLine{{"balance", before.Balance, nil}}}
	_, err = s.writeUser(ctx, c, w, http.MethodDelete, userPath(id, ""), nil, nil)
	return err
}

type DeleteResult struct {
	ID    int64  `json:"id"`
	Error string `json:"error,omitempty"`
}

// DeleteUsers 逐个删除，某个失败不影响其余的。
func (s *Service) DeleteUsers(ctx context.Context, ids []int64) ([]DeleteResult, error) {
	if err := checkIDs(ids, maxDeleteUsers); err != nil {
		return nil, err
	}
	out := make([]DeleteResult, 0, len(ids))
	for _, id := range ids {
		r := DeleteResult{ID: id}
		if err := s.DeleteUser(ctx, id); err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out, nil
}

type BalanceEdit struct {
	Amount    float64 `json:"amount"`
	Operation string  `json:"operation"`
	Notes     string  `json:"notes"`
}

// AdjustBalance 充值、扣款或直接设定。key 相同的重复请求在 sub2api 那边只算一次。
func (s *Service) AdjustBalance(ctx context.Context, id int64, in BalanceEdit, key string) (json.RawMessage, error) {
	if !(in.Amount > 0) || math.IsInf(in.Amount, 0) {
		return nil, &InputError{"金额要大于 0"}
	}
	if in.Operation != "add" && in.Operation != "subtract" {
		return nil, &InputError{"只能充值或扣款"}
	}
	if len(key) < 8 || len(key) > 128 {
		return nil, &InputError{"缺少防重复的编号，请刷新页面再试"}
	}
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Operation == "subtract" && in.Amount > before.Balance {
		return nil, &InputError{fmt.Sprintf("余额不够扣，现在是 $%.4f", before.Balance)}
	}
	w := &userWrite{action: in.Operation, userID: id, email: before.Email, lines: []UserChangeLine{{"amount", nil, in.Amount}}}
	if notes := strings.TrimSpace(in.Notes); notes != "" {
		w.lines = append(w.lines, UserChangeLine{"notes", nil, notes})
	}
	body := map[string]any{"balance": in.Amount, "operation": in.Operation, "notes": in.Notes}
	return s.writeUser(ctx, c, w, http.MethodPost, userPath(id, "/balance"), http.Header{"Idempotency-Key": {key}}, body)
}

func (s *Service) ReplaceUserGroup(ctx context.Context, id, from, to int64) (json.RawMessage, error) {
	if from <= 0 || to <= 0 || from == to {
		return nil, &InputError{"请选择要换成的分组"}
	}
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: "replace_group", userID: id, email: before.Email, lines: []UserChangeLine{{"group", from, to}}}
	return s.writeUser(ctx, c, w, http.MethodPost, userPath(id, "/replace-group"), nil, map[string]any{"old_group_id": from, "new_group_id": to})
}

type KeyEdit struct {
	GroupID             *int64 `json:"group_id,omitempty"` // 0 表示取消分组
	ResetRateLimitUsage bool   `json:"reset_rate_limit_usage,omitempty"`
}

// UpdateUserKey 给用户的密钥换分组，或清掉它的限速用量。先确认这把密钥真是这个用户的。
func (s *Service) UpdateUserKey(ctx context.Context, id, keyID int64, in KeyEdit) (any, error) {
	if in.GroupID == nil && !in.ResetRateLimitUsage {
		return nil, &InputError{"没有要改的内容"}
	}
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return nil, err
	}
	name, group, err := findKey(ctx, c, id, keyID)
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: "update_key", userID: id, email: before.Email, lines: []UserChangeLine{{"key", nil, name}}}
	if in.GroupID != nil {
		w.lines = append(w.lines, UserChangeLine{"group", group, *in.GroupID})
	}
	if in.ResetRateLimitUsage {
		w.lines = append(w.lines, UserChangeLine{Field: "reset_usage"})
	}
	data, err := s.writeUser(ctx, c, w, http.MethodPut, "/api-keys/"+strconv.FormatInt(keyID, 10), nil, in)
	if err != nil {
		return nil, err
	}
	var out struct { // 响应里有完整密钥，只取需要的
		AutoGranted      bool   `json:"auto_granted_group_access"`
		GrantedGroupName string `json:"granted_group_name"`
	}
	_ = json.Unmarshal(data, &out)
	return out, nil
}

func findKey(ctx context.Context, c *client, userID, keyID int64) (name string, group int64, err error) {
	for page := 1; page <= 50; page++ {
		data, err := c.raw(ctx, http.MethodGet, userPath(userID, fmt.Sprintf("/api-keys?page=%d&page_size=100", page)), nil, nil)
		if err != nil {
			return "", 0, err
		}
		var list struct {
			Items []struct {
				ID      int64  `json:"id"`
				Name    string `json:"name"`
				GroupID *int64 `json:"group_id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(data, &list); err != nil {
			return "", 0, err
		}
		for _, k := range list.Items {
			if k.ID == keyID {
				if k.GroupID != nil {
					group = *k.GroupID
				}
				return k.Name, group, nil
			}
		}
		if len(list.Items) < 100 {
			break
		}
	}
	return "", 0, &RemoteError{http.StatusBadRequest, "这个用户名下没有这把密钥"}
}

// QuotaEdit 某个平台的消费上限，单位美元；空表示不限制
type QuotaEdit struct {
	Platform string   `json:"platform"`
	Daily    *float64 `json:"daily_limit_usd"`
	Weekly   *float64 `json:"weekly_limit_usd"`
	Monthly  *float64 `json:"monthly_limit_usd"`
}

func (s *Service) UpdateUserQuotas(ctx context.Context, id int64, quotas []QuotaEdit) (json.RawMessage, error) {
	for _, q := range quotas {
		for _, v := range []*float64{q.Daily, q.Weekly, q.Monthly} {
			if v != nil && !(*v >= 0 && *v < 1e9) {
				return nil, &InputError{"额度不能是负数"}
			}
		}
	}
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return nil, err
	}
	if quotas == nil {
		quotas = []QuotaEdit{}
	}
	limited := []QuotaEdit{}
	for _, q := range quotas {
		if q.Daily != nil || q.Weekly != nil || q.Monthly != nil {
			limited = append(limited, q)
		}
	}
	w := &userWrite{action: "quotas", userID: id, email: before.Email, lines: []UserChangeLine{{"quotas", nil, limited}}}
	return s.writeUser(ctx, c, w, http.MethodPut, userPath(id, "/platform-quotas"), nil, map[string]any{"quotas": quotas})
}

func (s *Service) ResetUserQuota(ctx context.Context, id int64, platform, window string) (json.RawMessage, error) {
	if window != "daily" && window != "weekly" && window != "monthly" {
		return nil, &InputError{"只能重置日、周或月额度"}
	}
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: "reset_quota", userID: id, email: before.Email, lines: []UserChangeLine{{"window", platform, window}}}
	return s.writeUser(ctx, c, w, http.MethodPost, userPath(id, "/platform-quotas/reset"), nil, map[string]any{"platform": platform, "window": window})
}

func (s *Service) SetUserAttributes(ctx context.Context, id int64, values map[string]string) error {
	c, before, err := s.currentUser(ctx, id)
	if err != nil {
		return err
	}
	w := &userWrite{action: "attributes", userID: id, email: before.Email, lines: []UserChangeLine{{"attributes", nil, values}}}
	_, err = s.writeUser(ctx, c, w, http.MethodPut, userPath(id, "/attributes"), nil, map[string]any{"values": values})
	return err
}

type LimitsEdit struct {
	UserIDs     []int64 `json:"user_ids"`
	Concurrency *int    `json:"concurrency,omitempty"`
	RPMLimit    *int    `json:"rpm_limit,omitempty"`
}

func (s *Service) SetUsersLimits(ctx context.Context, in LimitsEdit) (json.RawMessage, error) {
	if err := checkIDs(in.UserIDs, maxBatchUsers); err != nil {
		return nil, err
	}
	if in.Concurrency == nil && in.RPMLimit == nil {
		return nil, &InputError{"没有要改的内容"}
	}
	if in.Concurrency != nil && *in.Concurrency < 0 || in.RPMLimit != nil && *in.RPMLimit < 0 {
		return nil, &InputError{"并发数和每分钟请求数不能是负数"}
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: "batch_limits", lines: []UserChangeLine{{"users", nil, in.UserIDs}}}
	if in.Concurrency != nil {
		w.lines = append(w.lines, UserChangeLine{"concurrency", nil, *in.Concurrency})
	}
	if in.RPMLimit != nil {
		w.lines = append(w.lines, UserChangeLine{"rpm_limit", nil, *in.RPMLimit})
	}
	return s.writeUser(ctx, c, w, http.MethodPost, "/users/batch-limits", nil, in)
}

// DisableUsers 批量停用。管理员和已经停用的，sub2api 会自动跳过。
func (s *Service) DisableUsers(ctx context.Context, ids []int64) (json.RawMessage, error) {
	if err := checkIDs(ids, maxBatchUsers); err != nil {
		return nil, err
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: "batch_disable", lines: []UserChangeLine{{"users", nil, ids}}}
	return s.writeUser(ctx, c, w, http.MethodPost, "/users/batch-disable", nil, map[string]any{"user_ids": ids})
}

// AttributeEdit 自定义字段的定义。没传的不动。
type AttributeEdit struct {
	Key         *string          `json:"key,omitempty"`
	Name        *string          `json:"name,omitempty"`
	Description *string          `json:"description,omitempty"`
	Type        *string          `json:"type,omitempty"`
	Options     *json.RawMessage `json:"options,omitempty"`
	Validation  *json.RawMessage `json:"validation,omitempty"`
	Placeholder *string          `json:"placeholder,omitempty"`
	Required    *bool            `json:"required,omitempty"`
	Enabled     *bool            `json:"enabled,omitempty"`
}

func (s *Service) attributeWrite(ctx context.Context, action, name, method, path string, in any) (json.RawMessage, error) {
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	w := &userWrite{action: action}
	if name != "" {
		w.lines = []UserChangeLine{{"attribute", nil, name}}
	}
	return s.writeUser(ctx, c, w, method, path, nil, in)
}

func (s *Service) SaveAttribute(ctx context.Context, id int64, in AttributeEdit) (json.RawMessage, error) {
	name := ""
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if id == 0 {
		if name == "" || in.Key == nil || strings.TrimSpace(*in.Key) == "" {
			return nil, &InputError{"请填写名称和标识"}
		}
		return s.attributeWrite(ctx, "attribute_create", name, http.MethodPost, "/user-attributes", in)
	}
	return s.attributeWrite(ctx, "attribute_update", name, http.MethodPut, "/user-attributes/"+strconv.FormatInt(id, 10), in)
}

func (s *Service) DeleteAttribute(ctx context.Context, id int64, name string) error {
	_, err := s.attributeWrite(ctx, "attribute_delete", name, http.MethodDelete, "/user-attributes/"+strconv.FormatInt(id, 10), nil)
	return err
}

func (s *Service) ReorderAttributes(ctx context.Context, ids []int64) error {
	if err := checkIDs(ids, maxBatchUsers); err != nil {
		return err
	}
	_, err := s.attributeWrite(ctx, "attribute_order", "", http.MethodPut, "/user-attributes/reorder", map[string]any{"ids": ids})
	return err
}

type UserChangeView struct {
	storage.Sub2APIUserChange
	Lines []UserChangeLine `json:"lines"`
}

func (s *Service) UserChanges(userID int64, before uint) ([]UserChangeView, error) {
	site, err := s.sites.Get()
	if err != nil {
		return nil, err
	}
	if site == nil || s.userChanges == nil {
		return []UserChangeView{}, nil
	}
	list, err := s.userChanges.List(site.BaseURL, userID, before, 50)
	if err != nil {
		return nil, err
	}
	out := make([]UserChangeView, len(list))
	for i, c := range list {
		out[i] = UserChangeView{Sub2APIUserChange: c}
		_ = json.Unmarshal([]byte(c.Detail), &out[i].Lines)
		if out[i].Lines == nil {
			out[i].Lines = []UserChangeLine{} // 没有明细的操作，如调整字段顺序
		}
	}
	return out, nil
}
