import { Activity } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { useState } from "react"
import { Link } from "react-router-dom"
import { LoadingPanel } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { useNetq, useOpenIncidents } from "@/lib/queries"
import { LevelBadge, Problem, RouteTable } from "./parts"
import { beijingTime, incidentFigures, lasted, type Incident, type RouteCompare } from "./utils"

/** 总览最上面：正在变差的线路。 */
export function OpenIncidents() {
  const { data } = useOpenIncidents()
  return (data ?? []).map((i) => (
    <Panel key={i.id} className="border-rose-300 p-5 dark:border-rose-900">
      <div className="flex flex-wrap items-start gap-3">
        <LevelBadge level={i.severity > 1 ? "poor" : "fair"}>{i.severity > 1 ? "很差" : "变差"}</LevelBadge>
        <div className="min-w-0 flex-1 basis-72">
          <p className="text-lg leading-snug font-semibold">{i.title}，已经 {lasted(i.started_at, Date.now())}</p>
          <p className="mt-1 text-sm text-muted-foreground">{i.cause}</p>
        </div>
        <Button asChild size="sm"><Link to="/line-quality?view=events">看详情</Link></Button>
      </div>
    </Panel>
  ))
}

export function EventsTab() {
  const { data, error } = useNetq<Incident[]>("incidents")
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <p className="text-sm text-muted-foreground">一条线路连续约 10 分钟明显比它平时差，才记一次并提醒。每晚都有的拥塞算平时，在「分时」里看。</p>
      <Panel>
        {data.length === 0 ? <EmptyState icon={Activity} title="还没有线路变差过" action={<Button asChild variant="outline" size="sm"><Link to="/settings?tab=notifications">设置提醒方式</Link></Button>}>有线路连续约 10 分钟明显变差，会记在这里，并在右下角提醒。</EmptyState>
          : <ul className="divide-y">{data.map((i) => <EventRow key={i.id} incident={i} />)}</ul>}
      </Panel>
    </>
  )
}

function EventRow({ incident: i }: { incident: Incident }) {
  const [open, setOpen] = useState(false)
  const figures = incidentFigures(i)
  return (
    <li data-incident={i.id} className="px-5 py-4">
      <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
        <div className="min-w-0 flex-1 basis-80">
          <p className="flex flex-wrap items-center gap-2 font-medium">
            {i.ended_at == null ? <LevelBadge level={i.severity > 1 ? "poor" : "fair"}>进行中</LevelBadge> : <LevelBadge level="unknown">已恢复</LevelBadge>}
            {i.title}
          </p>
          <p className="mt-1 text-[13px] text-muted-foreground">
            {beijingTime(i.started_at)} 开始，{i.ended_at == null ? `已经 ${lasted(i.started_at, Date.now())}` : `持续 ${lasted(i.started_at, i.ended_at)}`}
            {figures ? `；${figures}` : ""}{i.users > 0 ? `；${i.users} 个用户在用` : ""}
          </p>
          <p className="mt-2 text-sm">{i.cause}</p>
          <p className="mt-1 text-sm"><span className="text-muted-foreground">建议：</span>{i.advice}</p>
        </div>
        {i.kind === "probe" ? <Button variant="outline" size="sm" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "收起路由" : "看路由"}</Button> : null}
      </div>
      {open ? <div className="mt-4 border-t pt-4"><IncidentRoute id={i.id} /></div> : null}
    </li>
  )
}

function IncidentRoute({ id }: { id: number }) {
  const { data, error, loading } = useNetq<RouteCompare | null>(`incidents/${id}/route`)
  if (error) return <Problem error={error} />
  return loading ? <LoadingPanel shape="block" /> : <RouteTable route={data} />
}
