"use client"

import { lazy, Suspense, useMemo, type ReactNode } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { ChevronRight, CircleCheck, LineChart, RefreshCw, TriangleAlert } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { Fresh, LoadBoundary } from "@/components/load-boundary"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tween } from "@/components/ui/tween"
import { formatTokens, money, relativeTime } from "@/lib/format"
import {
  useBalanceAlerts, useBalanceTrend, useCacheWriteSummary, useChannels, useCostTrend, useDashboardSummary, useGatewayUsageStatsToday, useOpenIncidents,
} from "@/lib/queries"
import { cn } from "@/lib/utils"
import type { TrendPoint } from "./balance-trend-chart"
import { useChannelActions } from "./use-channel-actions"
import { collectWebAlerts, type WebAlert } from "./web-alerts"

const BalanceArea = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.BalanceArea })))
const CostBars = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.CostBars })))

const MORE = 3

function dayLabel(day: string) {
  const date = new Date(day)
  return Number.isNaN(date.getTime()) ? day : `${date.getMonth() + 1}/${date.getDate()}`
}

/** 仪表盘首屏：最要紧的一件事、余额和几个关键数、可切换的走势。 */
export function OverviewPanel() {
  return (
    <Panel className="shadow-md">
      <Lead />
      <div className="grid gap-x-8 gap-y-6 p-6 lg:grid-cols-[17rem_minmax(0,1fr)]">
        <Numbers />
        <Trend />
      </div>
    </Panel>
  )
}

/** 和右下角弹窗同一份提醒，最急的说清楚，其余的列个名字。 */
function Lead() {
  const channels = useChannels().data
  const statuses = useBalanceAlerts().data
  const cacheWrites = useCacheWriteSummary().data
  const lines = useOpenIncidents().data
  const alerts = useMemo(() => (channels && statuses ? collectWebAlerts(channels, statuses.items, Date.now(), cacheWrites, lines) : null), [channels, statuses, cacheWrites, lines])
  if (!alerts) return <div className="border-b border-border px-6 py-5"><Skeleton className="wait-in h-6 w-72 max-w-full" /></div>
  const [first, ...rest] = alerts
  if (!first) {
    return (
      <div className="flex items-center gap-3 border-b border-border px-6 py-4">
        <CircleCheck className="size-5 shrink-0 text-success" strokeWidth={1.75} />
        <p className="text-[17px] font-semibold">{channels?.length ? "没有要处理的" : "还没有渠道"}</p>
        <p className="text-sm text-muted-foreground max-sm:hidden">{channels?.length ? "余额、登录、线路和待补的钱都看过了" : "导入一个上游渠道后，这里会告诉你哪里要注意"}</p>
      </div>
    )
  }
  const urgent = first.rank > 1
  return (
    <div className={cn("flex flex-wrap items-center gap-x-4 gap-y-3 border-b border-border px-6 py-4", urgent ? "bg-danger/[0.05]" : "bg-warning/[0.06]")}>
      <TriangleAlert className={cn("size-5 shrink-0", urgent ? "text-danger" : "text-warning")} strokeWidth={1.75} />
      <div className="min-w-0 flex-1 basis-60">
        <p data-lead className="text-[17px] leading-snug font-semibold">{first.title}</p>
        <p className="text-sm break-words text-muted-foreground">{first.detail}</p>
      </div>
      <Button asChild size="sm"><AlertLink alert={first}>{first.action.label}</AlertLink></Button>
      {rest.length > 0 ? (
        <p className="flex w-full flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground sm:pl-9">
          还有 {rest.length} 件：
          {rest.slice(0, MORE).map((a) => <AlertLink key={a.id} alert={a} className="text-foreground underline-offset-4 hover:underline">{a.title}</AlertLink>)}
          {rest.length > MORE ? <span>…</span> : null}
        </p>
      ) : null}
    </div>
  )
}

function AlertLink({ alert, children, ...props }: { alert: WebAlert; className?: string; children: ReactNode }) {
  return alert.action.to.startsWith("/") ? <Link to={alert.action.to} {...props}>{children}</Link>
    : <a href={alert.action.to} target="_blank" rel="noopener noreferrer" {...props}>{children}</a>
}

