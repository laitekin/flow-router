import test from "node:test"
import assert from "node:assert/strict"
import type { SiteGroup, SiteUser } from "./types.ts"
import {
  DEFAULT_LIST, accessForm, accessPatch, attributeText, describeLine, editPatch, listQuery, listToParams, nextSort, parseAmount, parseList, quotaRows, randomPassword, usd,
} from "./utils.ts"

const user = (over: Partial<SiteUser> = {}): SiteUser => ({
  id: 7, email: "u@x.com", username: "u", notes: "", role: "user", status: "active", balance: 5, concurrency: 3, rpm_limit: 0, allowed_groups: null, created_at: "", ...over,
})
const group = (id: number, over: Partial<SiteGroup> = {}): SiteGroup => ({ id, name: `G${id}`, platform: "openai", active: true, is_exclusive: false, subscription: false, rate_multiplier: 1, ...over })
const groups = [group(1), group(2, { is_exclusive: true }), group(3, { is_exclusive: true, active: false }), group(4, { subscription: true })]

test("list state survives the address bar", () => {
  const state = { ...DEFAULT_LIST, search: "a&b", role: "admin", keyGroup: "6", attrs: { 3: "x y" }, sort: "usage_today", desc: false, page: 3, size: 50 }
  assert.deepEqual(parseList(new URLSearchParams(listToParams(state).toString())), state)
  assert.equal(listToParams(DEFAULT_LIST).toString(), "")
  assert.deepEqual(parseList(new URLSearchParams("page=-2&size=7&page_size=9")), DEFAULT_LIST)
  const q = new URLSearchParams(listQuery(state))
  assert.equal(q.get("attr[3]"), "x y")
  assert.equal(q.get("sort_by"), "usage_today")
  assert.equal(q.get("sort_order"), "asc")
})

test("a header cycles through both orders and back", () => {
  const a = nextSort(DEFAULT_LIST, "balance")
  const b = nextSort(a, "balance")
  assert.deepEqual([a.sort, a.desc, b.sort, b.desc], ["balance", true, "balance", false])
  assert.equal(nextSort(b, "balance").sort, DEFAULT_LIST.sort)
})

test("editing sends only what changed", () => {
  const form = { email: "u@x.com ", password: "", username: "u", notes: "vip", role: "user" as const, concurrency: "3", rpm: "0" }
  assert.deepEqual(editPatch(user(), form), { patch: { notes: "vip" } })
  assert.ok("error" in editPatch(user(), { ...form, concurrency: "-1" }))
  assert.ok("error" in editPatch(user(), { ...form, password: "123" }))
})

test("opening and saving group access without a change sends nothing", () => {
  for (const u of [user(), user({ allowed_groups: [2, 3] }), user({ allowed_groups: [1], restrict_public_groups: true, group_rates: { 1: 0.4 } })]) {
    assert.deepEqual(accessPatch(u, groups, accessForm(u, groups)), { patch: {} })
  }
})

test("group access keeps grants the page does not show", () => {
  const u = user({ allowed_groups: [3], group_rates: { 1: 0.4 } })
  const form = accessForm(u, groups)
  form.selected.add(2)
  form.rates = { 1: "", 2: "0.3" }
  assert.deepEqual(accessPatch(u, groups, form), { patch: { allowed_groups: [3, 2], group_rates: { 1: null, 2: 0.3 } } })
  form.restrict = true
  form.selected.delete(1)
  assert.deepEqual((accessPatch(u, groups, form) as { patch: object }).patch, { allowed_groups: [3, 2], restrict_public_groups: true, group_rates: { 1: null, 2: 0.3 } })
  assert.ok("error" in accessPatch(u, groups, { ...form, rates: { 2: "abc" } }))
})

test("amounts", () => {
  assert.deepEqual([usd(5), usd(0), usd(0.0012), usd(-1.5), usd(null)], ["$5.00", "$0.00", "$0.0012", "-$1.50", "—"])
  assert.deepEqual([parseAmount(""), parseAmount("0"), parseAmount("-1"), parseAmount("x"), parseAmount(" 2.5 ")], [null, 0, undefined, undefined, 2.5])
})

test("quota rows cover every platform, known or not", () => {
  const rows = quotaRows([{ platform: "openai", daily_limit_usd: 5 }, { platform: "newone", weekly_usage_usd: 1 }])
  assert.equal(rows.find((r) => r.platform === "openai")?.daily_limit_usd, 5)
  assert.equal(rows.at(-1)?.platform, "newone")
  assert.equal(rows.find((r) => r.platform === "gemini")?.monthly_limit_usd, null)
})

test("attributes and changes read like sentences", () => {
  const def = { id: 1, key: "k", name: "来源", description: "", type: "multi_select" as const, options: [{ value: "a", label: "朋友" }], required: false, placeholder: "", enabled: true }
  assert.equal(attributeText(def, '["a","b"]'), "朋友、b")
  assert.equal(attributeText(def, "broken"), "")
  const say = (line: object) => describeLine(line as never, groups, [def])
  assert.deepEqual(say({ field: "status", before: "active", after: "disabled" }), ["状态：正常 → 已停用"])
  assert.deepEqual(say({ field: "allowed_groups", before: [1], after: [2] }), ["授权 G2", "取消授权 G1"])
  assert.deepEqual(say({ field: "group_rates", before: { 1: 0.4 }, after: { 1: null, 2: 0.3 } }), ["G1 专属倍率：0.4 → 无", "G2 专属倍率：无 → 0.3"])
  assert.deepEqual(say({ field: "group", before: 0, after: 9 }), ["分组：未分组 → 分组 #9"])
  assert.deepEqual(say({ field: "notes", before: "", after: "常客" }), ["备注：空 → 常客"])
  assert.deepEqual(say({ field: "rpm_limit", before: 0, after: 60 }), ["每分钟请求数：0 → 60"])
  assert.deepEqual(say({ field: "concurrency", after: 0 }), ["并发数：0"])
  assert.deepEqual(say({ field: "attributes", after: { 1: "" } }), ["来源：清空"])
})

test("passwords", () => {
  const p = randomPassword()
  assert.match(p, /^[A-Za-z2-9]{16}$/)
  assert.notEqual(p, randomPassword())
})
