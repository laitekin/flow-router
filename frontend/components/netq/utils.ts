// 线路质量页面的类型和纯函数，不依赖 React，用 node --test 覆盖

export type Level = "good" | "fair" | "poor" | "unknown"
export interface Stat {
  requests: number
  samples: number
  p50: number
  p95: number
  edge: number
  origin: number
  loss_pct: number
  abort_pct: number
  level: Level
}
export interface Line extends Stat { isp: string; route: string; route_name: string; users: number }
export interface HourStat extends Stat { at: number }
export interface Segments { edge: number; origin: number; site: number; upstream: number; samples: number }
export interface Overview {
  verdict: string
  level: Level
  notes: string[]
  lines: Line[]
  carriers: Carrier[]
  all: Stat
  segments: Segments
  collectors: { host: string; version: string; last_seen: number }[]
  hours: Record<string, HourStat[]>
  from: number
  to: number
}
export interface Timeline {
  hours: HourStat[]
  evening: Stat
  dawn: Stat
  peak: number
  options: Record<"isp" | "province" | "route", string[]>
  route_names: Record<string, string>
}
export interface UserLine extends Stat {
  user_id: number
  email: string
  ip: string
  places: string[]
  routes: string[]
  last_at: number
  blame: "ok" | "line" | "upstream" | "unknown"
  segments: Segments
}

export const LEVEL_LABEL: Record<Level, string> = { good: "好", fair: "一般", poor: "差", unknown: "样本不足" }
export const BLAME_LABEL: Record<UserLine["blame"], string> = { ok: "正常", line: "慢在线路", upstream: "慢在上游", unknown: "还看不出" }

export const ms = (n: number) => (n > 0 ? (n >= 10_000 ? `${(n / 1000).toFixed(1)} 秒` : `${Math.round(n)} 毫秒`) : "—")
export const percent = (n: number, requests: number) => (requests > 0 ? `${n}%` : "—")

const HOUR = 3_600_000
const BEIJING = 8 * HOUR

export interface Cell { at: number; stat?: HourStat }

/** 最近 24 个整点，从早到晚，没有数据的也占一格。 */
export function lastDay(hours: HourStat[], now: number): Cell[] {
  const by = new Map(hours.map((h) => [h.at, h]))
  const end = now - (now % HOUR)
  return Array.from({ length: 24 }, (_, i) => end - (23 - i) * HOUR).map((at) => ({ at, stat: by.get(at) }))
}

export const hourOf = (at: number) => Math.floor(((at + BEIJING) % (24 * HOUR)) / HOUR)

/** 按北京时间的日期分行，每行 24 格，最近的一天在最上面。 */
export function byDay(hours: HourStat[], days: number, now: number): { day: string; cells: Cell[] }[] {
  const by = new Map(hours.map((h) => [h.at, h]))
  const today = now + BEIJING - ((now + BEIJING) % (24 * HOUR)) - BEIJING
  return Array.from({ length: days }, (_, d) => {
    const start = today - d * 24 * HOUR
    const date = new Date(start + BEIJING)
    return {
      day: `${date.getUTCMonth() + 1}/${date.getUTCDate()}`,
      cells: Array.from({ length: 24 }, (_, h) => start + h * HOUR).map((at) => ({ at, stat: by.get(at) })),
    }
  })
}

export function cellTitle(cell: Cell): string {
  const date = new Date(cell.at + BEIJING)
  const when = `${date.getUTCMonth() + 1}/${date.getUTCDate()} ${date.getUTCHours()} 点`
  const s = cell.stat
  if (!s) return `${when}，没有请求`
  return `${when}，${s.requests} 次请求，往返 ${ms(s.p50)}，重传 ${s.loss_pct}%，${LEVEL_LABEL[s.level]}`
}

