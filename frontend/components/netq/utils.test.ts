import assert from "node:assert/strict"
import test from "node:test"
import { byDay, cellTitle, collectorProblem, hourOf, lastDay, ms, type HourStat } from "./utils.ts"

const at = (iso: string) => Date.parse(iso)
const stat = (when: string): HourStat => ({ at: at(when), requests: 30, samples: 30, p50: 391, p95: 450, edge: 241, origin: 150, loss_pct: 0.5, abort_pct: 0, level: "poor" })
const now = at("2027-01-01T14:20:00Z") // 北京时间 22:20

test("the last day always has 24 cells ending now", () => {
  const cells = lastDay([stat("2027-01-01T14:00:00Z"), stat("2026-12-31T10:00:00Z")], now)
  assert.equal(cells.length, 24)
  assert.equal(hourOf(cells[23].at), 22)
  assert.ok(cells[23].stat)
  assert.equal(cells.filter((c) => c.stat).length, 1)
})

test("days are split at Beijing midnight, newest first", () => {
  const days = byDay([stat("2026-12-31T16:00:00Z"), stat("2026-12-31T15:00:00Z")], 2, now)
  assert.deepEqual(days.map((d) => d.day), ["1/1", "12/31"])
  assert.ok(days[0].cells[0].stat)
  assert.ok(days[1].cells[23].stat)
  assert.equal(cellTitle(days[0].cells[0]), "1/1 0 点，30 次请求，往返 391 毫秒，重传 0.5%，差")
  assert.equal(cellTitle(days[0].cells[5]), "1/1 5 点，没有请求")
})

test("a silent collector is called out", () => {
  const seen = (minutes: number) => [{ host: "h", version: "v", last_seen: now - minutes * 60_000 }]
  assert.equal(collectorProblem(seen(1), now), null)
  assert.match(collectorProblem(seen(9), now)!, /9 分钟/)
  assert.match(collectorProblem(seen(300), now)!, /5 小时/)
  assert.match(collectorProblem([], now)!, /还没有上报过/)
  assert.deepEqual([0, 391.4, 12_300].map(ms), ["—", "391 毫秒", "12.3 秒"])
})
