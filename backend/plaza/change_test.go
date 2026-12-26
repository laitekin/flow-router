package plaza

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

func ptr[T any](v T) *T { return &v }

func preview(t *testing.T, s *Service, edits Edits) *Plan {
	t.Helper()
	p, err := s.Preview(context.Background(), edits)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func apply(t *testing.T, s *Service, edits Edits) *Change {
	t.Helper()
	change, err := s.Apply(context.Background(), edits, preview(t, s, edits).Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	return change
}

func text(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func listing(id int64, listed bool, models ...string) Edits {
	var e Edits
	for _, m := range models {
		e.Models = append(e.Models, ModelEdit{GroupID: id, Model: m, Listed: ptr(listed)})
	}
	return e
}

func offer(t *testing.T, s *Service, group int64, model string) *OverviewOffer {
	t.Helper()
	view, err := s.Overview(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range view.Models {
		for i := range m.Offers {
			if canonical(m.Name) == model && m.Offers[i].GroupID == group {
				return &m.Offers[i]
			}
		}
	}
	return nil
}

func TestPreviewWritesNothing(t *testing.T) {
	s, f := connected(t)
	p := preview(t, s, listing(1, false, "deepseek-v4-pro"))
	if len(f.puts) != 0 {
		t.Fatalf("preview wrote %v", f.puts)
	}
	if w := strings.Join(p.Groups[0].Warnings, ""); !strings.Contains(w, "会打开模型白名单") {
		t.Fatalf("turning the allowlist on must be announced: %q", w)
	}
}

func TestDelistAndListAgain(t *testing.T) {
	s, f := connected(t)
	change := apply(t, s, listing(1, false, "Doubao-Seed"))
	if change.Status != storage.Sub2APIChangeApplied || change.Error != "" {
		t.Fatalf("change = %+v", change)
	}
	if len(f.puts) != 1 || len(f.puts[0]) != 1 {
		t.Fatalf("only the allowlist should be sent: %v", f.puts)
	}
	if got := text(f.group(1)["model_allowlist"]); got != `{"enabled":true,"models":["deepseek-v4-flash","deepseek-v4-pro"]}` {
		t.Fatalf("allowlist = %s", got)
	}
	// 下架后还看得到，才能重新上架
	if o := offer(t, s, 1, "doubao-seed"); o == nil || o.Listed || !o.Supported {
		t.Fatalf("offer = %+v", o)
	}
	if _, names := public(t, s, ""); strings.Join(names["国模"], ",") != "deepseek-v4-flash,deepseek-v4-pro" {
		t.Fatalf("public = %v", names)
	}
	apply(t, s, listing(1, true, "Doubao-Seed"))
	if o := offer(t, s, 1, "doubao-seed"); !o.Listed {
		t.Fatal("not listed again")
	}
}

func TestDelistingFromAWildcardKeepsTheOthers(t *testing.T) {
	s, f := connected(t)
	f.group(2)["model_allowlist"] = map[string]any{"enabled": true, "models": []any{"gemini-*"}}
	p := preview(t, s, listing(2, false, "gemini-3-old"))
	if !strings.Contains(strings.Join(p.Groups[0].Warnings, ""), "gemini-* 会换成具体的模型名") {
		t.Fatalf("warnings = %v", p.Groups[0].Warnings)
	}
	apply(t, s, listing(2, false, "gemini-3-old"))
	if got := text(f.group(2)["model_allowlist"]); got != `{"enabled":true,"models":["gemini-4-neon"]}` {
		t.Fatalf("allowlist = %s", got)
	}
}

func TestRefusesToEmptyAGroup(t *testing.T) {
	s, f := connected(t)
	if _, err := s.Preview(context.Background(), listing(2, false, "gemini-4-neon", "gemini-lite")); err == nil {
		t.Fatal("an empty allowlist would be rejected by sub2api")
	}
	if len(f.puts) != 0 {
		t.Fatal("wrote anyway")
	}
}

func TestPriceIsWhatTheUserPays(t *testing.T) {
	s, f := connected(t)
	price := Edits{Models: []ModelEdit{{GroupID: 1, Model: "Doubao-Seed", Price: &PriceEdit{Input: 0.6, Output: 2.4}}}}
	p := preview(t, s, price)
	if !strings.Contains(strings.Join(p.Groups[0].Warnings, ""), "没填缓存读取价，会按输入价收") {
		t.Fatalf("free cache reads must not slip in: %v", p.Groups[0].Warnings)
	}
	apply(t, s, price)
	o := offer(t, s, 1, "doubao-seed")
	near(t, o.InputPrice, 0.0000006)
	near(t, o.OutputPrice, 0.0000024)
	entries := f.group(1)["model_pricing"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries = %s", text(entries))
	}
	kept, added := entries[0].(map[string]any), entries[1].(map[string]any)
	if text(kept["models"]) != `["deepseek-v4-pro"]` || kept["fast_multiplier"] != 2.0 {
		t.Fatalf("the other entry was touched: %s", text(kept))
	}
	near(t, ptr(added["input_price"].(float64)), 0.000005)
	near(t, ptr(added["cache_read_price"].(float64)), 0.000005)
	if _, names := public(t, s, ""); !strings.Contains(strings.Join(names["国模"], ","), "Doubao-Seed") {
		t.Fatalf("a priced model should appear on the site: %v", names)
	}
}

func TestPriceEditsKeepWhatTheyDoNotShow(t *testing.T) {
	s, f := connected(t)
	f.group(1)["model_pricing"] = []any{map[string]any{
		"models": []any{"deepseek-v4-pro", "deepseek-v4-flash"}, "platform": "deepseek", "billing_mode": "token",
		"input_price": 0.00001, "output_price": 0.00002, "fast_multiplier": 3.0, "future_field": "x",
	}}
	apply(t, s, Edits{Models: []ModelEdit{{GroupID: 1, Model: "deepseek-v4-flash", Price: &PriceEdit{Input: 0.12, Output: 0.24}}}})
	entries := f.group(1)["model_pricing"].([]any)
	first, second := entries[0].(map[string]any), entries[1].(map[string]any)
	if text(first["models"]) != `["deepseek-v4-pro"]` || first["input_price"] != 0.00001 {
		t.Fatalf("shared entry = %s", text(first))
	}
	if second["fast_multiplier"] != 3.0 || second["future_field"] != "x" || second["input_price"] != 0.000001 {
		t.Fatalf("new entry = %s", text(second))
	}
	// 有默认价的模型，缓存价留空就沿用默认价
	if second["cache_read_price"] != nil {
		t.Fatalf("cache_read_price = %v", second["cache_read_price"])
	}
}

func TestTheFormStartsFromTheGroupsOwnCachePrices(t *testing.T) {
	s, f := connected(t)
	f.group(1)["model_pricing"] = []any{map[string]any{
		"models": []any{"deepseek-v4-flash"}, "billing_mode": "token", "input_price": 0.00001, "output_price": 0.00002,
		"cache_read_price": 0.000001, "cache_write_price": 0.0000125, "cache_write_1h_price": 0.00002,
	}}
	if _, err := s.Overview(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	o := offer(t, s, 1, "deepseek-v4-flash")
	near(t, o.CacheReadPrice, 0.00000012)
	near(t, o.CacheWritePrice, 0.0000015)
	apply(t, s, Edits{Models: []ModelEdit{{GroupID: 1, Model: "deepseek-v4-flash", Price: &PriceEdit{Input: 2, Output: 4, CacheRead: ptr(0.12), CacheWrite: ptr(1.5)}}}})
	entry := f.group(1)["model_pricing"].([]any)[0].(map[string]any)
	near(t, ptr(entry["cache_read_price"].(float64)), 0.000001)
	near(t, ptr(entry["cache_write_1h_price"].(float64)), 0.00002)
	apply(t, s, Edits{Models: []ModelEdit{{GroupID: 1, Model: "deepseek-v4-flash", Price: &PriceEdit{Input: 2, Output: 4, CacheWrite: ptr(3.0)}}}})
	if entry = f.group(1)["model_pricing"].([]any)[0].(map[string]any); entry["cache_write_1h_price"] != nil || entry["cache_read_price"] != nil {
		t.Fatalf("entry = %s", text(entry))
	}
}

func TestPriceFollowsARateChangedInTheSameEdit(t *testing.T) {
	s, f := connected(t)
	apply(t, s, Edits{
		Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(0.5)}},
		Models: []ModelEdit{{GroupID: 1, Model: "Doubao-Seed", Price: &PriceEdit{Input: 1, Output: 2}}},
	})
	if f.group(1)["rate_multiplier"] != 0.5 {
		t.Fatal("rate not saved")
	}
	near(t, offer(t, s, 1, "doubao-seed").InputPrice, 0.000001)
}

func TestResetPrice(t *testing.T) {
	s, f := connected(t)
	p := preview(t, s, Edits{Models: []ModelEdit{{GroupID: 1, Model: "deepseek-v4-pro", ResetPrice: true}}})
	if !strings.Contains(strings.Join(p.Groups[0].Warnings, ""), "没有默认价") {
		t.Fatalf("warnings = %v", p.Groups[0].Warnings)
	}
	apply(t, s, Edits{Models: []ModelEdit{{GroupID: 1, Model: "deepseek-v4-pro", ResetPrice: true}}})
	if got := text(f.group(1)["model_pricing"]); got != "[]" { // null 会被 sub2api 当作不修改
		t.Fatalf("model_pricing = %s", got)
	}
}

func TestGroupSwitchesAndWarnings(t *testing.T) {
	s, f := connected(t)
	p := preview(t, s, Edits{Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(1.2), Active: ptr(false), IsExclusive: ptr(true)}}})
	warnings := strings.Join(p.Groups[0].Warnings, "\n")
	for _, want := range []string{"10 倍", "马上不能调用", "没有授权的用户"} {
		if !strings.Contains(warnings, want) {
			t.Fatalf("missing %q in %q", want, warnings)
		}
	}
	apply(t, s, Edits{Groups: []GroupEdit{{ID: 1, Active: ptr(false)}}})
	if f.group(1)["status"] != "inactive" || f.group(1)["rate_multiplier"] != 0.12 {
		t.Fatalf("group = %v", f.group(1))
	}
	if _, names := public(t, s, ""); names["国模"] != nil {
		t.Fatal("a disabled group is still on the site")
	}
}

func TestApplyRefusesWhatWasNotPreviewed(t *testing.T) {
	s, f := connected(t)
	ctx := context.Background()
	edits := listing(1, false, "Doubao-Seed")
	p := preview(t, s, edits)
	f.group(1)["rate_multiplier"] = 0.3 // 别处改了无关的设置：不影响这次
	if _, err := s.Apply(ctx, edits, p.Fingerprint); err != nil {
		t.Fatal(err)
	}
	edits = listing(1, true, "Doubao-Seed")
	p = preview(t, s, edits)
	f.group(1)["model_allowlist"] = map[string]any{"enabled": true, "models": []any{"deepseek-v4-pro"}}
	before := len(f.puts)
	if _, err := s.Apply(ctx, edits, p.Fingerprint); !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Apply(ctx, listing(1, false, "deepseek-v4-flash"), p.Fingerprint); err == nil {
		t.Fatal("a fingerprint of another edit was accepted")
	}
	if len(f.puts) != before {
		t.Fatal("wrote after a conflict")
	}
}

func TestRevertPutsEverythingBack(t *testing.T) {
	s, f := connected(t)
	ctx := context.Background()
	was := text(f.group(1))
	change := apply(t, s, Edits{
		Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(0.2), IsExclusive: ptr(true)}},
		Models: []ModelEdit{
			{GroupID: 1, Model: "Doubao-Seed", Listed: ptr(false)},
			{GroupID: 1, Model: "deepseek-v4-pro", Price: &PriceEdit{Input: 3, Output: 6}},
		},
	})
	undo, err := s.Revert(ctx, change.ID)
	if err != nil {
		t.Fatal(err)
	}
	if undo.Status != storage.Sub2APIChangeApplied || undo.Error != "" || *undo.RevertsID != change.ID {
		t.Fatalf("undo = %+v", undo)
	}
	var old, now map[string]any
	_ = json.Unmarshal([]byte(was), &old)
	_ = json.Unmarshal([]byte(text(f.group(1))), &now)
	for _, field := range []string{"rate_multiplier", "model_allowlist", "status"} {
		if !matches(old[field], now[field]) {
			t.Fatalf("%s = %s, want %s", field, text(now[field]), text(old[field]))
		}
	}
	entry := now["model_pricing"].([]any)[0].(map[string]any)
	if entry["input_price"] != 0.0000075 || entry["fast_multiplier"] != 2.0 || now["is_exclusive"] != false {
		t.Fatalf("group = %s", text(now))
	}
	if _, err := s.Revert(ctx, change.ID); err == nil {
		t.Fatal("reverted twice")
	}
	if _, err := s.Revert(ctx, undo.ID); err != nil { // 撤销也能再撤销
		t.Fatal(err)
	}
	if f.group(1)["rate_multiplier"] != 0.2 {
		t.Fatal("redo failed")
	}
}