/** 采集器的状态：null 表示正常。 */
export function collectorProblem(collectors: Overview["collectors"], now: number): string | null {
  if (collectors.length === 0) return "采集器还没有上报过，所以没有数据。"
  const quiet = Math.floor((now - Math.max(...collectors.map((c) => c.last_seen))) / 60_000)
  return quiet >= 5 ? `采集器已经 ${quiet >= 120 ? `${Math.floor(quiet / 60)} 小时` : `${quiet} 分钟`}没有上报，下面不是最新的。` : null
}

export const beijingTime = (at: number) => {
  const d = new Date(at + BEIJING)
  const two = (n: number) => String(n).padStart(2, "0")
  return `${d.getUTCMonth() + 1}/${d.getUTCDate()} ${two(d.getUTCHours())}:${two(d.getUTCMinutes())}`
}

// ---- 拨测 ----

export interface ProbePoint { at: number; rtt: number; loss: number; level: number }
export interface ProbeLine {
  addr: string
  name: string
  isp: string
  base: { rtt: number; loss: number; windows: number } | null
  deaf: boolean
  rtt: number
  loss: number
  last_at: number
  points: ProbePoint[]
}
export interface Probes { step: number; from: number; to: number; lines: ProbeLine[] }

/** 参照点单独放最后，运营商按固定顺序。 */
export const PROBE_GROUPS = ["电信", "联通", "移动", "参照"] as const

export interface ChartPoint { at: number; rtt: number | null; loss: number | null; bad: number | null }

/** 补齐中间断掉的点，曲线才会断开，而不是拉一条直线过去。 */
export function chartPoints(points: ProbePoint[], from: number, to: number, step: number): ChartPoint[] {
  const by = new Map(points.map((p) => [p.at, p]))
  const out: ChartPoint[] = []
  for (let at = from - (from % step); at <= to; at += step) {
    const p = by.get(at)
    const rtt = p && p.rtt > 0 ? p.rtt : null
    out.push({ at, rtt, loss: p ? p.loss : null, bad: p && p.level > 0 ? rtt : null })
  }
  return out
}

export function probeState(line: ProbeLine, now: number): { level: Level; text: string } {
  const last = line.points.at(-1)
  if (!last) return { level: "unknown", text: "还没有数据" }
  if (now - line.last_at > 15 * 60_000) return { level: "unknown", text: "没有新数据" }
  if (line.deaf) return { level: "unknown", text: "平时就不怎么回应，不参与判断" }
  if (!line.base) return { level: "unknown", text: "还在积累" }
  return last.level === 0 ? { level: "good", text: "正常" } : last.level === 1 ? { level: "fair", text: "变差" } : { level: "poor", text: "很差" }
}

// ---- 路由和事件 ----

export interface RouteHop { ttl: number; ip?: string; sent: number; recv: number; rtt?: number; net: string }
export interface Route { at: number; hops: RouteHop[] }
export interface RouteCompare { target: { addr: string; name: string; isp: string }; normal: Route | null; degraded: Route | null; bad_from: number }

export interface HopRow { ttl: number; normal?: RouteHop; degraded?: RouteHop; bad: boolean }

export function hopRows(r: RouteCompare): HopRow[] {
  const count = Math.max(r.normal?.hops.length ?? 0, r.degraded?.hops.length ?? 0)
  return Array.from({ length: count }, (_, i) => ({
    ttl: i + 1,
    normal: r.normal?.hops[i],
    degraded: r.degraded?.hops[i],
    bad: r.bad_from > 0 && i + 1 >= r.bad_from && i < (r.degraded?.hops.length ?? 0),
  }))
}

export interface Incident {
  id: number
  kind: "probe" | "users"
  scope: string
  started_at: number
  ended_at: number | null
  severity: number
  rtt: number
  base_rtt: number
  loss_pct: number
  base_loss: number
  users: number
  title: string
  cause: string
  advice: string
  target: string
}

export function lasted(from: number, to: number): string {
  const m = Math.max(1, Math.round((to - from) / 60_000))
  return m < 60 ? `${m} 分钟` : `${Math.floor(m / 60)} 小时 ${m % 60} 分钟`
}

