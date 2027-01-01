import { useMemo, useState, type MouseEvent, type ReactNode } from "react"
import { ChevronRight } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { Fresh, LoadingPanel } from "@/components/load-boundary"
import { DETAIL_TRIGGER, SplitDetail } from "@/components/split-detail"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tween } from "@/components/ui/tween"
import { useNetq } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { DetailPanel } from "./detail-panel"
import { OpenIncidents } from "./events-tab"
import { Heat } from "./heat"
import { LatencyChart, LineKey } from "./latency-chart"
import { LevelBadge, Problem, SegmentBar } from "./parts"
import {
  beijingTime, carrierSentence, collectorProblem, hourRows, lastDay, ms, neighbour, parsePick, percent, pickKey,
  type Line, type Overview, type Pick,
} from "./utils"

export interface DetailState {
  /** 网址里的 detail，见 pickKey */
  detail: string | null
  /** 打开是新的一步，可以后退；换一条和关闭不算 */
  onDetail: (key: string | null) => void
}

export function OverviewTab({ hours, isp, onIsp, detail, onDetail }: { hours: string; isp: string; onIsp: (isp: string) => void } & DetailState) {
  const { data, error, stale, updatedAt } = useNetq<Overview>(`overview?hours=${hours}`)
  const rows = useMemo(() => (data ? hourRows(data.hours, data.from, data.to) : []), [data])
  const [from, setFrom] = useState<string | null>(null)
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />

  const problem = collectorProblem(data.collectors, data.to)
  const isps = data.carriers.map((c) => c.isp)
  const carrier = data.carriers.find((c) => c.isp === isp)
  const selected = carrier?.isp
  const stat = carrier ?? data.all
  const lines = selected ? data.lines.filter((l) => l.isp === selected) : data.lines
  const pick = parsePick(detail)
  const open = (p: Pick) => { setFrom(null); onDetail(pickKey(p)) }
  const drill = (p: Pick) => { setFrom(detail); onDetail(pickKey(p)) }

  // ↑ ↓ 在同一组里走：线路之间，或同一家运营商有请求的小时之间
  const siblings = pick?.kind === "line" ? lines.map((l) => pickKey({ kind: "line", isp: l.isp, route: l.route }))
    : pick?.kind === "hour" ? (data.hours[pick.isp] ?? []).map((h) => pickKey({ ...pick, at: h.at })) : []
  const move = (step: 1 | -1) => { const next = neighbour(siblings, detail ?? "", step); if (next) onDetail(next) }

  return (
    <SplitDetail open={pick !== null} title={pick ? titleOf(pick, data.lines) : ""} onClose={() => onDetail(null)} onMove={siblings.length > 1 ? move : undefined}
      onBack={pick?.kind === "user" && from ? () => open(parsePick(from)!) : undefined}
      detail={pick ? <DetailPanel pick={pick} hours={hours} now={data.to} onPick={drill} named={false} /> : null}>
      <Fresh stale={stale} className="space-y-4">
        {error ? <Problem error={error} /> : null}
        <OpenIncidents />
        {isps.length > 1 ? (
          <div role="group" aria-label="只看一家运营商" className="flex flex-wrap gap-2">
            {isps.map((x) => (
              <button key={x} type="button" aria-pressed={selected === x} onClick={() => onIsp(selected === x ? "" : x)}
                className={cn("flex h-9 items-center gap-2 rounded-full border px-3.5 text-sm font-medium outline-none transition-[background-color,border-color,color,scale] duration-150 focus-visible:ring-2 focus-visible:ring-ring active:scale-[0.97]",
                  selected === x ? "border-foreground bg-accent" : "border-border bg-card hover:border-ring")}>
                <LineKey isp={x} />{x}
              </button>
            ))}
          </div>
        ) : null}

        <Panel className="shadow-md">
          <div className="grid gap-x-8 gap-y-5 p-6 lg:grid-cols-[17rem_minmax(0,1fr)]">
            <div className="flex flex-col">
              <p data-verdict className="text-[17px] leading-snug font-semibold text-pretty">{carrier ? carrierSentence(carrier, data.lines) : data.verdict}</p>
              <p className="mt-4 flex flex-wrap items-center gap-x-3 gap-y-2">
                {stat.p50 > 0 ? <><span className="text-[44px] leading-none font-semibold tracking-tight"><Tween value={stat.p50} format={(n) => String(Math.round(n))} /></span><span className="text-sm text-muted-foreground">毫秒往返</span></> : <span className="text-2xl font-semibold text-muted-foreground">没有延迟数据</span>}
                <LevelBadge level={stat.level} />
              </p>
              <dl className="mt-5 flex gap-6">
                <Small label="重传" value={percent(stat.loss_pct, stat.origin > 0 ? stat.requests : 0)} />
                <Small label="中断" value={percent(stat.abort_pct, stat.requests)} />
                <Small label="请求" value={<Tween value={stat.requests} format={(n) => Math.round(n).toLocaleString()} />} />
              </dl>
              <p className="mt-auto pt-5 text-xs text-muted-foreground">只算大陆 IP{updatedAt ? `，${beijingTime(updatedAt).split(" ")[1]} 更新` : ""}</p>
            </div>
            <div className="h-60">{isps.length > 0 ? <LatencyChart rows={rows} isps={isps} selected={selected} /> : null}</div>
          </div>
          {problem || data.notes.length > 0 ? (
            <div className="space-y-1 border-t border-border bg-muted/40 px-6 py-3 text-sm text-muted-foreground">{[...(problem ? [problem] : []), ...data.notes].map((n) => <p key={n}>{n}</p>)}</div>
          ) : null}
        </Panel>

        <Panel title="每家运营商走哪条路" hint={lines.length > 0 ? "点一行看是哪些人、哪些请求" : undefined}>
          {lines.length === 0 ? <EmptyState compact title="这段时间没有国内用户的请求">有人用过之后，这里会列出每家运营商走哪条路、有多快。</EmptyState>
            : <Lines lines={lines} current={detail} onOpen={open} />}
        </Panel>

        <div className={cn("grid gap-4", !pick && "xl:grid-cols-2")}>
          <Panel title="时间花在哪" hint="各段的中位数"><SegmentBar segments={(carrier ?? data).segments} /></Panel>
          <Panel title="最近 24 小时" hint="往返，北京时间">
            {isps.length === 0 ? <EmptyState compact title="还没有数据" /> : (
              <div className="overflow-x-auto px-5 pt-1 pb-5">
                <Heat rows={isps.map((x) => ({ name: x, cells: lastDay(data.hours[x] ?? [], data.to) }))} dim={selected} onOpen={(x, at) => open({ kind: "hour", isp: x, at, route: "" })} />
              </div>
            )}
          </Panel>
        </div>
      </Fresh>
    </SplitDetail>
  )
}

