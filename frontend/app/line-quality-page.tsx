import { EmptyState, NoMatches } from "@/components/empty-state"
import { useState, type ReactNode } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { Fresh, LoadingPanel } from "@/components/load-boundary"
import {
  BLAME_LABEL, byDay, cellTitle, collectorProblem, hourOf, lastDay, LEVEL_LABEL, ms, percent,
  type Cell, type Level, type Overview, type Segments, type Timeline, type UserLine,
} from "@/components/netq/utils"
import { EventsTab, OpenIncidents } from "@/components/netq/events-tab"
import { LevelBadge, Problem } from "@/components/netq/parts"
import { ProbesTab } from "@/components/netq/probes-tab"
import { Pick } from "@/components/site-users/parts"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { relativeTime } from "@/lib/format"
import { useNetq } from "@/lib/queries"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"

const VIEWS = [["overview", "总览"], ["timeline", "分时"], ["users", "用户"], ["probes", "拨测"], ["events", "事件"]] as const
type View = (typeof VIEWS)[number][0]
const RANGES = [["24", "近 24 小时"], ["168", "近 7 天"], ["720", "近 30 天"]] as const

const CELL: Record<Level, string> = { good: "bg-emerald-500/45", fair: "bg-amber-500/60", poor: "bg-rose-500/75", unknown: "bg-foreground/15" }

export default function LineQualityPage() {
  const [params, setParams] = useSearchParams()
  const view: View = VIEWS.find(([id]) => id === params.get("view"))?.[0] ?? "overview"
  const range = RANGES.find(([id]) => id === params.get("range"))?.[0] ?? "24"
  const set = (key: string, value: string, fallback: string) => {
    const next = new URLSearchParams(params)
    if (value === fallback) next.delete(key)
    else next.set(key, value)
    setParams(next, { replace: true })
  }
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <Tabs value={view} onValueChange={(v) => set("view", v, "overview")}>
          <TabsList>{VIEWS.map(([id, label]) => <TabsTrigger key={id} value={id}>{label}</TabsTrigger>)}</TabsList>
        </Tabs>
        {view === "overview" || view === "users" ? <Pick label="时间范围" className="ml-auto w-36" value={range} onChange={(v) => set("range", v, "24")} options={RANGES} /> : null}
      </div>
      {view === "overview" ? <OverviewTab hours={range} /> : view === "timeline" ? <TimelineTab /> : view === "users" ? <UsersTab hours={range} />
        : view === "probes" ? <ProbesTab /> : <EventsTab />}
    </div>
  )
}