/** 最差时和平时比，挑变化大的说。 */
export function incidentFigures(i: Incident): string {
  const parts: string[] = []
  if (i.rtt > i.base_rtt) parts.push(`往返 ${ms(i.base_rtt)} → ${ms(i.rtt)}`)
  if (i.loss_pct - i.base_loss >= 5) parts.push(`丢包 ${Math.round(i.base_loss)}% → ${Math.round(i.loss_pct)}%`)
  return parts.join("，")
}

// ---- 总览的主角区 ----

export interface Carrier extends Stat { isp: string; users: number; segments: Segments }

const WORD: Record<Level, string> = { good: "正常", fair: "偏慢", poor: "很慢", unknown: "样本还不够" }

/** 选中一家运营商时的一句话：怎么样，主要从哪进来。 */
export function carrierSentence(c: Carrier, lines: Line[]): string {
  const mine = lines.filter((l) => l.isp === c.isp)
  const main = mine[0]
  if (!main) return `${c.isp}${WORD[c.level]}`
  if (mine.length === 1) return `${c.isp}${WORD[c.level]}，都走${main.route_name}`
  const share = Math.round((main.requests / c.requests) * 100)
  return `${c.isp}${WORD[c.level]}，${share}% 的请求走${main.route_name}`
}

export type HourRow = { at: number } & Record<string, number | null>

/** 一小时里只有一两次请求的，一个人就能把曲线拉得忽高忽低，不画。 */
const DRAWABLE = 3

/** 每个整点一行，每家运营商一列；没有延迟数据的是空。 */
export function hourRows(hours: Record<string, HourStat[]>, from: number, to: number): HourRow[] {
  const rows = new Map<number, HourRow>()
  for (let at = from - (from % HOUR); at <= to; at += HOUR) rows.set(at, { at } as HourRow)
  for (const [isp, list] of Object.entries(hours)) {
    for (const row of rows.values()) row[isp] = null
    for (const h of list) {
      const row = rows.get(h.at)
      if (row && h.p50 > 0 && h.samples >= DRAWABLE) row[isp] = h.p50
    }
  }
  return [...rows.values()]
}

// ---- 详情：往下看一条线路、一个用户或一个小时 ----

export type Pick =
  | { kind: "line"; isp: string; route: string }
  | { kind: "user"; person: string }
  | { kind: "hour"; isp: string; at: number; route: string }

/** 写进网址的样子，刷新和分享都还在。 */
export function pickKey(p: Pick): string {
  return p.kind === "line" ? `line~${p.isp}~${p.route}` : p.kind === "user" ? `user~${p.person}` : `hour~${p.isp}~${p.at}~${p.route}`
}

export function parsePick(key: string | null): Pick | null {
  const [kind, a, b, c] = (key ?? "").split("~")
  if (kind === "line" && a && b) return { kind, isp: a, route: b }
  if (kind === "user" && a) return { kind, person: a }
  if (kind === "hour" && Number(b) > 0) return { kind, isp: a, at: Number(b), route: c ?? "" }
  return null
}

export function pickQuery(p: Pick, hours: string, slowest: boolean, now: number): string {
  const q = new URLSearchParams()
  if (p.kind === "user") q.set("person", p.person)
  else {
    if (p.isp) q.set("isp", p.isp)
    if (p.route) q.set("route", p.route)
  }
  if (p.kind === "hour") {
    q.set("at", String(p.at))
    // 取到那个小时为止就够
    hours = String(Math.min(720, Math.ceil((now - p.at) / HOUR) + 1))
  }
  q.set("hours", hours)
  if (slowest) q.set("sort", "slow")
  return q.toString()
}

/** 同一组里的上一条或下一条，到头了就停住。 */
export function neighbour(keys: string[], key: string, step: 1 | -1): string | null {
  const i = keys.indexOf(key)
  return i < 0 ? null : keys[i + step] ?? null
}

