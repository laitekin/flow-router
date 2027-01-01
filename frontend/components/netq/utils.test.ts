import assert from "node:assert/strict"
import test from "node:test"
import {
  beijingTime, byDay, cellTitle, chartPoints, collectorProblem, hopRows, hourOf, incidentFigures, lastDay, lasted, ms, probeState,
  type HourStat, type Incident, type ProbeLine, type RouteHop,
} from "./utils.ts"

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

test("a gap in the probes stays a gap", () => {
  const p = chartPoints([{ at: 0, rtt: 160, loss: 0, level: 0 }, { at: 30, rtt: 0, loss: 100, level: 2 }, { at: 40, rtt: 300, loss: 5, level: 1 }], 5, 40, 10)
  assert.deepEqual(p.map((x) => x.rtt), [160, null, null, null, 300])
  assert.deepEqual(p.map((x) => x.loss), [0, null, null, 100, 5])
  assert.deepEqual(p.map((x) => x.bad), [null, null, null, null, 300])
})

test("a target says how it is doing", () => {
  const line = (extra: Partial<ProbeLine>, level = 0): ProbeLine => ({
    addr: "a", name: "n", isp: "电信", base: { rtt: 160, loss: 0, windows: 60 }, deaf: false, rtt: 160, loss: 0, last_at: now, points: [{ at: now, rtt: 160, loss: 0, level }], ...extra,
  })
  assert.equal(probeState(line({}), now).level, "good")
  assert.equal(probeState(line({}, 2), now).level, "poor")
  assert.equal(probeState(line({ base: null }), now).text, "还在积累")
  assert.match(probeState(line({ deaf: true }), now).text, /不参与判断/)
  assert.equal(probeState(line({ last_at: now - 3_600_000 }), now).text, "没有新数据")
  assert.equal(probeState(line({ points: [] }), now).text, "还没有数据")
})

test("routes line up hop by hop", () => {
  const hop = (ttl: number): RouteHop => ({ ttl, sent: 5, recv: 5, rtt: ttl, net: "" })
  const rows = hopRows({ target: { addr: "a", name: "n", isp: "电信" }, normal: { at: 0, hops: [hop(1), hop(2), hop(3), hop(4)] }, degraded: { at: 1, hops: [hop(1), hop(2), hop(3)] }, bad_from: 2 })
  assert.deepEqual(rows.map((r) => r.bad), [false, true, true, false])
  assert.equal(rows[3].degraded, undefined)
})

test("an incident in a few words", () => {
  const i = { rtt: 291, base_rtt: 161, loss_pct: 35, base_loss: 2 } as Incident
  assert.equal(incidentFigures(i), "往返 161 毫秒 → 291 毫秒，丢包 2% → 35%")
  assert.equal(incidentFigures({ ...i, rtt: 160, loss_pct: 3 }), "")
  assert.equal(lasted(0, 95 * 60_000), "1 小时 35 分钟")
  assert.equal(lasted(0, 1), "1 分钟")
  assert.equal(beijingTime(now), "1/1 22:20")
})
