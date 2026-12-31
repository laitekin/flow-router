import assert from "node:assert/strict"
import test from "node:test"
import {
  bestProto, checkTargets, diffGroup, edit, groupHealth, kindOf, knownProblems, lineIndex, pathOf, place, rebase, rewind,
  type Board, type BoardGroup, type BoardRoute, type LineInfo, type Settings,
} from "./board.ts"

const on: Settings = { failover: true, failover_on_4xx: false, balance_failover: true, retry_count: 0 }
const r = (line: string, protocol: BoardRoute["protocol"] = "auto", id?: number): BoardRoute => ({ id, line, protocol })
const group = (over: Partial<BoardGroup> = {}): BoardGroup => ({
  id: 1, name: "DeepSeek 专用", version: "v1", requests: 10, demand: { openai_chat: 80, openai_responses: 20 },
  models: ["deepseek-v4-pro"], settings: on, routes: [r("a", "openai_chat", 1), r("b", "openai_chat", 2)], ...over,
})
const board = (over: Partial<Board> = {}): Board => ({
  upstreams: [
    { channel_id: 1, name: "甲", balance: 10, lines: [{ key: "a", name: "国模" }, { key: "c", name: "GPT 稳定" }] },
    { channel_id: 2, name: "乙", balance: 0.2, lines: [{ key: "b", name: "国模 2" }] },
  ],
  groups: [group()], stats: {}, facts: [], history: [], at: "", ...over,
})
const line = (key: string, over: Partial<LineInfo> = {}): LineInfo => ({ key, name: key, upstream: "甲", pool: "甲", kind: "cn", ...over })
const fact = (kept: boolean) => [{ line: "a", protocol: "openai_responses" as const, reasoning_kept: kept, model: "m", tested_at: "" }]

test("names map to a kind", () => {
  assert.equal(kindOf("CCMAX满血"), "claude")
  assert.equal(kindOf("GPT-Image-原生MAX"), "image")
  assert.equal(kindOf("国模稳定分组"), "cn")
  assert.equal(kindOf("Codex-pro"), "gpt")
  assert.equal(kindOf("稳定007", "良心中转"), "other")
  // 组里实际用的模型比组名可靠
  assert.equal(kindOf("claude-opus-5-6", "GPT 综合"), "claude")
})

test("placing moves an existing line or inserts a new one", () => {
  const rows = [r("a"), r("b"), r("c")]
  const keys = (x: BoardRoute[]) => x.map((y) => y.line).join("")
  assert.equal(keys(place(rows, r("a"), 3)), "bca")
  assert.equal(keys(place(rows, r("c"), 0)), "cab")
  assert.equal(keys(place(rows, r("a"), 1)), "abc")
  assert.equal(keys(place(rows, r("d"), 1)), "adbc")
  // 移动时保留原来的路由，不能变成新的
  assert.equal(place([r("a", "openai_chat", 7), r("b")], r("a"), 2)[1].id, 7)
})

test("undoing an edit by hand leaves no draft", () => {
  const g = group()
  const changed = edit({}, g, { routes: [r("b", "openai_chat"), r("a", "openai_chat")] })
  assert.ok(changed[1])
  assert.deepEqual(edit(changed, g, { routes: g.routes }), {})
})

test("protocol rules match how the gateway converts", () => {
  assert.equal(pathOf("claude", line("a"), "auto", "openai_chat", []).to, "anthropic")
  assert.equal(pathOf("claude", line("a"), "openai_chat", "anthropic", []).level, 3)
  assert.equal(pathOf("gpt", line("a"), "openai_chat", "openai_responses", []).level, 3)
  assert.equal(pathOf("gpt", line("a"), "auto", "openai_responses", []).level, 0)
  assert.equal(pathOf("cn", line("a"), "openai_chat", "openai_responses", []).level, 0)
  assert.equal(pathOf("cn", line("a"), "anthropic", "openai_chat", []).level, 3)
  // 直连渠道自己设了协议时，「自动」用的是它
  assert.equal(pathOf("cn", line("p", { protocol: "openai_chat" }), "auto", "openai_responses", []).to, "openai_chat")
})

test("measured facts decide what is unknown", () => {
  const at = (facts: Board["facts"]) => pathOf("cn", line("a"), "auto", "openai_responses", facts).level
  assert.equal(at([]), 2)
  assert.equal(at(fact(true)), 0)
  assert.equal(at(fact(false)), 3)
  assert.equal(pathOf("cn", line("b"), "auto", "openai_responses", fact(false)).level, 2)
  assert.equal(bestProto(group(), line("a"), "auto", fact(false)), "openai_chat")
  assert.equal(bestProto(group({ models: ["gpt-5.6-sol"], demand: { openai_responses: 9 } }), line("a"), "auto", []), "auto")
})

