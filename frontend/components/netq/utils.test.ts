import assert from "node:assert/strict"
import test from "node:test"
import {
  beijingTime, byDay, carrierSentence, checkFinding, checksVerdict, hourRows, neighbour, parsePick, pickKey, pickQuery, seconds, cellTitle, chartPoints, collectorProblem, hopRows, hourOf, incidentFigures, lastDay, lasted, ms, probeState,
  type Carrier, type Checks, type CheckRow, type HourStat, type Incident, type Line, type Pick, type ProbeLine, type RouteHop,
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

test("what a detail shows survives the address bar", () => {
  const picks: Pick[] = [{ kind: "line", isp: "电信", route: "AMS" }, { kind: "user", person: "4026" }, { kind: "user", person: "2408::1" }, { kind: "hour", isp: "", at: now, route: "" }, { kind: "hour", isp: "移动", at: now, route: "HKG" }]
  for (const p of picks) assert.deepEqual(parsePick(pickKey(p)), p)
  for (const bad of [null, "", "line~电信", "hour~电信~x", "nope~1"]) assert.equal(parsePick(bad), null)
  assert.equal(pickQuery(picks[0], "168", true, now), "isp=%E7%94%B5%E4%BF%A1&route=AMS&hours=168&sort=slow")
  assert.equal(pickQuery({ kind: "hour", isp: "", at: now - 5 * 3_600_000, route: "" }, "24", false, now), `at=${now - 5 * 3_600_000}&hours=6`)
})

test("arrow keys stop at the ends", () => {
  assert.equal(neighbour(["a", "b"], "a", 1), "b")
  assert.equal(neighbour(["a", "b"], "b", 1), null)
  assert.equal(neighbour(["a", "b"], "gone", 1), null)
})

test("one sentence for a carrier", () => {
  const c = { isp: "电信", level: "poor", requests: 200 } as Carrier
  const line = (isp: string, route_name: string, requests: number) => ({ isp, route_name, requests }) as Line
  assert.equal(carrierSentence(c, [line("移动", "香港", 900), line("电信", "阿姆斯特丹", 150), line("电信", "直连入口", 50)]), "电信很慢，75% 的请求走阿姆斯特丹")
  assert.equal(carrierSentence({ ...c, level: "good" }, [line("电信", "直连入口", 200)]), "电信正常，都走直连入口")
})

test("hours without requests stay empty on the chart", () => {
  const h = 3_600_000, top = now - (now % h)
  const rows = hourRows({ 电信: [{ at: top - h, p50: 300, samples: 3 } as HourStat, { at: top, p50: 90, samples: 2 } as HourStat], 移动: [{ at: top, p50: 0, samples: 0 } as HourStat] }, top - 2 * h + 5, now)
  assert.deepEqual(rows, [{ at: top - 2 * h, 电信: null, 移动: null }, { at: top - h, 电信: 300, 移动: null }, { at: top, 电信: null, 移动: null }])
  assert.deepEqual([320, 3200, 22_400].map(seconds), ["320 毫秒", "3.2 秒", "22 秒"])
})

test("the recommendation in one sentence", () => {
  const carrier = (isp: string, pick: string, users: number, main: number, direct: number) => ({ isp, pick, users, main, direct, checks: 9 }) as Checks["carriers"][number]
  const c = (carriers: Checks["carriers"], n = 1) => ({ carriers, people: [], list: Array(n).fill({}), needs: [3, 2] }) as Checks
  assert.equal(checksVerdict(c([carrier("电信", "main", 2, 180, 0), carrier("移动", "direct", 3, 326, 190), carrier("联通", "unsure", 1, 1, 1)])), "移动用户该走直连，快 136 毫秒；电信用户该走主入口，另一个连不上。")
  assert.equal(checksVerdict(c([], 0)), "还没有人测过。")
  assert.equal(checksVerdict(c([carrier("移动", "unsure", 1, 1, 1)])), "测得还不够，先不下结论。")
  assert.equal(checksVerdict(c([carrier("移动", "same", 2, 200, 195)])), "两个入口差不多，不用换。")
})

test("what a diagnosis points at", () => {
  const row = (main: number, direct: number, detail = {}) => ({ main, direct, detail: { main: {}, direct: {}, ...detail } }) as unknown as CheckRow
  assert.match(checkFinding(row(300, 200, { proxy: true }))!, /代理/)
  assert.match(checkFinding(row(0, 0))!, /本地网络/)
  assert.match(checkFinding(row(0, 200))!, /主入口连不上/)
  assert.match(checkFinding(row(300, 200, { ping: { direct: { loss: 20, avg: 180 } } }))!, /丢包 20%/)
  assert.equal(checkFinding(row(300, 200, { ping: { direct: { loss: 100, avg: 0 } } })), null) // 只是不回应 ping
  assert.match(checkFinding(row(300, 200, { steps: { main: { dns: 800 } } }))!, /DNS/)
  assert.equal(checkFinding(row(300, 200)), null)
})
