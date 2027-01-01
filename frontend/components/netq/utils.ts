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
