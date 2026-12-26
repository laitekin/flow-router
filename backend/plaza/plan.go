package plaza

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Edits 用户想做的修改。只描述意图，写进 sub2api 的内容由 plan 算出来。
type Edits struct {
	Groups []GroupEdit `json:"groups"`
	Models []ModelEdit `json:"models"`
}

type GroupEdit struct {
	ID             int64    `json:"id"`
	RateMultiplier *float64 `json:"rate_multiplier"`
	Active         *bool    `json:"active"`
	IsExclusive    *bool    `json:"is_exclusive"`
}

type ModelEdit struct {
	GroupID    int64      `json:"group_id"`
	Model      string     `json:"model"`
	Listed     *bool      `json:"listed"`
	Price      *PriceEdit `json:"price"`
	ResetPrice bool       `json:"reset_price"` // 删掉分组单独定的价，恢复默认价
}

// PriceEdit 用户实付价，每百万 token 美元；写入时除以分组倍率换算成 sub2api 的基础价。
type PriceEdit struct {
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cache_read"`
	CacheWrite *float64 `json:"cache_write"`
}

// Plan 预览。Fingerprint 同时包含 sub2api 当前的值和将要写入的值，
// 应用时重新计算一遍，对不上就说明预览之后有人改过。
type Plan struct {
	Fingerprint string      `json:"fingerprint"`
	Groups      []GroupPlan `json:"groups"`
}

type GroupPlan struct {
	GroupID  int64      `json:"group_id"`
	Name     string     `json:"name"`
	Lines    []PlanLine `json:"lines"`
	Warnings []string   `json:"warnings"`

	patch  map[string]any
	before map[string]any
}

// PlanLine 预览和修改记录里的一行。
type PlanLine struct {
	Title  string `json:"title"`
	Before string `json:"before,omitempty"`
	After  string `json:"after"`
}

const maxPricePerMillion = 100_000

// plan 纯计算。defaults 是 sub2api 对各模型的默认价（键为小写模型名），没有的就是没有默认价。
func plan(groups []groupRecord, defaults map[string]*Pricing, edits Edits) (*Plan, error) {
	byID := map[int64]*groupRecord{}
	for i := range groups {
		byID[groups[i].ID] = &groups[i]
	}
	groupEdits := map[int64]GroupEdit{}
	modelEdits := map[int64][]ModelEdit{}
	var ids []int64
	touch := func(id int64) error {
		if byID[id] == nil {
			return &InputError{"有分组已经不存在了，请刷新后再试"}
		}
		if _, ok := groupEdits[id]; !ok && modelEdits[id] == nil {
			ids = append(ids, id)
		}
		return nil
	}
	for _, e := range edits.Groups {
		if err := touch(e.ID); err != nil {
			return nil, err
		}
		if _, dup := groupEdits[e.ID]; dup {
			return nil, &InputError{"同一个分组提交了两次"}
		}
		groupEdits[e.ID] = e
	}
	seen := map[string]bool{}
	for _, e := range edits.Models {
		if err := touch(e.GroupID); err != nil {
			return nil, err
		}
		key := strconv.FormatInt(e.GroupID, 10) + "/" + canonical(e.Model)
		if seen[key] {
			return nil, &InputError{"同一个模型提交了两次：" + e.Model}
		}
		seen[key] = true
		modelEdits[e.GroupID] = append(modelEdits[e.GroupID], e)
	}

	out := &Plan{Groups: []GroupPlan{}}
	for _, id := range ids {
		g := byID[id]
		p, err := planGroup(g, defaults, groupEdits[id], modelEdits[id])
		if err != nil {
			return nil, err
		}
		if len(p.patch) > 0 {
			out.Groups = append(out.Groups, *p)
		}
	}
	if len(out.Groups) == 0 {
		return nil, &InputError{"和现在的设置一样，没有需要修改的"}
	}
	out.Fingerprint = out.sum()
	return out, nil
}