test("group warnings name the real problem", () => {
  const b = board()
  const lines = lineIndex(b)
  const health = (over: Partial<BoardGroup>, extra: Partial<Board> = {}) => {
    const g = group(over)
    return groupHealth(g, g, { ...b, ...extra }, lines)
  }
  assert.deepEqual(health({ routes: [] }).warnings, ["没有线路，请求会全部失败"])
  assert.deepEqual(health({ routes: [r("a", "openai_chat")] }).warnings, ["没有备用"])
  const low = health({})
  assert.deepEqual(low.risks, ["", "余额不足"])
  assert.deepEqual(low.warnings, ["备用都不可靠"])
  assert.deepEqual(health({ settings: { ...on, failover: false } }).warnings, ["没开自动切换，备用不会生效"])
  assert.ok(health({}, { stats: { 1: { total: 100, ok: 80 } } }).warnings.includes("主线路成功率 80%"))
  assert.equal(health({}, { stats: { 1: { total: 94, ok: 0, web_page: true } } }).risks[0], "返回网页，不可用")
})

test("the change list covers order, lines, protocol and settings", () => {
  const b = board()
  const g = b.groups[0]
  const lines = lineIndex(b)
  const texts = (routes: BoardRoute[], settings = on, over = {}) => diffGroup({ ...g, ...over }, { routes, settings }, lines).map((c) => c.text)
  assert.deepEqual(texts(g.routes), [])
  assert.deepEqual(texts([g.routes[1], g.routes[0]]), ["主线路换成 乙「国模 2」"])
  assert.deepEqual(texts([r("a", "auto"), r("c")]), ["加入备用 甲「GPT 稳定」", "撤下 乙「国模 2」", "甲「国模」 协议 Chat → 自动"])
  assert.deepEqual(texts([]), ["没有线路了，请求会全部失败", "撤下 甲「国模」", "撤下 乙「国模 2」"])
  assert.deepEqual(texts(g.routes, { ...on, failover: false, retry_count: 1 }), ["关闭「失败自动切备用」", "同一条上重试 0 次 → 1 次"])
  assert.equal(texts([g.routes[0]], on, { shared: true }).at(-1), "这个组有同价线路在按比例分流，应用后改成固定先后")
})

test("only new, promoted or re-protocolled lines are checked", () => {
  const b = board()
  const lines = lineIndex(b)
  const names = (routes: BoardRoute[]) => checkTargets(b, { 1: { routes, settings: on } }, lines).map((t) => t.line.key)
  assert.deepEqual(checkTargets(b, {}, lines), [])
  assert.deepEqual(names([r("b", "openai_chat", 2), r("a", "openai_chat", 1)]), ["b"])
  assert.deepEqual(names([r("a", "auto", 1), r("b", "openai_chat", 2), r("c")]), ["a", "c"])
  const [target] = checkTargets(b, { 1: { routes: [r("b", "anthropic", 2)], settings: on } }, lines)
  assert.equal(target.inbound, "openai_chat")
  assert.deepEqual(knownProblems(target, b).map((p) => [p.text, !!p.protocol]), [
    ["余额只有 0.20", false], ["Chat 用户（80%）：转换，历史思考带不过去", true],
  ])
})

test("going back undoes later changes too", () => {
  const state = (...keys: string[]) => ({ routes: keys.map((k) => r(k, "openai_chat")), settings: on })
  const b = board({
    history: [
      { id: 3, created_at: "", groups: [{ group_id: 1, name: "", before: state("b", "a"), after: state("a", "b") }] },
      { id: 2, created_at: "", groups: [{ group_id: 1, name: "", before: state("a"), after: state("b", "a") }, { group_id: 9, name: "gone", before: state(), after: state() }] },
      { id: 1, created_at: "", groups: [{ group_id: 1, name: "", before: state(), after: state("a") }] },
    ],
  })
  assert.equal(rewind(b, 3)[1].routes.map((x) => x.line).join(""), "ba")
  assert.equal(rewind(b, 2)[1].routes.map((x) => x.line).join(""), "a")
})

test("a draft survives a reload unless its group changed", () => {
  const before = board({ groups: [group(), group({ id: 2, name: "B" })] })
  const draft = { 1: { routes: [r("b")], settings: on }, 2: { routes: [r("b")], settings: on } }
  const after = board({ groups: [group(), group({ id: 2, name: "B", version: "v2" })] })
  const got = rebase(draft, before, after)
  assert.deepEqual(Object.keys(got.draft), ["1"])
  assert.deepEqual(got.lost, ["B"])
})