function Numbers() {
  const summary = useDashboardSummary()
  const usage = useGatewayUsageStatsToday()
  const { data } = summary
  const today = usage.data
  const tokens = today?.total_tokens ?? 0
  const failed = data?.failed_channels ?? 0
  const lowest = data?.lowest_balance
  return (
    <div className="min-w-0">
      <Link to="/channels?sort=balance_asc" className="group block rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring">
        <p className="text-sm text-muted-foreground">总余额</p>
        {/* 还没读到的时候别显示 0，会当真 */}
        {summary.loading ? <Skeleton className="wait-in mt-2 h-10 w-40" /> : (
          <p className="mt-1 truncate text-[40px] leading-none font-semibold tracking-tight"><Amount value={data?.total_balance ?? null} /></p>
        )}
        <p className="mt-2 truncate text-sm text-muted-foreground group-hover:text-foreground">{summary.loading ? "\u00a0" : lowest ? `最低 ${money(lowest.balance)}，${lowest.name}` : "还没采集过余额"}</p>
      </Link>
      <div className="mt-4 divide-y divide-border border-y border-border">
        <Row to="/channels?sort=today_cost_desc" label="今日消费" loading={summary.loading} value={<Tween value={data?.today_total_cost ?? 0} format={money} />} note={`累计 ${money(data?.total_cost ?? 0)}`} />
        <Row to="/gateway/usage" label="今日 Token" loading={usage.loading} value={<Tween value={tokens} format={(n) => formatTokens(Math.round(n))} />} note={tokens > 0 ? `出 ${formatTokens(today?.total_output_tokens)}` : "还没有请求"} />
        <Row to="/channels" label="在线渠道" loading={summary.loading} value={`${data?.active_channels ?? 0} / ${data?.total_channels ?? 0}`} note={failed > 0 ? <span className="text-danger">{failed} 个登录失败</span> : "登录正常"} />
      </div>
    </div>
  )
}

function Row({ to, label, value, note, loading }: { to: string; label: string; value: ReactNode; note: ReactNode; loading: boolean }) {
  return (
    <Link to={to} className="group -mx-2 flex items-center gap-2 rounded-md px-2 py-2.5 text-sm outline-none transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring">
      <span className="w-20 shrink-0 text-muted-foreground">{label}</span>
      {loading ? <Skeleton className="wait-in h-4 flex-1" /> : <><span className="font-semibold tabular-nums">{value}</span><span className="ml-auto truncate text-muted-foreground tabular-nums">{note}</span></>}
      <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground opacity-40 transition-[opacity,translate] duration-150 group-hover:translate-x-0.5 group-hover:opacity-100" />
    </Link>
  )
}

/** 余额和消费量纲不同，不叠在一张图里，用标签切。 */
function Trend() {
  const [params, setParams] = useSearchParams()
  const kind = params.get("trend") === "cost" ? "cost" : "balance"
  const days = params.get("days") === "30" ? 30 : 7
  const set = (key: string, value: string) => setParams((old) => {
    const next = new URLSearchParams(old)
    if (value) next.set(key, value)
    else next.delete(key)
    return next
  }, { replace: true })
  const balance = useBalanceTrend(days)
  const cost = useCostTrend(days)
  const query = kind === "balance" ? balance : cost
  const points = useMemo<TrendPoint[]>(
    () => (kind === "balance" ? (balance.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.balance })) : (cost.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.cost }))),
    [kind, balance.data, cost.data],
  )
  return (
    <div className="flex min-w-0 flex-col">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Tabs value={kind} onValueChange={(v) => set("trend", v === "cost" ? v : "")}>
          <TabsList><TabsTrigger value="balance">余额走势</TabsTrigger><TabsTrigger value="cost">每日消费</TabsTrigger></TabsList>
        </Tabs>
        <Tabs value={String(days)} onValueChange={(v) => set("days", v === "30" ? v : "")}>
          <TabsList><TabsTrigger value="7">7 天</TabsTrigger><TabsTrigger value="30">30 天</TabsTrigger></TabsList>
        </Tabs>
      </div>
      <div className="mt-3 h-60">
        {query.loading ? <Skeleton className="wait-in size-full" /> : points.length === 0 ? <NoTrend error={query.error} /> : (
          <Fresh stale={query.stale} className="h-full">
            <LoadBoundary><Suspense fallback={null}>{kind === "balance" ? <BalanceArea data={points} gradientID="overview-balance" fromZero /> : <CostBars data={points} />}</Suspense></LoadBoundary>
          </Fresh>
        )}
      </div>
    </div>
  )
}

function NoTrend({ error }: { error: string | null }) {
  const channels = useChannels().data ?? []
  const actions = useChannelActions()
  const last = channels.map((c) => c.last_balance_at).filter((at) => at != null).sort().at(-1)
  return (
    <div className="flex h-full items-center justify-center">
      {actions.dialog}
      {error ? <EmptyState compact icon={TriangleAlert} title="走势没有读到">{error}</EmptyState> : channels.length === 0 ? (
        <EmptyState compact icon={LineChart} title="还没有走势" action={<Button asChild variant="outline" size="sm"><Link to="/channels">去导入渠道</Link></Button>}>导入渠道并采集到余额后开始画。</EmptyState>
      ) : (
        <EmptyState compact icon={LineChart} title="还没有走势" action={(
          <Button variant="outline" size="sm" disabled={actions.syncing} onClick={() => void actions.startBulkSync(channels)}>
            <RefreshCw className={cn("size-4", actions.syncing && "animate-spin")} />{actions.bulkSync.running ? `采集中 ${actions.bulkSync.completed}/${actions.bulkSync.total}` : "立即采集"}
          </Button>
        )}>{last ? `上次采集在${relativeTime(last)}，明天起就能看到变化。` : "采集到余额后开始画，默认 15 分钟自动采一次。"}</EmptyState>
      )}
    </div>
  )
}