func TestRevertDoesNotOverwriteNewerChanges(t *testing.T) {
	s, f := connected(t)
	change := apply(t, s, Edits{Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(0.2)}}})
	f.group(1)["rate_multiplier"] = 0.25
	if _, err := s.Revert(context.Background(), change.ID); err == nil {
		t.Fatal("a newer rate was overwritten")
	}
	if f.group(1)["rate_multiplier"] != 0.25 {
		t.Fatal("changed anyway")
	}
}

func TestAPartialFailureIsRecordedAndCanBeUndone(t *testing.T) {
	s, f := connected(t)
	f.failPut = 2
	change := apply(t, s, Edits{Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(0.2)}, {ID: 2, RateMultiplier: ptr(0.9)}, {ID: 6, RateMultiplier: ptr(0.6)}}})
	if change.Status != storage.Sub2APIChangePartial || !strings.Contains(change.Error, "Gemini") {
		t.Fatalf("change = %+v", change)
	}
	if !change.Groups[0].Done || change.Groups[1].Done || change.Groups[2].Done {
		t.Fatalf("groups = %+v", change.Groups)
	}
	f.failPut = 0
	if _, err := s.Revert(context.Background(), change.ID); err != nil {
		t.Fatal(err)
	}
	if f.group(1)["rate_multiplier"] != 0.12 || f.group(6)["rate_multiplier"] != 0.5 {
		t.Fatal("undo of a partial change went wrong")
	}
	list, err := s.Changes()
	if err != nil || len(list) != 2 || list[1].Status != storage.Sub2APIChangeReverted {
		t.Fatalf("changes = %+v, err %v", list, err)
	}
	if strings.Contains(text(list), "before\":{") {
		t.Fatal("raw values belong in the database only")
	}
}

