import { useState } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight, ChevronRight } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { Fresh, RowsSkeleton } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tween } from "@/components/ui/tween"
import { useNetq } from "@/lib/queries"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import { LevelBadge, Problem, SegmentBar } from "./parts"
import { beijingTime, BLAME_LABEL, ms, percent, personOf, pickQuery, seconds, type Detail, type NetRequest, type Pick, type UserLine } from "./utils"

const FEW = 5

/** 一条线路、一个用户或一个小时里：快慢、慢在哪段、哪些人、哪些请求。 */
export function DetailPanel({ pick, hours, now, named = true, onPick }: {
  pick: Pick
  hours: string
  now: number
  /** 标题里已经写了是谁 */
  named?: boolean
  onPick: (p: Pick) => void
}) {
  const [slowest, setSlowest] = useState(true)
  const { data, error, stale } = useNetq<Detail>(`detail?${pickQuery(pick, hours, slowest, now)}`)
  if (!data) return error ? <div className="px-5 pb-5"><Problem error={error} /></div> : <RowsSkeleton rows={6} />
  const user = pick.kind === "user" ? data.users[0] : undefined
  return (
    <Fresh stale={stale} className="pb-4">
      {error ? <div className="px-5 pb-3"><Problem error={error} /></div> : null}
      {user && !named ? <p className="px-5 pb-1 text-sm font-medium break-all">{user.email || user.ip}</p> : null}
      {user ? <p className="px-5 text-sm text-muted-foreground">{user.places.join("、")}，走{user.routes.join("、")}，<Blame user={user} /></p> : null}
      <dl className="grid grid-cols-3 gap-3 px-5 pt-3">
        <Figure label="往返" value={<Tween value={data.p50} format={ms} />} />
        <Figure label="重传" value={percent(data.loss_pct, data.origin > 0 ? data.requests : 0)} />
        <Figure label="中断" value={percent(data.abort_pct, data.requests)} />
      </dl>

      <h3 className="px-5 pt-5 text-sm font-semibold">时间花在哪</h3>
      <SegmentBar segments={data.segments} compact />

      {pick.kind !== "user" && data.users.length > 0 ? (
        <>
          <h3 className="px-5 pt-2 pb-1 text-sm font-semibold">用户 <span className="font-normal text-muted-foreground">{data.users.length}</span></h3>
          <ul>
            {data.users.slice(0, FEW).map((u) => (
              <li key={personOf(u)}>
                <button type="button" onClick={() => onPick({ kind: "user", person: personOf(u) })} className="group flex w-full items-center gap-2 px-5 py-2 text-left text-sm outline-none transition-colors hover:bg-muted/60 focus-visible:bg-muted">
                  <LevelBadge level={u.level} /><span className="min-w-0 flex-1 truncate">{u.email || u.ip}</span>
                  <span className="text-muted-foreground tabular-nums">{ms(u.p50)}</span>
                  <ChevronRight className="size-4 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                </button>
              </li>
            ))}
          </ul>
          {data.users.length > FEW ? <p className="px-5 pt-1 text-xs text-muted-foreground">还有 {data.users.length - FEW} 人，在「用户」里看</p> : null}
        </>
      ) : null}

      <div className="flex items-center justify-between gap-3 px-5 pt-4 pb-2">
        <h3 className="text-sm font-semibold">请求 <span className="font-normal text-muted-foreground tabular-nums">{data.requests}</span></h3>
        <Tabs value={slowest ? "slow" : "new"} onValueChange={(v) => setSlowest(v === "slow")}>
          <TabsList className="h-8"><TabsTrigger value="slow">最慢</TabsTrigger><TabsTrigger value="new">最新</TabsTrigger></TabsList>
        </Tabs>
      </div>
      {data.list.length === 0 ? <EmptyState compact title="这段时间没有请求" /> : (
        <ul className="divide-y divide-border">{data.list.map((r, i) => <RequestRow key={`${r.at}-${i}`} r={r} who={pick.kind !== "user"} route={pick.kind !== "line"} />)}</ul>
      )}
      {data.requests > data.list.length && data.list.length > 0 ? <p className="px-5 pt-2 text-xs text-muted-foreground">只列出{slowest ? "最慢" : "最新"}的 {data.list.length} 次</p> : null}
      {user?.email ? (
        <div className="px-5 pt-4"><Button asChild variant="outline" size="sm" className="w-full"><Link to={`/sub2api/users?q=${encodeURIComponent(user.email)}`}>去用户管理看这个人<ArrowUpRight className="size-4" /></Link></Button></div>
      ) : null}
    </Fresh>
  )
}

export function Blame({ user: u }: { user: UserLine }) {
  return <span className={cn("font-medium", u.blame === "line" ? SOFT.rose.text : u.blame === "upstream" ? SOFT.amber.text : undefined)}>{BLAME_LABEL[u.blame]}</span>
}

function Figure({ label, value }: { label: string; value: React.ReactNode }) {
  return <div><dt className="text-xs text-muted-foreground">{label}</dt><dd className="text-lg font-semibold tabular-nums">{value}</dd></div>
}

/** who、route：标题里已经说了的就不重复。 */
function RequestRow({ r, who, route }: { r: NetRequest; who: boolean; route: boolean }) {
  const failed = r.status >= 400
  return (
    <li data-request className="px-5 py-2.5 text-sm">
      <p className="flex items-baseline gap-2 tabular-nums">
        <span className="font-medium">{ms(r.rtt)}</span>
        {r.aborted ? <span className={SOFT.amber.text}>中断</span> : failed ? <span className={SOFT.rose.text}>{r.status}</span> : null}
        {r.loss_pct > 0 ? <span className="text-muted-foreground">重传 {r.loss_pct}%</span> : null}
        <span className="ml-auto text-muted-foreground">{beijingTime(r.at)}</span>
      </p>
      <p className="truncate text-xs text-muted-foreground tabular-nums">
        {[who ? r.email || r.ip : r.place, route ? `走${r.route_name}` : "", r.first_token != null ? `首字 ${seconds(r.first_token)}` : "", `共 ${seconds(r.duration)}`].filter(Boolean).join("，")}
      </p>
    </li>
  )
}