func (p *Plan) sum() string {
	h := sha256.New()
	enc := json.NewEncoder(h) // map 的键会排序，结果稳定
	for _, g := range p.Groups {
		_ = enc.Encode([]any{g.GroupID, g.before, g.patch})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fields sub2api 里我们会改的几项的当前值，也是撤销时要写回去的值。
func (g *adminGroup) fields() map[string]any {
	allow := modelAllowlist{}
	if g.ModelAllowlist != nil {
		allow = *g.ModelAllowlist
	}
	status := "inactive"
	if g.active() {
		status = "active"
	}
	return map[string]any{
		"rate_multiplier": g.rate(),
		"status":          status,
		"is_exclusive":    g.IsExclusive,
		"model_allowlist": allow,
		"model_pricing":   g.rawPricing(),
	}
}

// rawPricing 分组定价的原样。空的时候是 []：传 null 的话 sub2api 会当作「不修改」。
func (g *adminGroup) rawPricing() []json.RawMessage {
	out := make([]json.RawMessage, 0, len(g.ModelPricing))
	for _, p := range g.ModelPricing {
		out = append(out, compact(p.raw))
	}
	return out
}

func compact(raw json.RawMessage) json.RawMessage {
	var fields map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&fields) != nil {
		return raw
	}
	delete(fields, "created_at")
	delete(fields, "updated_at")
	out, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	return out
}

func planGroup(g *groupRecord, defaults map[string]*Pricing, edit GroupEdit, models []ModelEdit) (*GroupPlan, error) {
	p := &GroupPlan{GroupID: g.ID, Name: g.Name, Lines: []PlanLine{}, Warnings: []string{}, patch: map[string]any{}, before: map[string]any{}}
	current := g.fields()
	set := func(field string, value any) {
		p.patch[field] = value
		p.before[field] = current[field]
	}

	rate := g.rate()
	if v := edit.RateMultiplier; v != nil && *v != rate {
		if !(*v > 0) || *v > 1000 {
			return nil, &InputError{fmt.Sprintf("「%s」的倍率要大于 0", g.Name)}
		}
		p.line("倍率", number(rate), number(*v))
		p.warnJump("倍率", rate, *v)
		p.warn("这个分组里所有模型的实付价会一起变；设了专属倍率的用户不受影响")
		rate = *v
		set("rate_multiplier", rate)
	}
	if v := edit.Active; v != nil && *v != g.active() {
		p.line("状态", map[bool]string{true: "启用", false: "停用"}[g.active()], map[bool]string{true: "启用", false: "停用"}[*v])
		status := "active"
		if !*v {
			status = "inactive"
			p.warn("停用后，使用这个分组的密钥会马上不能调用")
		} else if g.accounts == 0 {
			p.warn("这个分组现在没有可用账号，启用后也调用不了")
		}
		set("status", status)
	}
	if v := edit.IsExclusive; v != nil && *v != g.IsExclusive {
		p.line("开放范围", map[bool]string{true: "仅授权用户", false: "公开"}[g.IsExclusive], map[bool]string{true: "仅授权用户", false: "公开"}[*v])
		if *v {
			p.warn("没有授权的用户将不能再选这个分组")
		} else {
			p.warn("所有用户都能看到并使用这个分组")
		}
		set("is_exclusive", *v)
	}

	allow, err := p.planListing(g, models)
	if err != nil {
		return nil, err
	}
	if allow != nil {
		set("model_allowlist", *allow)
	}
	pricing, err := p.planPrices(g, defaults, models, rate)
	if err != nil {
		return nil, err
	}
	if pricing != nil {
		set("model_pricing", pricing)
	}
	return p, nil
}

func (p *GroupPlan) line(title, before, after string) {
	p.Lines = append(p.Lines, PlanLine{Title: title, Before: before, After: after})
}

func (p *GroupPlan) warn(text string) { p.Warnings = append(p.Warnings, text) }

// warnJump 差一位小数是最常见的填错方式。
func (p *GroupPlan) warnJump(what string, before, after float64) {
	if before <= 0 || after <= 0 {
		return
	}
	switch ratio := after / before; {
	case ratio >= 3:
		p.warn(fmt.Sprintf("%s涨到原来的 %s 倍，请确认没有填错", what, number(math.Round(ratio*10)/10)))
	case ratio <= 1.0/3:
		p.warn(fmt.Sprintf("%s降到原来的 %s%%，请确认没有填错", what, number(math.Round(ratio*1000)/10)))
	}
}

func (g *groupRecord) model(name string) *modelRecord {
	key := canonical(name)
	for i := range g.models {
		if canonical(g.models[i].name) == key {
			return &g.models[i]
		}
	}
	return nil
}

// planListing 算出新的白名单；不用改时返回 nil。
func (p *GroupPlan) planListing(g *groupRecord, edits []ModelEdit) (*modelAllowlist, error) {
	var on, off []string
	for _, e := range edits {
		if e.Listed == nil {
			continue
		}
		m := g.model(e.Model)
		if m == nil {
			return nil, &InputError{fmt.Sprintf("「%s」里没有模型 %s，请刷新后再试", g.Name, e.Model)}
		}
		if *e.Listed == m.listed {
			continue
		}
		if *e.Listed {
			on = append(on, m.name)
			if !m.supported {
				p.warn(m.name + " 没有账号配置，上架后也调用不了")
			}
			if m.pricing == nil && e.Price == nil {
				p.warn(m.name + " 没有价格，用户调用时几乎不收钱")
			}
		} else {
			off = append(off, m.name)
		}
	}
	if len(on)+len(off) == 0 {
		return nil, nil
	}

	var entries []string
	if g.ModelAllowlist.on() {
		entries = g.ModelAllowlist.Models
	} else {
		// 没开白名单时全部可用；要下架某个，只能打开白名单并列出其余的
		for _, m := range g.models {
			entries = append(entries, m.name)
		}
		p.warn("会打开模型白名单：以后账号里新增的模型，要在这里上架才能调用")
		if g.openAccounts > 0 {
			p.warn(fmt.Sprintf("有 %d 个账号没有限定模型，打开白名单后，没列出来的模型都不能再调用", g.openAccounts))
		}
	}
	removed := map[string]bool{}
	for _, name := range off {
		removed[canonical(name)] = true
	}
	next := modelAllowlist{Enabled: true, Models: []string{}}
	kept := map[string]bool{}
	keep := func(name string) {
		if key := canonical(name); !kept[key] && !removed[key] {
			kept[key] = true
			next.Models = append(next.Models, name)
		}
	}
	for _, entry := range entries {
		hit := false
		if strings.Contains(entry, "*") {
			for _, name := range off {
				hit = hit || patternMatches(entry, name)
			}
		}
		if !hit {
			keep(entry)
			continue
		}
		p.warn(fmt.Sprintf("白名单里的 %s 会换成具体的模型名，以后同类的新模型要手动上架", entry))
		for _, m := range g.models {
			if m.listed && patternMatches(entry, m.name) {
				keep(m.name)
			}
		}
	}
	for _, name := range on {
		if !next.allows(name) {
			keep(name)
		}
	}
	if len(next.Models) == 0 {
		return nil, &InputError{fmt.Sprintf("不能把「%s」的模型全部下架，可以改为停用这个分组", g.Name)}
	}
	for _, change := range []struct {
		title string
		names []string
	}{{"上架", on}, {"下架", off}} {
		if len(change.names) > 0 {
			sort.Strings(change.names)
			p.line(fmt.Sprintf("%s %d 个模型", change.title, len(change.names)), "", strings.Join(change.names, "、"))
		}
	}
	return &next, nil
}

// planPrices 算出新的分组定价；不用改时返回 nil。
func (p *GroupPlan) planPrices(g *groupRecord, defaults map[string]*Pricing, edits []ModelEdit, rate float64) ([]json.RawMessage, error) {
	entries := make([]map[string]any, 0, len(g.ModelPricing))
	for _, raw := range g.rawPricing() {
		var entry map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&entry); err != nil {
			return nil, fmt.Errorf("读不懂「%s」现有的定价：%w", g.Name, err)
		}
		entries = append(entries, entry)
	}
	changed := false
	for _, e := range edits {
		if e.Price == nil && !e.ResetPrice {
			continue
		}
		m := g.model(e.Model)
		if m == nil {
			return nil, &InputError{fmt.Sprintf("「%s」里没有模型 %s，请刷新后再试", g.Name, e.Model)}
		}
		if m.pricing != nil && m.pricing.BillingMode != "token" {
			return nil, &InputError{m.name + " 不是按 token 计费，请到 sub2api 后台改价"}
		}
		before := "没有价格"
		if m.pricing != nil {
			before = paidLabel(m.pricing.InputPrice, m.pricing.OutputPrice, g.rate())
		}
		rest, template := takeModel(entries, m.name)

		if e.ResetPrice {
			if template == nil {
				continue // 本来就没有单独定价
			}
			entries, changed = rest, true
			after := "没有价格"
			if d := defaults[canonical(m.name)]; d != nil {
				after = paidLabel(d.InputPrice, d.OutputPrice, rate)
			} else {
				p.warn(m.name + " 没有默认价，恢复后用户调用时几乎不收钱")
			}
			p.line(m.name+" 恢复默认价", before, after)
			continue
		}

		price := *e.Price
		if err := price.validate(m.name); err != nil {
			return nil, err
		}
		if defaults[canonical(m.name)] == nil {
			// 没有默认价可以沿用：缓存价留空就等于免费，按输入价补上
			if price.CacheRead == nil {
				price.CacheRead = &price.Input
				p.warn(m.name + " 没填缓存读取价，会按输入价收")
			}
			if price.CacheWrite == nil {
				price.CacheWrite = &price.Input
			}
		}
		if template == nil {
			template = map[string]any{"platform": g.Platform, "intervals": []any{}}
		}
		template["models"] = []string{m.name}
		template["billing_mode"] = "token"
		template["input_price"] = basePrice(&price.Input, rate)
		template["output_price"] = basePrice(&price.Output, rate)
		template["cache_read_price"] = basePrice(price.CacheRead, rate)
		cacheWrite := basePrice(price.CacheWrite, rate)
		if !nearly(template["cache_write_price"], cacheWrite) {
			template["cache_write_1h_price"] = nil // 旧的 1 小时价和新的写入价对不上
		}
		template["cache_write_price"] = cacheWrite
		entries, changed = append(rest, template), true

		after := fmt.Sprintf("%s / %s", dollars(price.Input), dollars(price.Output))
		if price.CacheRead != nil {
			after += "，缓存读取 " + dollars(*price.CacheRead)
		}
		p.line(m.name+" 实付价（输入 / 输出）", before, after)
		if m.pricing != nil && m.pricing.OutputPrice != nil {
			p.warnJump(m.name+" 的输出价", *m.pricing.OutputPrice*g.rate()*1e6, price.Output)
		}
	}
	if !changed {
		return nil, nil
	}
	out := make([]json.RawMessage, 0, len(entries))
	for _, entry := range entries {
		raw, err := json.Marshal(entry)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}

// takeModel 把模型从现有定价里拿出来。template 是它原来那一条的副本（没有则为 nil），
// 快速模式倍率等不在这里编辑的设置都留在里面。
func takeModel(entries []map[string]any, model string) (rest []map[string]any, template map[string]any) {
	target := canonical(model)
	for _, entry := range entries {
		names, _ := entry["models"].([]any)
		var others []any
		found := false
		for _, name := range names {
			if text, _ := name.(string); canonical(text) == target {
				found = true
			} else {
				others = append(others, name)
			}
		}
		if !found {
			// 已经被改过的条目 models 是 []string，不会是同一个模型
			rest = append(rest, entry)
			continue
		}
		if template == nil {
			template = make(map[string]any, len(entry))
			for k, v := range entry {
				template[k] = v
			}
		}
		if len(others) > 0 {
			trimmed := make(map[string]any, len(entry))
			for k, v := range entry {
				trimmed[k] = v
			}
			trimmed["models"] = others
			rest = append(rest, trimmed)
		}
	}
	return rest, template
}

func (e PriceEdit) validate(model string) error {
	valid := func(v *float64) bool {
		return v == nil || (*v >= 0 && *v <= maxPricePerMillion && !math.IsNaN(*v))
	}
	if !valid(&e.Input) || !valid(&e.Output) || !valid(e.CacheRead) || !valid(e.CacheWrite) {
		return &InputError{model + " 的价格不对，请检查"}
	}
	if e.Input == 0 || e.Output == 0 {
		return &InputError{model + " 的输入价和输出价都要大于 0"}
	}
	return nil
}

// nearly 两个价格是不是同一个。表单只显示 6 位有效数字，来回换算会差一点。
func nearly(a, b any) bool {
	x, okX := plain(a).(float64)
	y, okY := plain(b).(float64)
	if !okX || !okY {
		return okX == okY
	}
	return math.Abs(x-y) <= 1e-5*math.Abs(x)
}

// basePrice 实付价（每百万）换算成 sub2api 的基础价（每 token）。保留 12 位有效数字，
// 避免除法留下一长串小数。
func basePrice(paidPerMillion *float64, rate float64) any {
	if paidPerMillion == nil {
		return nil
	}
	v, err := strconv.ParseFloat(strconv.FormatFloat(*paidPerMillion/rate/1e6, 'e', 11, 64), 64)
	if err != nil {
		return nil
	}
	return v
}

func paidLabel(input, output *float64, rate float64) string {
	part := func(v *float64) string {
		if v == nil {
			return "—"
		}
		return dollars(*v * rate * 1e6)
	}
	return part(input) + " / " + part(output)
}

func dollars(v float64) string { return "$" + number(v) }

// number 最多 4 位有效小数，去掉多余的 0。
func number(v float64) string {
	digits := 4
	if v != 0 && math.Abs(v) < 0.01 {
		digits = 6
	}
	text := strconv.FormatFloat(v, 'f', digits, 64)
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}