export const personOf = (u: { user_id: number; ip: string }) => (u.user_id > 0 ? String(u.user_id) : u.ip)

export interface NetRequest {
  at: number
  duration: number
  status: number
  aborted: boolean
  user_id: number
  email: string
  ip: string
  place: string
  route_name: string
  rtt: number
  edge: number
  origin: number
  loss_pct: number
  first_token: number | null
  upstream: number | null
}
export interface Detail extends Stat { segments: Segments; users: UserLine[]; list: NetRequest[] }

export const seconds = (n: number) => (n < 1000 ? `${Math.round(n)} 毫秒` : `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)} 秒`)

// ---- 从用户那边测 ----

export type EntryPick = "main" | "direct" | "same" | "unsure"
export interface CheckCarrier { isp: string; users: number; checks: number; main: number; direct: number; pick: EntryPick }
export interface CheckPerson { user_id: number; email: string; place: string; isp: string; checks: number; main: number; direct: number; pick: EntryPick; last_at: number }
export interface Reach { cold: number; warm: number[]; fails: number }
export interface CheckDetail {
  main: Reach
  direct: Reach
  os?: string
  proxy?: boolean
  steps?: Partial<Record<"main" | "direct", { dns: number; connect: number; tls: number; first: number }>>
  ping?: Partial<Record<"main" | "direct", { loss: number; avg: number }>>
  trace?: string[]
}
export interface CheckRow {
  id: number
  at: number
  source: "web" | "cmd"
  code: string
  user_id: number
  email: string
  ip: string
  place: string
  route_name: string
  main: number
  direct: number
  detail: CheckDetail | null
}
export interface Checks { carriers: CheckCarrier[]; people: CheckPerson[]; list: CheckRow[]; needs: [number, number] }
export interface CheckSettings { main_url: string; direct_url: string; portal_url: string; enabled: boolean }
export interface CheckCommand { code: string; shell: string; powershell: string; expires_at: number }

export const PICK_LABEL: Record<EntryPick, string> = { main: "走主入口", direct: "走直连", same: "差不多", unsure: "还看不准" }

/** 最上面的一句话：先说能下结论、影响人最多的。 */
export function checksVerdict(c: Checks): string {
  const sure = c.carriers.filter((x) => x.pick === "main" || x.pick === "direct").sort((a, b) => b.users - a.users)
  if (sure.length > 0) {
    return sure.map((x) => {
      const [fast, slow] = x.pick === "direct" ? [x.direct, x.main] : [x.main, x.direct]
      const by = fast > 0 && slow > 0 ? `，快 ${Math.round(slow - fast)} 毫秒` : "，另一个连不上"
      return `${x.isp}用户该${PICK_LABEL[x.pick]}${by}`
    }).join("；") + "。"
  }
  if (c.list.length === 0) return "还没有人测过。"
  if (c.carriers.some((x) => x.pick === "same")) return "两个入口差不多，不用换。"
  return "测得还不够，先不下结论。"
}

/** 诊断命令测的这一次，问题大概在哪。看不出就不说。 */
export function checkFinding(row: CheckRow): string | null {
  const d = row.detail
  if (!d) return null
  if (d.proxy) return "他的终端开着代理，测到的是代理的线路，不是他自己的网络。"
  if (row.main === 0 && row.direct === 0) return "两个入口都连不上，多半是他本地网络的问题。"
  if (row.main === 0) return "主入口连不上，直连正常。"
  if (row.direct === 0) return "直连连不上，主入口正常。"
  const loss = d.ping?.direct?.loss ?? 0
  if (loss >= 10 && loss < 100) return `直连丢包 ${loss}%，会时快时慢。`
  const dns = Math.max(d.steps?.main?.dns ?? 0, d.steps?.direct?.dns ?? 0)
  if (dns >= 300) return `解析域名就要 ${Math.round(dns)} 毫秒，建议他换一个 DNS。`
  return null
}
