import { lazy, Suspense, useMemo, type ReactNode } from "react"
import { Link } from "react-router-dom"
import { ArrowRight, CreditCard, LineChart, RefreshCw } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { LoadBoundary, RowsSkeleton } from "@/components/load-boundary"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { BalanceAlertStatus, Channel } from "@/lib/api-types"
import { channelTypeLabel, dateTime, formatCompactNumber, money, relativeTime } from "@/lib/format"
import { useChannelBalanceHistory, useRateChanges } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { RunwayMeter } from "./channel-bits"
import { channelHost, normalizeBalanceHistory, type ChannelRouteRef } from "./channel-list-utils"
import { MultiplierChangeRow } from "./multiplier-changes"
import { SyncProgressStrip, type ChannelActions } from "./use-channel-actions"

const BalanceArea = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.BalanceArea })))

/** 列表旁边的渠道详情：余额走势、最近错误、倍率变化、谁在用。要改设置再进详情页。 */
export function ChannelPeek({ channel, alert, refs, requests, actions }: {
  channel: Channel
  alert?: BalanceAlertStatus
  refs: ChannelRouteRef[] | null
  requests: number
  actions: ChannelActions
}) {
  const history = useChannelBalanceHistory(channel.id)
  const changes = useRateChanges(1, 5, channel.id)
  const points = useMemo(() => normalizeBalanceHistory(history.data ?? []).map((p) => ({ label: dateTime(new Date(p.time).toISOString()), value: p.balance })), [history.data])
  const sync = actions.syncState[channel.id]
  const items = changes.data?.items ?? []
  return (
    <div className="pb-5">
      <div className="px-5">
        <a href={channel.site_url} target="_blank" rel="noopener noreferrer" className="text-sm text-muted-foreground underline-offset-4 hover:text-foreground hover:underline">{channelTypeLabel(channel.type)}，{channelHost(channel.site_url)}</a>
        {channel.last_error ? <p className="mt-3 rounded-lg bg-danger/[0.06] px-3 py-2 text-sm break-words text-danger">{channel.last_error}</p> : null}
        <p className="mt-4 text-[32px] leading-none font-semibold tracking-tight"><Amount value={channel.last_balance} /></p>
        <RunwayMeter alert={alert} className="mt-2.5" />
        <dl className="mt-4 grid grid-cols-3 gap-3">
          <Fact label="今日消费" value={money(channel.today_cost ?? 0)} /><Fact label="累计" value={money(channel.total_cost ?? 0)} /><Fact label="7 天请求" value={formatCompactNumber(requests)} />
        </dl>
        <div className="mt-4 flex flex-wrap gap-2">
          <Button asChild size="sm"><Link to={`/channels/${channel.id}`}>打开详情页<ArrowRight className="size-4" /></Link></Button>
          <Button asChild size="sm" variant="outline"><Link to={`/recharge?channel=${channel.id}`}><CreditCard className="size-4" />充值</Link></Button>
          <Button size="sm" variant="outline" disabled={actions.syncing} onClick={() => void actions.startStream(channel, "sync")}><RefreshCw className={cn("size-4", sync?.running && "animate-spin")} />同步</Button>
        </div>
        {sync && (sync.running || sync.latest != null) ? <div className="mt-3"><SyncProgressStrip state={sync} /></div> : null}
      </div>

      <Section title="余额走势" note={channel.last_balance_at ? `${relativeTime(channel.last_balance_at)}采集` : undefined}>
        <div className="h-44 px-5">
          {history.loading ? <Skeleton className="wait-in size-full" /> : points.length > 1 ? (
            <LoadBoundary><Suspense fallback={null}><BalanceArea data={points} gradientID="peek-balance" /></Suspense></LoadBoundary>
          ) : <EmptyState compact icon={LineChart} title={history.error ? "走势没有读到" : "还画不出走势"} className="py-4">{history.error ?? "至少要采集到两次余额。"}</EmptyState>}
        </div>
      </Section>

      <Section title="倍率变化">
        {changes.loading ? <RowsSkeleton rows={2} /> : items.length === 0 ? <p className="px-5 text-sm text-muted-foreground">还没有变过</p> : <ul className="divide-y divide-border">{items.map((item) => <MultiplierChangeRow key={item.id} item={item} />)}</ul>}
      </Section>

      <Section title="谁在用">
        {!refs ? <p className="px-5 text-sm text-muted-foreground">正在读取…</p> : refs.length === 0 ? <p className="px-5 text-sm text-muted-foreground">还没有网关组使用它</p> : (
          <ul className="space-y-1.5 px-5 text-sm">{[...new Set(refs.map((r) => r.group.name))].map((name) => <li key={name}>{name}<span className="ml-2 text-muted-foreground">{refs.filter((r) => r.group.name === name).length} 条路由</span></li>)}</ul>
        )}
      </Section>
    </div>
  )
}

function Fact({ label, value }: { label: string; value: string }) {
  return <div className="min-w-0"><dt className="text-xs text-muted-foreground">{label}</dt><dd className="truncate text-sm font-semibold tabular-nums">{value}</dd></div>
}

function Section({ title, note, children }: { title: string; note?: string; children: ReactNode }) {
  return <section className="pt-6"><h3 className="flex items-baseline gap-2 px-5 pb-2 text-sm font-semibold">{title}{note ? <span className="font-normal text-muted-foreground">{note}</span> : null}</h3>{children}</section>
}
