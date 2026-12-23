"use client"

import { lazy, Suspense, useMemo, type ReactNode } from "react"
import { Link } from "react-router-dom"
import { Activity, ArrowUpRight, DollarSign, Scale, Zap } from "lucide-react"
import { LoadBoundary } from "@/components/load-boundary"
import { Amount } from "@/components/ui/amount"
import { Panel } from "@/components/ui/panel"
import { formatTokens, money } from "@/lib/format"
import { useBalanceTrend, useCostTrend, useDashboardSummary, useGatewayUsageStatsToday, useRateChanges } from "@/lib/queries"
import { cn } from "@/lib/utils"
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

function BentoCard({
  label,
  icon,
  iconTone,
  value,
  valueClassName,
  footer,
  to,
}: {
  label: string
  icon: ReactNode
  iconTone: string
  value: ReactNode
  valueClassName?: string
  footer?: ReactNode
  to?: string
}) {
  const inner = (
    <div className="flex h-full flex-col justify-between p-5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-muted-foreground">{label}</span>
        <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-xl", iconTone)}>{icon}</span>
      </div>
      <div className="mt-4">
        <div className={cn("font-mono text-[26px] leading-tight font-semibold tracking-tight tabular-nums", valueClassName)}>
          {value}
        </div>
        {footer ? <div className="mt-1.5 text-xs text-muted-foreground">{footer}</div> : null}
      </div>
    </div>
  )
  const cls =
    "block h-full min-w-0 overflow-hidden rounded-2xl border border-border bg-card shadow-card transition-[border-color,box-shadow,transform] duration-200"
  return to ? (
    <Link to={to} className={cn(cls, "outline-none hover:-translate-y-0.5 hover:border-brand/35 hover:shadow-card-hover focus-visible:ring-2 focus-visible:ring-ring")}>
      {inner}
    </Link>
  ) : (
    <div className={cls}>{inner}</div>
  )
}

