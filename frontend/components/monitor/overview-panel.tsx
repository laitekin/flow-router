"use client"

import { lazy, Suspense, useMemo, type ReactNode } from "react"
import { Link } from "react-router-dom"
import { LoadBoundary } from "@/components/load-boundary"
import { Amount } from "@/components/ui/amount"
import { Panel } from "@/components/ui/panel"
import { formatTokens } from "@/lib/format"
import { useBalanceTrend, useCostTrend, useDashboardSummary, useGatewayUsageStatsToday, useRateChanges } from "@/lib/queries"
import type { TrendPoint } from "./balance-trend-chart"

const BalanceArea = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.BalanceArea })))
const CostBars = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.CostBars })))

function dayLabel(day: string) {
  const date = new Date(day)
  return Number.isNaN(date.getTime()) ? day : `${date.getMonth() + 1}/${date.getDate()}`
}

function countToday(changes: { changed_at: string }[]) {
  const start = new Date().setHours(0, 0, 0, 0)
  return changes.filter((change) => new Date(change.changed_at).getTime() >= start).length
}

function Metric({ label, value, note, to }: { label: string; value: ReactNode; note?: ReactNode; to?: string }) {
  const body = (
    <>
      <span className="text-sm text-muted-foreground">{label}</span>
      <span className="ml-auto text-right">
        <span className="block text-lg leading-6 font-medium tracking-tight tabular-nums">{value}</span>
        {note ? <span className="block text-xs text-muted-foreground tabular-nums">{note}</span> : null}
      </span>
    </>
  )
  const cls = "flex min-h-0 flex-1 items-center gap-4 px-5 py-3"
  return to ? <Link to={to} className={`${cls} outline-none transition-colors hover:bg-muted/50 focus-visible:bg-muted/50`}>{body}</Link> : <div className={cls}>{body}</div>
}

/** 仪表盘首屏：左侧总余额与 7 天走势，右侧关键指标。 */
export function OverviewPanel() {
  const { data } = useDashboardSummary()
  const changes = useRateChanges(1, 100)
  const today = useGatewayUsageStatsToday().data
  const balanceTrend = useBalanceTrend(7)
  const costTrend = useCostTrend(7)

  const balance = useMemo<TrendPoint[]>(() => (balanceTrend.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.balance })), [balanceTrend.data])
  const cost = useMemo<TrendPoint[]>(() => (costTrend.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.cost })), [costTrend.data])

  const total = data?.total_channels ?? 0
  const failed = data?.failed_channels ?? 0
  const lowest = data?.lowest_balance
  const tokens = today?.total_tokens ?? 0
  const changed = countToday(changes.data?.items ?? [])

  return (
    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
      <Panel>
        <div className="px-5 pt-5">
          <h2 className="text-sm text-muted-foreground">总余额</h2>
          <p className="mt-1 text-5xl font-medium tracking-tighter"><Amount value={data?.total_balance ?? (data ? 0 : null)} /></p>
          <p className="mt-2 text-sm text-muted-foreground">
            {lowest ? (
              <>
                最低是 {lowest.name}，剩 <span className="font-medium text-foreground tabular-nums"><Amount value={lowest.balance} /></span>
              </>
            ) : "等待首次采集"}
          </p>
        </div>
        <LoadBoundary>
          <Suspense fallback={<div className="h-81" />}>
            {balance.length > 0 ? (
              <>
                <div className="mt-4 h-52 px-5"><BalanceArea data={balance} gradientID="overview-balance" fromZero /></div>
                <div className="mt-4 border-t border-border px-5 pt-3 pb-4">
                  <h3 className="text-xs text-muted-foreground">每日消费</h3>
                  <div className="h-22"><CostBars data={cost} /></div>
                </div>
              </>
            ) : (
              <p className="flex h-64 items-center justify-center text-sm text-muted-foreground">
                {balanceTrend.loading ? "加载中…" : "暂无趋势数据，完成首次采集后显示"}
              </p>
            )}
          </Suspense>
        </LoadBoundary>
      </Panel>

      <Panel className="flex flex-col divide-y divide-border">
        <Metric label="今日消费" value={<Amount value={data?.today_total_cost ?? 0} />} />
        <Metric label="累计消费" value={<Amount value={data?.total_cost ?? 0} />} />
        <Metric
          label="今日 Token"
          value={formatTokens(tokens)}
          note={tokens > 0 ? `入 ${formatTokens(today?.total_input_tokens)} · 出 ${formatTokens(today?.total_output_tokens)}` : "网关今日暂无调用"}
          to="/gateway/usage"
        />
        <Metric
          label="在线渠道"
          value={<>{data?.active_channels ?? 0}<span className="text-muted-foreground"> / {total}</span></>}
          note={failed > 0 ? <span className="text-danger">{failed} 个登录失败</span> : "全部登录正常"}
          to="/channels"
        />
        <Metric label="今日倍率变动" value={changed} note={changed > 0 ? undefined : "今日无变动"} to="/channels/rates" />
      </Panel>
    </div>
  )
}
