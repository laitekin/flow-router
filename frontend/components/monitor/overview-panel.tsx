"use client"

import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { EmptyState } from "@/components/empty-state"
import { lazy, Suspense, useMemo, type ReactNode } from "react"
import { Link } from "react-router-dom"
import { LineChart, type LucideIcon, Receipt, Server, Wallet, Zap } from "lucide-react"
import { LoadBoundary } from "@/components/load-boundary"
import { Amount } from "@/components/ui/amount"
import { Panel } from "@/components/ui/panel"
import { formatTokens, money } from "@/lib/format"
import { useBalanceTrend, useCostTrend, useDashboardSummary, useGatewayUsageStatsToday } from "@/lib/queries"
import type { TrendPoint } from "./balance-trend-chart"

const BalanceArea = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.BalanceArea })))
const CostBars = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.CostBars })))

function dayLabel(day: string) {
  const date = new Date(day)
  return Number.isNaN(date.getTime()) ? day : `${date.getMonth() + 1}/${date.getDate()}`
}

/** sub2api 式统计卡：左侧图标，右侧标签 / 数值 / 补充说明。 */
function StatCard({ icon: Icon, label, value, note, to, loading }: {
  icon: LucideIcon
  label: string
  value: ReactNode
  note: ReactNode
  to: string
  /** 还没读到的时候别显示 0，会当真 */
  loading: boolean
}) {
  return (
    <Link
      to={to}
      className="flex min-w-0 items-center gap-4 rounded-2xl border border-border bg-card p-4 shadow-card outline-none transition-[border-color,box-shadow,translate] duration-200 hover:-translate-y-0.5 hover:border-ring/60 hover:shadow-md focus-visible:ring-2 focus-visible:ring-ring max-sm:flex-col max-sm:items-start max-sm:gap-3 sm:p-5"
    >
      <span className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-muted text-foreground">
        <Icon className="size-5" strokeWidth={1.75} />
      </span>
      <span className="min-w-0 max-sm:w-full">
        <span className="block text-xs font-medium text-muted-foreground">{label}</span>
        {loading ? <><Skeleton className="wait-in mt-1.5 h-6 w-24" /><Skeleton className="wait-in mt-2 h-3.5 w-32 max-w-full" /></> : (
          <>
            <span className="mt-0.5 block truncate text-2xl leading-8 font-bold tracking-tight tabular-nums">{value}</span>
            <span className="block truncate text-xs text-muted-foreground tabular-nums">{note}</span>
          </>
        )}
      </span>
    </Link>
  )
}

/** 仪表盘首屏：四张统计卡 + 余额走势与每日消费。 */
export function OverviewPanel() {
  const summary = useDashboardSummary()
  const data = summary.data
  const usage = useGatewayUsageStatsToday()
  const today = usage.data
  const balanceTrend = useBalanceTrend(7)
  const costTrend = useCostTrend(7)

  const balance = useMemo<TrendPoint[]>(() => (balanceTrend.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.balance })), [balanceTrend.data])
  const cost = useMemo<TrendPoint[]>(() => (costTrend.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.cost })), [costTrend.data])

  const failed = data?.failed_channels ?? 0
  const lowest = data?.lowest_balance
  const tokens = today?.total_tokens ?? 0

  return (
    <>
      <div className="grid grid-cols-2 gap-4 xl:grid-cols-4">
        <StatCard
          icon={Wallet}
          label="总余额"
          value={<Amount value={data?.total_balance ?? (data ? 0 : null)} />}
          note={lowest ? `最低 ${money(lowest.balance)} · ${lowest.name}` : "等待首次采集"}
          to="/channels?sort=balance_asc"
          loading={summary.loading}
        />
        <StatCard icon={Receipt} label="今日消费" value={<Amount value={data?.today_total_cost ?? 0} />} note={`累计 ${money(data?.total_cost ?? 0)}`} to="/channels?sort=today_cost_desc" loading={summary.loading} />
        <StatCard
          icon={Zap}
          label="今日 Token"
          value={formatTokens(tokens)}
          note={tokens > 0 ? `入 ${formatTokens(today?.total_input_tokens)} · 出 ${formatTokens(today?.total_output_tokens)}` : "网关今日暂无调用"}
          to="/gateway/usage"
          loading={usage.loading}
        />
        <StatCard
          icon={Server}
          label="在线渠道"
          value={<>{data?.active_channels ?? 0}<span className="text-base font-medium text-muted-foreground"> / {data?.total_channels ?? 0}</span></>}
          note={failed > 0 ? <span className="text-danger">{failed} 个登录失败</span> : "全部登录正常"}
          to="/channels"
          loading={summary.loading}
        />
      </div>

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1.7fr)_minmax(0,1fr)]">
        <TrendPanel title="余额走势" empty={balance.length === 0} loading={balanceTrend.loading}><BalanceArea data={balance} gradientID="overview-balance" fromZero /></TrendPanel>
        <TrendPanel title="每日消费" empty={cost.length === 0} loading={costTrend.loading}><CostBars data={cost} /></TrendPanel>
      </div>
    </>
  )
}

function TrendPanel({ title, empty, loading, children }: { title: string; empty: boolean; loading: boolean; children: ReactNode }) {
  return (
    <Panel title={title} hint="近 7 天">
      <div className="h-72 px-5 py-4">
        {empty ? (loading ? <Skeleton className="wait-in size-full" /> : (
          <div className="flex h-full items-center justify-center">
            <EmptyState compact icon={LineChart} title="还没有走势" action={<Button asChild variant="outline" size="sm"><Link to="/channels">去渠道页同步</Link></Button>}>采集过余额后开始画，默认 15 分钟采一次。</EmptyState>
          </div>
        )) : (
          <LoadBoundary><Suspense fallback={null}>{children}</Suspense></LoadBoundary>
        )}
      </div>
    </Panel>
  )
}
