"use client"

import { lazy, Suspense, useMemo, type ReactNode } from "react"
import { Link } from "react-router-dom"
import { Receipt, Server, Wallet, Zap, type LucideIcon } from "lucide-react"
import { LoadBoundary } from "@/components/load-boundary"
import { Amount } from "@/components/ui/amount"
import { Panel } from "@/components/ui/panel"
import { formatTokens, money } from "@/lib/format"
import { useBalanceTrend, useCostTrend, useDashboardSummary, useGatewayUsageStatsToday } from "@/lib/queries"
import { cn } from "@/lib/utils"
import type { TrendPoint } from "./balance-trend-chart"

const BalanceArea = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.BalanceArea })))
const CostBars = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.CostBars })))

function dayLabel(day: string) {
  const date = new Date(day)
  return Number.isNaN(date.getTime()) ? day : `${date.getMonth() + 1}/${date.getDate()}`
}

const TONES = {
  blue: "bg-blue-100 text-blue-600 dark:bg-blue-400/15 dark:text-blue-300",
  emerald: "bg-emerald-100 text-emerald-600 dark:bg-emerald-400/15 dark:text-emerald-300",
  violet: "bg-violet-100 text-violet-600 dark:bg-violet-400/15 dark:text-violet-300",
  amber: "bg-amber-100 text-amber-600 dark:bg-amber-400/15 dark:text-amber-300",
}

/** sub2api 式统计卡：左侧彩底图标，右侧标签 / 数值 / 补充说明。 */
function StatCard({ icon: Icon, tone, label, value, note, to }: {
  icon: LucideIcon
  tone: keyof typeof TONES
  label: string
  value: ReactNode
  note: ReactNode
  to: string
}) {
  return (
    <Link
      to={to}
      className="flex min-w-0 items-center gap-4 rounded-2xl border border-border bg-card p-4 shadow-card outline-none transition-colors hover:border-ring/60 focus-visible:ring-2 focus-visible:ring-ring max-sm:flex-col max-sm:items-start max-sm:gap-3 sm:p-5"
    >
      <span className={cn("flex size-11 shrink-0 items-center justify-center rounded-xl", TONES[tone])}>
        <Icon className="size-5" strokeWidth={2} />
      </span>
      <span className="min-w-0 max-sm:w-full">
        <span className="block text-xs font-medium text-muted-foreground">{label}</span>
        <span className="mt-0.5 block truncate text-2xl leading-8 font-bold tracking-tight tabular-nums">{value}</span>
        <span className="block truncate text-xs text-muted-foreground tabular-nums">{note}</span>
      </span>
    </Link>
  )
}

/** 仪表盘首屏：四张统计卡 + 余额走势与每日消费。 */
export function OverviewPanel() {
  const { data } = useDashboardSummary()
  const today = useGatewayUsageStatsToday().data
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
          tone="blue"
          label="总余额"
          value={<Amount value={data?.total_balance ?? (data ? 0 : null)} />}
          note={lowest ? `最低 ${money(lowest.balance)} · ${lowest.name}` : "等待首次采集"}
          to="/channels?sort=balance_asc"
        />
        <StatCard icon={Receipt} tone="emerald" label="今日消费" value={<Amount value={data?.today_total_cost ?? 0} />} note={`累计 ${money(data?.total_cost ?? 0)}`} to="/channels?sort=today_cost_desc" />
        <StatCard
          icon={Zap}
          tone="violet"
          label="今日 Token"
          value={formatTokens(tokens)}
          note={tokens > 0 ? `入 ${formatTokens(today?.total_input_tokens)} · 出 ${formatTokens(today?.total_output_tokens)}` : "网关今日暂无调用"}
          to="/gateway/usage"
        />
        <StatCard
          icon={Server}
          tone="amber"
          label="在线渠道"
          value={<>{data?.active_channels ?? 0}<span className="text-base font-medium text-muted-foreground"> / {data?.total_channels ?? 0}</span></>}
          note={failed > 0 ? <span className="text-danger">{failed} 个登录失败</span> : "全部登录正常"}
          to="/channels"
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
        {empty ? (
          <p className="flex h-full items-center justify-center text-sm text-muted-foreground">{loading ? "加载中…" : "完成首次采集后显示"}</p>
        ) : (
          <LoadBoundary><Suspense fallback={null}>{children}</Suspense></LoadBoundary>
        )}
      </div>
    </Panel>
  )
}
