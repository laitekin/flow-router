import { ChevronRight } from "lucide-react"
import { EmptyState, NoMatches } from "@/components/empty-state"
import { Fresh, LoadingPanel } from "@/components/load-boundary"
import { DETAIL_TRIGGER, SplitDetail } from "@/components/split-detail"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { relativeTime } from "@/lib/format"
import { useNetq } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { Blame, DetailPanel } from "./detail-panel"
import type { DetailState } from "./overview-tab"
import { LevelBadge, Problem } from "./parts"
import { ms, neighbour, parsePick, percent, personOf, pickKey, type UserLine } from "./utils"

const keyOf = (u: UserLine) => pickKey({ kind: "user", person: personOf(u) })
const nameOf = (u: UserLine) => u.email || `认不出是谁（${u.ip}）`

export function UsersTab({ hours, search, onSearch, detail, onDetail }: { hours: string; search: string; onSearch: (q: string) => void } & DetailState) {
  const { data, error, stale } = useNetq<UserLine[]>(`users?hours=${hours}`)
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel shape="table" />
  const q = search.trim().toLowerCase()
  const list = data.filter((u) => !q || [u.email, u.ip, ...u.places, ...u.routes].some((x) => x.toLowerCase().includes(q)))
  const pick = parsePick(detail)
  const current = data.find((u) => keyOf(u) === detail)
  const move = (step: 1 | -1) => { const next = neighbour(list.map(keyOf), detail ?? "", step); if (next) onDetail(next) }
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <Input aria-label="搜索用户" placeholder="搜邮箱、IP、省份、运营商" className="max-w-sm bg-card" value={search} onChange={(e) => onSearch(e.target.value)} />
      <SplitDetail open={pick !== null} title={current ? nameOf(current) : "这个用户"} badge={current ? <LevelBadge level={current.level} /> : null} onClose={() => onDetail(null)} onMove={list.length > 1 ? move : undefined}
        detail={pick ? <DetailPanel pick={pick} hours={hours} now={Date.now()} onPick={(p) => onDetail(pickKey(p))} /> : null}>
        <Fresh stale={stale}>
          <Panel>
            {list.length === 0 ? (data.length === 0 ? <EmptyState title="这段时间没有国内用户的请求" /> : <NoMatches title="没有找到" onClear={() => onSearch("")} />) : (
              <ul className="divide-y">
                {list.map((u) => (
                  <li key={`${u.user_id}-${u.ip}`}>
                    <button type="button" {...DETAIL_TRIGGER} data-user={u.user_id} aria-expanded={keyOf(u) === detail} onClick={() => onDetail(keyOf(u))}
                      className={cn("group flex w-full cursor-pointer flex-wrap items-center gap-x-6 gap-y-2 px-5 py-3 text-left outline-none transition-colors hover:bg-muted/40 focus-visible:bg-muted/60", keyOf(u) === detail && "bg-muted")}>
                      <span className="min-w-0 flex-1 basis-56">
                        <span className="flex flex-wrap items-center gap-2 text-sm font-medium"><LevelBadge level={u.level} /><span className="break-all">{nameOf(u)}</span></span>
                        <span className="mt-1 block text-[13px] text-muted-foreground">{u.places.join("、")}，走{u.routes.join("、")}，{u.requests} 次请求，{relativeTime(new Date(u.last_at).toISOString())}用过</span>
                      </span>
                      <Figure label="往返延迟" value={ms(u.p50)} /><Figure label="重传" value={percent(u.loss_pct, u.origin > 0 ? u.requests : 0)} />
                      {detail ? null : <Figure label="等上游" value={ms(u.segments.upstream)} />}
                      <span className="w-20 text-right text-sm text-muted-foreground"><Blame user={u} /></span>
                      <ChevronRight aria-hidden className="size-4 text-muted-foreground opacity-40 transition-[opacity,translate] duration-150 group-hover:translate-x-0.5 group-hover:opacity-100 max-sm:hidden" />
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </Panel>
        </Fresh>
      </SplitDetail>
    </>
  )
}

function Figure({ label, value }: { label: string; value: string }) {
  return <span className="w-20 text-xs text-muted-foreground sm:text-right">{label}<br /><span className="text-sm text-foreground tabular-nums">{value}</span></span>
}