/** 仪表盘首屏：左侧 Hero 总余额与 7 天趋势，右侧 Bento 2×2 语义指标网格。 */
export function OverviewPanel() {
  const { data } = useDashboardSummary()
  const changes = useRateChanges(1, 100)
  const today = useGatewayUsageStatsToday().data
  const balanceTrend = useBalanceTrend(7)
  const costTrend = useCostTrend(7)

  const balance = useMemo<TrendPoint[]>(
    () => (balanceTrend.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.balance })),
    [balanceTrend.data],
  )
  const cost = useMemo<TrendPoint[]>(
    () => (costTrend.data ?? []).map((p) => ({ label: dayLabel(p.day), value: p.cost })),
    [costTrend.data],
  )
  const sevenDaySpend = useMemo(
    () => (costTrend.data ?? []).reduce((sum, p) => sum + (Number.isFinite(p.cost) ? p.cost : 0), 0),
    [costTrend.data],
  )

  const total = data?.total_channels ?? 0
  const active = data?.active_channels ?? 0
  const failed = data?.failed_channels ?? 0
  const inactive = Math.max(0, total - active - failed)
  const lowest = data?.lowest_balance
  const tokens = today?.total_tokens ?? 0
  const changed = countToday(changes.data?.items ?? [])

  const activePct = total > 0 ? Math.round((active / total) * 100) : 0
  const failedPct = total > 0 ? Math.round((failed / total) * 100) : 0
  const inactivePct = Math.max(0, 100 - activePct - failedPct)

  return (
    <div className="grid gap-5 xl:grid-cols-12">
      {/* Hero Portfolio Balance Card */}
      <Panel className="relative flex flex-col justify-between xl:col-span-7">
        <div
          aria-hidden
          className="pointer-events-none absolute -top-24 -right-24 size-64 rounded-full opacity-25 blur-3xl dark:opacity-30"
          style={{ background: "radial-gradient(circle, var(--brand) 0%, transparent 70%)" }}
        />
        <div className="relative px-6 pt-5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-xs font-medium tracking-wider uppercase text-muted-foreground">全站上游总余额</h2>
            {sevenDaySpend > 0 ? (
              <span className="rounded-full bg-money/10 px-2 py-0.5 font-mono text-[11px] font-medium tabular-nums text-money">
                7 日消耗 {money(sevenDaySpend)}
              </span>
            ) : null}
          </div>
          <div className="mt-2 flex flex-wrap items-baseline gap-3">
            <p className="font-mono text-[42px] leading-none font-semibold tracking-tight">
              <Amount value={data?.total_balance ?? (data ? 0 : null)} />
            </p>
            {total > 0 ? <span className="text-xs text-muted-foreground">跨 {total} 个上游渠道</span> : null}
          </div>
          <div className="mt-3">
            {lowest ? (
              <Link
                to={`/channels/${lowest.channel_id}`}
                className="inline-flex items-center gap-1.5 rounded-full border border-warning/25 bg-warning/10 px-2.5 py-1 text-xs text-warning transition-colors hover:bg-warning/15"
              >
                <span className="size-1.5 rounded-full bg-warning" />
                <span>
                  最低 <strong className="font-semibold">{lowest.name}</strong> · 剩{" "}
                  <span className="font-mono font-semibold tabular-nums">
                    <Amount value={lowest.balance} />
                  </span>
                </span>
                <ArrowUpRight className="size-3.5 opacity-80" />
              </Link>
            ) : (
              <p className="text-xs text-muted-foreground">等待首次采集</p>
            )}
          </div>
        </div>

        <LoadBoundary>
          <Suspense fallback={<div className="h-76" />}>
            {balance.length > 0 ? (
              <>
                <div className="mt-4 h-48 px-5">
                  <BalanceArea data={balance} gradientID="overview-balance" fromZero />
                </div>
                <div className="mt-3 border-t border-border/70 px-5 pt-3 pb-4">
                  <div className="mb-1 flex items-center justify-between text-xs text-muted-foreground">
                    <span>近 7 天每日消费</span>
                    <span className="font-mono tabular-nums">今日 {money(data?.today_total_cost ?? 0)}</span>
                  </div>
                  <div className="h-20">
                    <CostBars data={cost} />
                  </div>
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

      {/* Right Bento 2x2 KPI Grid */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:col-span-5">
        <BentoCard
          label="今日上游实耗"
          icon={<DollarSign className="size-4" strokeWidth={2} />}
          iconTone="bg-money/12 text-money"
          value={<Amount value={data?.today_total_cost ?? 0} />}
          valueClassName="text-money"
          footer={
            <span className="flex items-center gap-1.5">
              <span>累计消耗</span>
              <span className="font-mono font-medium text-foreground/85">
                <Amount value={data?.total_cost ?? 0} />
              </span>
            </span>
          }
          to="/channels?sort=today_cost_desc"
        />

        <BentoCard
          label="今日网关 Tokens"
          icon={<Zap className="size-4" strokeWidth={2} />}
          iconTone="bg-token-cache/12 text-token-cache"
          value={formatTokens(tokens)}
          footer={
            tokens > 0 ? (
              <span className="flex flex-wrap items-center gap-2 font-mono tabular-nums">
                <span className="text-token-in">↓ {formatTokens(today?.total_input_tokens)}</span>
                <span className="text-token-out">↑ {formatTokens(today?.total_output_tokens)}</span>
              </span>
            ) : (
              "网关今日暂无调用"
            )
          }
          to="/gateway/usage"
        />

        <BentoCard
          label="上游渠道在线"
          icon={<Activity className="size-4" strokeWidth={2} />}
          iconTone="bg-brand/12 text-brand"
          value={
            <span className="flex items-baseline gap-1.5">
              <span>{active}</span>
              <span className="text-sm font-normal text-muted-foreground">/ {total}</span>
            </span>
          }
          footer={
            <div className="space-y-2">
              <div className="flex items-center justify-between gap-2">
                {failed > 0 ? (
                  <span className="font-medium text-danger">{failed} 个登录失败</span>
                ) : (
                  <span className="text-success">全部登录正常</span>
                )}
                {inactive > 0 ? <span>{inactive} 已暂停</span> : null}
              </div>
              {total > 0 ? (
                <div className="flex h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
                  {activePct > 0 ? <span className="h-full bg-brand" style={{ width: `${activePct}%` }} /> : null}
                  {failedPct > 0 ? <span className="h-full bg-danger" style={{ width: `${failedPct}%` }} /> : null}
                  {inactivePct > 0 ? <span className="h-full bg-muted-foreground/30" style={{ width: `${inactivePct}%` }} /> : null}
                </div>
              ) : null}
            </div>
          }
          to={failed > 0 ? "/channels?status=attention" : "/channels"}
        />

        <BentoCard
          label="今日倍率变动"
          icon={<Scale className="size-4" strokeWidth={2} />}
          iconTone="bg-token-out/12 text-token-out"
          value={changed}
          valueClassName={changed > 0 ? "text-token-out" : undefined}
          footer={changed > 0 ? "点击跨渠道对比最新倍率 →" : "各上游分组倍率稳定"}
          to="/channels/rates"
        />
      </div>
    </div>
  )
}