func TestRejectsBadEdits(t *testing.T) {
	s, _ := connected(t)
	price := func(in, out float64) Edits {
		return Edits{Models: []ModelEdit{{GroupID: 1, Model: "Doubao-Seed", Price: &PriceEdit{Input: in, Output: out}}}}
	}
	for name, edits := range map[string]Edits{
		"nothing":       {},
		"same rate":     {Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(0.12)}}},
		"zero rate":     {Groups: []GroupEdit{{ID: 1, RateMultiplier: ptr(0.0)}}},
		"unknown group": {Groups: []GroupEdit{{ID: 99, RateMultiplier: ptr(1.0)}}},
		"unknown model": listing(1, false, "nope"),
		"twice":         listing(1, false, "Doubao-Seed", "doubao-seed"),
		"free":          price(0, 1),
		"negative":      price(-1, 1),
		"huge":          price(1, 1e9),
		"image price":   {Models: []ModelEdit{{GroupID: 6, Model: "gpt-image-2", Price: &PriceEdit{Input: 1, Output: 1}}}},
	} {
		if _, err := s.Preview(context.Background(), edits); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestPatternMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, model string
		want           bool
	}{
		{"gpt-6", "GPT-6", true}, {"gpt-6", "gpt-6-sol", false}, {"gpt-*", "gpt-6", true}, {"*-sol", "gpt-6-sol", true},
		{"gpt-*-sol", "gpt-6.1-sol", true}, {"gpt-*-sol", "gpt-sol", false}, {"*", "x", true}, {"a*a", "a", false},
	} {
		if got := patternMatches(c.pattern, c.model); got != c.want {
			t.Errorf("%s ~ %s = %v", c.pattern, c.model, got)
		}
	}
}
