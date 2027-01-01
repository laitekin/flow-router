import test from "node:test"
import assert from "node:assert/strict"

import type { BalanceAlertStatus, Channel } from "@/lib/api-types"
import { collectWebAlerts, layoutPopups, markSeen, parseSeen, pendingAlerts, type WebAlert } from "./web-alerts.ts"

const NOW = Date.parse("2026-12-31T12:00:00Z")
const MINUTE = 60_000
const iso = (offset: number) => new Date(NOW + offset).toISOString()

const channel = (over: Partial<Channel>) =>
  ({ id: 1, name: "甲", monitor_enabled: true, balance_threshold: 0, last_balance: 5, last_error: "", ...over }) as Channel
const status = (over: Partial<BalanceAlertStatus>): BalanceAlertStatus =>
  ({ subject_kind: "channel", subject_id: 1, name: "甲", level: "warn", level_since: iso(-MINUTE), in_use: true, ...over })

test("collects balance and login problems, the most urgent first", () => {
  const list = collectWebAlerts(
    [channel({}), channel({ id: 2, name: "乙", last_balance: 0 }), channel({ id: 3, name: "丙", last_error: "401" })],
    [status({ reason: "余额低于阈值 $10.00" }), status({ subject_id: 2, name: "乙", level: "exhausted" }), status({ subject_id: 3, level: "ok" })],
    NOW,
  )
  assert.deepEqual(list.map((a) => [a.id, a.title, a.detail]), [
    ["channel:2:balance", "乙 余额已耗尽", "当前 $0.00"],
    ["channel:1:balance", "甲 余额偏低", "当前 $5.00，余额低于阈值 $10.00"],
    ["channel:3:login", "丙 登录失败", "401"],
  ])
})

test("paused channels and snoozed balances stay quiet", () => {
  assert.deepEqual(collectWebAlerts([channel({ monitor_enabled: false })], [status({ level: "exhausted" })], NOW), [])
  // 静默时即使低于手填阈值也不弹
  assert.deepEqual(collectWebAlerts([channel({ balance_threshold: 10 })], [status({ snooze_until: iso(MINUTE) })], NOW), [])
  assert.equal(collectWebAlerts([channel({})], [status({ snooze_until: iso(-MINUTE) })], NOW).length, 1)
})

test("the manual threshold counts before a channel has been assessed", () => {
  assert.equal(collectWebAlerts([channel({ balance_threshold: 10 })], [], NOW)[0].detail, "当前 $5.00，低于阈值 $10.00")
})

test("providers link to their own recharge page only when it is a web address", () => {
  const provider = (recharge_url?: string) =>
    collectWebAlerts([], [status({ subject_kind: "provider", recharge_url, budget_remaining: 1 })], NOW)[0].action
  assert.deepEqual(provider("https://pay.example.com"), { label: "去充值", to: "https://pay.example.com" })
  assert.deepEqual(provider("javascript:alert(1)"), { label: "查看", to: "/providers" })
  assert.deepEqual(provider(), { label: "查看", to: "/providers" })
})

const alert = (over: Partial<WebAlert> = {}): WebAlert =>
  ({ id: "a", rank: 1, title: "", detail: "", action: { label: "", to: "/" }, ...over })

test("a closed alert returns only when it gets worse", () => {
  const seen = markSeen([alert({ rank: 2 })], {}, NOW)
  assert.equal(pendingAlerts([alert({ rank: 2 })], seen, NOW + MINUTE).pending.length, 0)
  assert.equal(pendingAlerts([alert({ rank: 1, since: NOW + MINUTE })], seen, NOW + MINUTE).pending.length, 0)
  assert.equal(pendingAlerts([alert({ rank: 3 })], seen, NOW + MINUTE).pending.length, 1)
})

test("a closed alert is forgotten half an hour after it is resolved", () => {
  const seen = markSeen([alert()], {}, NOW)
  const soon = pendingAlerts([], seen, NOW + 10 * MINUTE).seen
  assert.equal(pendingAlerts([alert()], soon, NOW + 11 * MINUTE).pending.length, 0)
  const later = pendingAlerts([], seen, NOW + 31 * MINUTE).seen
  assert.equal(pendingAlerts([alert()], later, NOW + 32 * MINUTE).pending.length, 1)
})

test("reopening the page later repeats only alerts that started since", () => {
  const seen = markSeen([alert()], {}, NOW)
  const tomorrow = NOW + 24 * 60 * MINUTE
  assert.equal(pendingAlerts([alert({ since: NOW - MINUTE })], seen, tomorrow).pending.length, 0)
  assert.equal(pendingAlerts([alert({ since: NOW + 60 * MINUTE })], seen, tomorrow).pending.length, 1)
})

test("more than three alerts become two and a summary", () => {
  const many = ["a", "b", "c", "d"].map((id) => alert({ id }))
  assert.equal(layoutPopups(many.slice(0, 3)).rest.length, 0)
  const { single, rest } = layoutPopups(many)
  assert.deepEqual([single.map((a) => a.id), rest.map((a) => a.id)], [["a", "b"], ["c", "d"]])
})

test("a damaged record is ignored", () => {
  assert.deepEqual(parseSeen("nope"), {})
  assert.deepEqual(parseSeen(null), {})
  assert.deepEqual(parseSeen('{"a":{"rank":1,"at":2},"b":null}'), { a: { rank: 1, at: 2 } })
})

test("cache rewrites come first and pop up again only for a new one", () => {
  const summary = { count: 2, users: 1, amount: 12.69, latest_id: 7 }
  const list = (latest_id: number) => collectWebAlerts([channel({ last_balance: 0 })], [status({ level: "exhausted" })], NOW, { ...summary, latest_id })
  const [first] = list(7)
  assert.deepEqual([first.title, first.detail, first.action.to], ["2 笔大缓存写待处理", "涉及 1 个用户，建议共补 $12.69", "/sub2api/cache-writes"])
  const seen = markSeen([first], {}, NOW)
  assert.ok(!pendingAlerts(list(7), seen, NOW).pending.some((a) => a.id.startsWith("cache-writes")))
  assert.ok(pendingAlerts(list(8), seen, NOW).pending.some((a) => a.id === "cache-writes:8"))
  assert.equal(collectWebAlerts([], [], NOW, { ...summary, count: 0 }).length, 0)
})

test("a line that got worse pops up, and again only if it gets even worse", () => {
  const line = { id: 7, kind: "probe", scope: "电信", started_at: NOW - MINUTE, ended_at: null, severity: 1, rtt: 291, base_rtt: 161, loss_pct: 0, base_loss: 0, users: 2, title: "电信的线路变差", cause: "", advice: "", target: "" } as const
  const [alert] = collectWebAlerts([], [], NOW, null, [line])
  assert.deepEqual([alert.title, alert.detail, alert.action.to], ["电信的线路变差", "往返 161 毫秒 → 291 毫秒，影响 2 个用户", "/line-quality?view=events"])
  const seen = markSeen([alert], {}, NOW)
  assert.equal(pendingAlerts([alert], seen, NOW).pending.length, 0)
  assert.equal(pendingAlerts(collectWebAlerts([], [], NOW, null, [{ ...line, severity: 2 }]), seen, NOW).pending.length, 1)
})
