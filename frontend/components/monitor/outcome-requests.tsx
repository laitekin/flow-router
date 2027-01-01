import { useState } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { Fresh, RowsSkeleton } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { dateTime, formatDurationMS } from "@/lib/format"
import { useUsagePreview } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { dispatchUsagePath } from "./dispatch-health-utils"

const SIZE = 30

/** 调度图上点一个结局，就地列出最近的这些请求；点一条展开原因。 */
export function OutcomeRequests({ result, group, from, to, groups }: {
  result: string
  group: number | null
  from: Date
  to: Date
  groups: { gateway_group_id: number; name: string }[]
}) {
  const [open, setOpen] = useState<number | null>(null)
  const { data, error, stale } = useUsagePreview({ result, group, from: from.toISOString(), to: to.toISOString(), size: SIZE })
  if (!data) return error ? <EmptyState compact title="请求没有读到">{error}</EmptyState> : <RowsSkeleton rows={6} />
  const items = data.items ?? []
  return (
    <Fresh stale={stale} className="pb-5">
      {items.length === 0 ? <EmptyState compact title="这段时间没有这样的请求" /> : (
        <ul className="divide-y divide-border">
          {items.map((u) => {
            const why = u.error_message || u.error_type || ""
            const shown = open === u.id
            return (
              <li key={u.id} data-request>
                <button type="button" aria-expanded={shown} onClick={() => setOpen(shown ? null : u.id)} className="block w-full cursor-pointer px-5 py-2.5 text-left text-sm outline-none transition-colors hover:bg-muted/60 focus-visible:bg-muted">
                  <span className="flex items-baseline gap-2">
                    <span className="min-w-0 truncate font-medium">{u.requested_model || "未知模型"}</span>
                    {u.success ? null : <span className="shrink-0 text-danger tabular-nums">{u.status_code || "没有回应"}</span>}
                    <span className="ml-auto shrink-0 text-muted-foreground tabular-nums">{dateTime(u.created_at)}</span>
                  </span>
                  <span className="mt-0.5 block truncate text-xs text-muted-foreground">
                    {[group ? "" : groups.find((g) => g.gateway_group_id === u.gateway_group_id)?.name, u.channel_name || u.provider_name, formatDurationMS(u.duration_ms), (u.attempt ?? 1) > 1 ? `第 ${u.attempt} 次尝试` : ""].filter(Boolean).join("，")}
                  </span>
                  {why ? <span className={cn("mt-1 block text-xs break-words", u.success ? "text-muted-foreground" : "text-danger", !shown && "line-clamp-2")}>{why}</span> : null}
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {items.length > 0 ? (
        <div className="px-5 pt-4">
          <Button asChild variant="outline" size="sm" className="w-full">
            <Link to={dispatchUsagePath({ group: group ?? undefined, result, from, to })}>{data.total > items.length ? `在使用记录里看全部 ${data.total} 条` : "去使用记录看完整字段"}<ArrowUpRight className="size-4" /></Link>
          </Button>
        </div>
      ) : null}
    </Fresh>
  )
}