function OverviewTab({ hours }: { hours: string }) {
  const { data, error, stale } = useNetq<Overview>(`overview?hours=${hours}`)
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />
  const problem = collectorProblem(data.collectors, data.to)
  const isps = Object.keys(data.hours).sort((a, b) => sum(data.hours[b]) - sum(data.hours[a]))
  return (
    <Fresh stale={stale} className="space-y-4">
      {error ? <Problem error={error} /> : null}
      <OpenIncidents />
      <Panel className="p-5">
        <div className="flex items-start gap-3">
          <LevelBadge level={data.level} />
          <p className="text-lg leading-snug font-semibold">{data.verdict}</p>
        </div>
        {[...(problem ? [problem] : []), ...data.notes].map((n) => <p key={n} className="mt-2 text-sm text-muted-foreground">{n}</p>)}
        <p className="mt-3 text-xs text-muted-foreground">
          只算大陆 IP 的请求，共 {data.all.requests} 次{problem || data.collectors.length === 0 ? "" : `，采集器 ${relativeTime(new Date(data.collectors[0].last_seen).toISOString())}上报`}
        </p>
      </Panel>

      <Panel title="一次请求的时间花在哪" hint="各段的中位数">
        <SegmentBar segments={data.segments} />
      </Panel>

      <Panel title="每家运营商走哪条路">
        {data.lines.length === 0 ? <EmptyState compact title="这段时间没有国内用户的请求">有人用过之后，这里会列出每家运营商走哪条路、有多快。</EmptyState> : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="pl-5">运营商</TableHead><TableHead>入口</TableHead><TableHead>评级</TableHead>
                  <TableHead className="text-right" title="用户到服务器整段往返，中位数">往返延迟</TableHead>
                  <TableHead className="text-right" title="最慢的 5% 有多慢">最慢 5%</TableHead>
                  <TableHead className="text-right">到入口</TableHead><TableHead className="text-right">入口到服务器</TableHead>
                  <TableHead className="text-right" title="服务器发给用户的包有多少要重发">重传</TableHead>
                  <TableHead className="text-right" title="没答完用户就断开的比例，包括用户自己取消的">中断</TableHead>
                  <TableHead className="text-right">用户</TableHead><TableHead className="pr-5 text-right">请求</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.lines.map((l) => {
                  const direct = l.route === "direct"
                  return (
                    <TableRow key={l.isp + l.route} data-line={`${l.isp}-${l.route}`}>
                      <TableCell className="pl-5 font-medium">{l.isp}</TableCell><TableCell>{l.route_name}</TableCell><TableCell><LevelBadge level={l.level} /></TableCell>
                      <Num>{ms(l.p50)}</Num><Num>{ms(l.p95)}</Num>
                      <Num>{ms(direct ? l.origin : l.edge)}</Num><Num>{direct ? "不经过" : ms(l.origin)}</Num>
                      <Num>{percent(l.loss_pct, l.origin > 0 ? l.requests : 0)}</Num><Num>{percent(l.abort_pct, l.requests)}</Num>
                      <Num>{l.users}</Num><Num className="pr-5">{l.requests}</Num>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </div>
        )}
      </Panel>

      <Panel title="最近 24 小时" hint="往返毫秒，每格一小时，北京时间">
        <div className="overflow-x-auto p-5">
          <Heat rows={isps.map((isp) => ({ name: isp, cells: lastDay(data.hours[isp], data.to) }))} />
        </div>
      </Panel>
    </Fresh>
  )
}

const sum = (list: { requests: number }[]) => list.reduce((n, x) => n + x.requests, 0)

function Num({ className, children }: { className?: string; children: ReactNode }) {
  return <TableCell className={cn("text-right tabular-nums", className)}>{children}</TableCell>
}

function SegmentBar({ segments: s }: { segments: Segments }) {
  const parts = [
    { name: "用户到入口", note: "Cloudflare 提供", value: s.edge, net: true },
    { name: "入口到服务器", note: "直连时是用户到服务器", value: s.origin, net: true },
    { name: "站内处理", note: "sub2api 和网关", value: s.site, net: false },
    { name: "等上游第一个字", note: "和网络无关", value: s.upstream, net: false },
  ]
  const most = Math.max(...parts.map((p) => p.value), 1)
  return (
    <ul className="space-y-3 p-5">
      {parts.map((p) => (
        <li key={p.name} className="grid grid-cols-[7.5rem_minmax(0,1fr)_5rem] items-center gap-3 text-sm sm:grid-cols-[11rem_minmax(0,1fr)_6rem]">
          <span><span className="block font-medium">{p.name}</span><span className="block text-xs text-muted-foreground">{p.note}</span></span>
          <span className="h-5 rounded bg-muted"><span className={cn("block h-5 rounded", p.net ? "bg-foreground" : "bg-foreground/35")} style={{ width: p.value > 0 ? `${Math.max(1, (p.value / most) * 100)}%` : 0 }} /></span>
          <span className="text-right tabular-nums">{p.value > 0 ? ms(p.value) : "没有数据"}</span>
        </li>
      ))}
    </ul>
  )
}

function Heat({ rows }: { rows: { name: string; cells: Cell[] }[] }) {
  if (rows.length === 0) return <p className="py-6 text-center text-sm text-muted-foreground">还没有数据</p>
  return (
    <div className="min-w-[34rem]">
      <div className="space-y-1">
        {rows.map((r) => (
          <div key={r.name} className="grid grid-cols-[3.5rem_repeat(24,minmax(0,1fr))] items-center gap-0.5">
            <span className="text-xs text-muted-foreground">{r.name}</span>
            {r.cells.map((c) => (
              <span key={c.at} title={cellTitle(c)} className={cn("flex h-6 items-center justify-center rounded-[3px] text-xs tabular-nums", c.stat ? CELL[c.stat.level] : "border border-dashed border-border")}>
                {c.stat && c.stat.p50 > 0 ? <span className="hidden xl:inline">{c.stat.p50}</span> : null}
              </span>
            ))}
          </div>
        ))}
        <div className="grid grid-cols-[3.5rem_repeat(24,minmax(0,1fr))] gap-0.5">
          <span />
          {rows[0].cells.map((c) => <span key={c.at} className="text-center text-xs text-muted-foreground tabular-nums">{hourOf(c.at) % 3 === 0 ? hourOf(c.at) : ""}</span>)}
        </div>
      </div>
      <p className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {(Object.keys(CELL) as Level[]).map((l) => <span key={l} className="flex items-center gap-1.5"><span className={cn("size-3 rounded-[3px]", CELL[l])} />{LEVEL_LABEL[l]}</span>)}
        <span className="flex items-center gap-1.5"><span className="size-3 rounded-[3px] border border-dashed border-border" />没有请求</span>
      </p>
    </div>
  )
}

function TimelineTab() {
  const [filter, setFilter] = useState({ isp: "", province: "", route: "", days: "7" })
  const query = new URLSearchParams(filter).toString()
  const { data, error, stale } = useNetq<Timeline>(`timeline?${query}`)
  const set = (key: keyof typeof filter) => (value: string) => setFilter((f) => ({ ...f, [key]: value }))
  // 服务器时间和浏览器差几秒不影响按天分行
  const [now] = useState(() => Date.now())
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />
  const plain = (list: string[]) => list.map((x) => [x, x] as const)
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <div className="grid grid-cols-2 gap-2 sm:flex">
        <Pick label="运营商" className="sm:w-36" value={filter.isp} onChange={set("isp")} empty="全部运营商" options={plain(data.options.isp)} />
        <Pick label="省份" className="sm:w-36" value={filter.province} onChange={set("province")} empty="全部省份" options={plain(data.options.province)} />
        <Pick label="入口" className="sm:w-36" value={filter.route} onChange={set("route")} empty="全部入口" options={data.options.route.map((r) => [r, data.route_names[r] ?? r] as const)} />
        <Pick label="天数" className="sm:w-36" value={filter.days} onChange={set("days")} options={[["7", "近 7 天"], ["30", "近 30 天"]]} />
      </div>
      <Fresh stale={stale} className="space-y-4">
      <Panel className="p-5">
        <p className="text-lg leading-snug font-semibold">
          {data.peak === 0 ? "样本还不够，看不出晚高峰有没有变慢。"
            : data.peak >= 1.2 ? `晚高峰明显变慢：20 到 24 点往返 ${ms(data.evening.p50)}，是清晨的 ${data.peak} 倍。`
              : `晚高峰没有明显变慢：20 到 24 点往返 ${ms(data.evening.p50)}，清晨 ${ms(data.dawn.p50)}。`}
        </p>
        <p className="mt-2 text-xs text-muted-foreground">清晨指 4 到 9 点。两个时段各要 20 次以上有延迟数据的请求才下结论，现在是 {data.evening.samples} 和 {data.dawn.samples} 次。</p>
      </Panel>
      <Panel title="每天每小时" hint="往返毫秒，北京时间">
        <div className="overflow-x-auto p-5"><Heat rows={byDay(data.hours, Number(filter.days), now).map((d) => ({ name: d.day, cells: d.cells }))} /></div>
      </Panel>
      </Fresh>
    </>
  )
}

function UsersTab({ hours }: { hours: string }) {
  const { data, error, stale } = useNetq<UserLine[]>(`users?hours=${hours}`)
  const [search, setSearch] = useState("")
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />
  const q = search.trim().toLowerCase()
  const list = data.filter((u) => !q || [u.email, u.ip, ...u.places, ...u.routes].some((x) => x.toLowerCase().includes(q)))
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <Input aria-label="搜索用户" placeholder="搜邮箱、IP、省份、运营商" className="max-w-sm" value={search} onChange={(e) => setSearch(e.target.value)} />
      <Fresh stale={stale}><Panel>
        {list.length === 0 ? (data.length === 0 ? <EmptyState title="这段时间没有国内用户的请求" /> : <NoMatches title="没有找到" onClear={() => setSearch("")} />) : (
          <ul className="divide-y">
            {list.map((u) => (
              <li key={`${u.user_id}-${u.ip}`} data-user={u.user_id} className="flex flex-wrap items-center gap-x-6 gap-y-2 px-5 py-3">
                <div className="min-w-0 flex-1 basis-64">
                  <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                    <LevelBadge level={u.level} />
                    {u.email ? <Link to={`/sub2api/users?q=${encodeURIComponent(u.email)}`} className="break-all hover:underline">{u.email}</Link> : <span>认不出是谁（{u.ip}）</span>}
                  </p>
                  <p className="mt-1 text-[13px] text-muted-foreground">{u.places.join("、")}，走{u.routes.join("、")}，{u.requests} 次请求，{relativeTime(new Date(u.last_at).toISOString())}用过</p>
                </div>
                <Figure label="往返延迟" value={ms(u.p50)} /><Figure label="重传" value={percent(u.loss_pct, u.origin > 0 ? u.requests : 0)} />
                <Figure label="等上游" value={ms(u.segments.upstream)} />
                <span className={cn("w-20 text-right text-sm font-medium", u.blame === "line" ? SOFT.rose.text : u.blame === "upstream" ? SOFT.amber.text : "text-muted-foreground")}>{BLAME_LABEL[u.blame]}</span>
              </li>
            ))}
          </ul>
        )}
      </Panel></Fresh>
    </>
  )
}

function Figure({ label, value }: { label: string; value: string }) {
  return <p className="w-20 text-xs text-muted-foreground sm:text-right">{label}<br /><span className="text-sm text-foreground tabular-nums">{value}</span></p>
}