function titleOf(p: Pick, lines: Line[]): string {
  if (p.kind === "user") return "这个用户"
  const route = p.route ? `走${lines.find((l) => l.route === p.route)?.route_name ?? p.route}` : ""
  if (p.kind === "line") return `${p.isp}，${route}`
  return [p.isp || "全部运营商", route, `${beijingTime(p.at).split(":")[0]} 点`].filter(Boolean).join("，")
}

function Small({ label, value }: { label: string; value: ReactNode }) {
  return <div><dt className="text-xs text-muted-foreground">{label}</dt><dd className="text-base font-semibold tabular-nums">{value}</dd></div>
}

function Num({ className, children }: { className?: string; children: ReactNode }) {
  return <TableCell className={cn("text-right tabular-nums", className)}>{children}</TableCell>
}

function Lines({ lines, current, onOpen }: { lines: Line[]; current: string | null; onOpen: (p: Pick) => void }) {
  return (
    <div className="overflow-x-auto">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="pl-5">运营商</TableHead><TableHead>入口</TableHead><TableHead>评级</TableHead>
            <TableHead className="text-right" title="用户到服务器整段往返，中位数">往返延迟</TableHead>
            <TableHead className="text-right" title="最慢的 5% 有多慢">最慢 5%</TableHead>
            <TableHead className="text-right" title="服务器发给用户的包有多少要重发">重传</TableHead>
            <TableHead className="text-right" title="没答完用户就断开的比例，包括用户自己取消的">中断</TableHead>
            <TableHead className="text-right">用户</TableHead><TableHead className="text-right">请求</TableHead><TableHead className="w-9 pr-4"><span className="sr-only">打开</span></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {lines.map((l) => {
            const p: Pick = { kind: "line", isp: l.isp, route: l.route }
            const on = current === pickKey(p)
            return (
              <TableRow key={l.isp + l.route} data-line={`${l.isp}-${l.route}`} data-state={on ? "selected" : undefined} className="group cursor-pointer" onClick={(e: MouseEvent) => { if (!(e.target as HTMLElement).closest("button")) onOpen(p) }}>
                <TableCell className="pl-5 font-medium"><button type="button" {...DETAIL_TRIGGER} aria-expanded={on} onClick={() => onOpen(p)} className="cursor-pointer rounded outline-none focus-visible:ring-2 focus-visible:ring-ring">{l.isp}</button></TableCell>
                <TableCell>{l.route_name}</TableCell><TableCell><LevelBadge level={l.level} /></TableCell>
                <Num>{ms(l.p50)}</Num><Num>{ms(l.p95)}</Num>
                <Num>{percent(l.loss_pct, l.origin > 0 ? l.requests : 0)}</Num><Num>{percent(l.abort_pct, l.requests)}</Num>
                <Num>{l.users}</Num><Num>{l.requests.toLocaleString()}</Num>
                <TableCell className="pr-4"><ChevronRight aria-hidden className="size-4 text-muted-foreground opacity-40 transition-[opacity,translate] duration-150 group-hover:translate-x-0.5 group-hover:opacity-100" /></TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
