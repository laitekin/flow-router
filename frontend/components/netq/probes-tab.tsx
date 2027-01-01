import { useState } from "react"
import { Bar, BarChart, Line, LineChart, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"
import { Fresh, LoadingPanel } from "@/components/load-boundary"
import { Pick } from "@/components/site-users/parts"
import { DETAIL_TRIGGER, SplitDetail } from "@/components/split-detail"
import { Panel } from "@/components/ui/panel"
import { useNetq } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { LevelBadge, Problem, RouteTable } from "./parts"
import { beijingTime, chartPoints, ms, neighbour, PROBE_GROUPS, probeState, type ChartPoint, type ProbeLine, type Probes, type RouteCompare } from "./utils"

const RANGES = [["24", "近 24 小时"], ["168", "近 7 天"]] as const

export function ProbesTab({ target, onTarget }: { target: string; onTarget: (addr: string) => void }) {
  const [hours, setHours] = useState("24")
  const { data, error, stale } = useNetq<Probes>(`probes?hours=${hours}`)
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />
  const empty = data.lines.every((l) => l.points.length === 0)
  const open = data.lines.find((l) => l.addr === target)
  const move = (step: 1 | -1) => { const next = neighbour(data.lines.map((l) => l.addr), target, step); if (next) onTarget(next) }
  const learning = !empty && data.lines.every((l) => !l.base)
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Pick label="时间范围" className="w-36" value={hours} onChange={setHours} options={RANGES} />
        <p className="text-sm text-muted-foreground">服务器每 30 秒向各省的公共 DNS 发 5 个包，没有用户在线也一直在测。点开看路由。</p>
      </div>
      {empty ? <Panel className="p-5"><p className="text-sm">还没有拨测数据。服务器上的采集器更新后几分钟就会有。</p></Panel> : null}
      {learning ? <Panel className="p-5"><p className="text-sm">正在记录每条线路平时的样子，满一天后才开始判断好坏和提醒。</p></Panel> : null}
      <SplitDetail open={!!open && !empty} title={`${open?.name ?? ""}的路由`} onClose={() => onTarget("")} onMove={move} detail={open ? <div className="px-5 pb-5"><TargetRoute addr={open.addr} /></div> : null}>
      <Fresh stale={stale} className="space-y-4">{empty ? null : PROBE_GROUPS.map((group) => (
        <Panel key={group} title={group === "参照" ? "参照点" : group} hint={group === "参照" ? "离服务器很近。它们也变差，就是服务器自己的网络出了问题" : undefined}>
          <div className="grid gap-px overflow-hidden rounded-b-2xl grid-cols-[repeat(auto-fill,minmax(13.5rem,1fr))]">
            {data.lines.filter((l) => l.isp === group).map((l) => <TargetCard key={l.addr} line={l} probes={data} selected={l.addr === target} onOpen={() => onTarget(l.addr)} />)}
          </div>
        </Panel>
      ))}
      </Fresh>
      </SplitDetail>
    </>
  )
}

function TargetRoute({ addr }: { addr: string }) {
  const { data, error, loading } = useNetq<RouteCompare | null>(`route?target=${encodeURIComponent(addr)}`)
  if (error) return <Problem error={error} />
  return loading ? <LoadingPanel shape="block" /> : <RouteTable route={data} />
}

function TargetCard({ line, probes, selected, onOpen }: { line: ProbeLine; probes: Probes; selected: boolean; onOpen: () => void }) {
  const state = probeState(line, probes.to)
  const points = chartPoints(line.points, probes.from, probes.to, probes.step)
  const gone = line.points.length > 0 && line.rtt === 0
  return (
    <button type="button" {...DETAIL_TRIGGER} data-target={line.addr} aria-expanded={selected} onClick={onOpen} className={cn("min-w-0 cursor-pointer p-4 text-left shadow-[0_0_0_1px_var(--border)] transition-colors hover:bg-muted/40 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring", selected ? "bg-muted/60" : "bg-card")}>
      <span className="flex items-baseline justify-between gap-2">
        <span className="font-medium">{line.name}</span>
        <LevelBadge level={state.level}>{state.text}</LevelBadge>
      </span>
      <span className="mt-1 block text-[13px] text-muted-foreground tabular-nums">
        <span className="block text-base font-semibold text-foreground">{gone ? "不通" : ms(line.rtt)}</span>
        {line.base && line.base.rtt > 0 ? `平时 ${ms(line.base.rtt)}，` : ""}丢包 {Math.round(line.loss)}%
      </span>
      <ProbeChart points={points} base={line.base?.rtt} sync={line.addr} />
    </button>
  )
}

function ChartTip({ active, payload }: { active?: boolean; payload?: { payload: ChartPoint }[] }) {
  const p = payload?.[0]?.payload
  if (!active || !p) return null
  return (
    <div className="rounded-lg border border-border bg-popover px-3 py-2 text-sm whitespace-nowrap shadow-lg">
      <p className="font-medium tabular-nums">{p.loss == null ? "没有数据" : `${p.rtt == null ? "不通" : ms(p.rtt)}，丢包 ${p.loss}%`}</p>
      <p className="text-xs text-muted-foreground">{beijingTime(p.at)}</p>
    </div>
  )
}

/** 上面是往返延迟，虚线是平时；下面一排是丢包。两个量纲不同，分开画。 */
function ProbeChart({ points, base, sync }: { points: ChartPoint[]; base?: number; sync: string }) {
  const top = Math.max(base ?? 0, ...points.map((p) => p.rtt ?? 0))
  const ceiling = Math.ceil((top * 1.15) / 50) * 50 || 50
  const axis = { fill: "var(--muted-foreground)", fontSize: 11 }
  return (
    <span className="mt-2 block" aria-hidden>
      <span className="block h-24">
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={points} syncId={sync} margin={{ top: 6, right: 0, left: 6, bottom: 0 }}>
            <XAxis dataKey="at" hide />
            <YAxis orientation="right" width={34} tickLine={false} axisLine={false} tick={axis} domain={[0, ceiling]} ticks={[0, ceiling]} />
            {base ? <ReferenceLine y={base} stroke="var(--muted-foreground)" strokeDasharray="3 3" /> : null}
            <Tooltip content={<ChartTip />} cursor={{ stroke: "var(--input)" }} />
            <Line dataKey="rtt" stroke="var(--foreground)" strokeWidth={1.5} dot={false} activeDot={{ r: 3.5 }} isAnimationActive={false} />
            <Line dataKey="bad" stroke="none" dot={{ r: 2.5, fill: "var(--color-rose-500)", stroke: "var(--card)", strokeWidth: 1 }} activeDot={false} isAnimationActive={false} />
          </LineChart>
        </ResponsiveContainer>
      </span>
      <span className="block h-10">
        <ResponsiveContainer width="100%" height="100%">
          <BarChart data={points} syncId={sync} margin={{ top: 2, right: 0, left: 6, bottom: 0 }} barCategoryGap={1}>
            <XAxis dataKey="at" tickLine={false} axisLine={false} tick={axis} height={16} minTickGap={40} tickFormatter={beijingTime} />
            <YAxis orientation="right" width={34} hide={false} tick={false} axisLine={false} tickLine={false} domain={[0, 50]} allowDataOverflow />
            <Tooltip content={() => null} cursor={{ fill: "var(--muted)" }} />
            <Bar dataKey="loss" fill="var(--muted-foreground)" isAnimationActive={false} />
          </BarChart>
        </ResponsiveContainer>
      </span>
    </span>
  )
}
