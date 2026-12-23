import { lazy, Suspense, useMemo } from "react"
import { Link } from "react-router-dom"
import { LoadBoundary } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { Channel } from "@/lib/api-types"
import { dateTime, formatCompactNumber, formatDurationMS, formatRatio } from "@/lib/format"
import { useChannelBalanceHistory, useGatewayUsageSummary, useRateChanges } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { normalizeBalanceHistory, type ChannelRouteRef } from "./channel-list-utils"
import { ChannelSubscriptionUsageSummary } from "./channel-subscription-usage-dialog"
import { MultiplierChangeRow } from "./multiplier-changes"

const BalanceArea = lazy(() => import("./balance-trend-chart").then((m) => ({ default: m.BalanceArea })))

export function ChannelOverviewTab({ channel, refs, refsError }: { channel: Channel; refs: ChannelRouteRef[] | null; refsError: string | null }) {
  const history = useChannelBalanceHistory(channel.id)
  const changes = useRateChanges(1, 6, channel.id)
  const points = useMemo(
    () => normalizeBalanceHistory(history.data ?? []).map((p) => ({ label: dateTime(new Date(p.time).toISOString()), value: p.balance })),
    [history.data],
  )
  const changeItems = changes.data?.items ?? []

  return (
    <div className="space-y-6">
      <ChannelSubscriptionUsageSummary channel={channel} />
      <div className="grid items-stretch gap-6 xl:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
        <Panel title="余额走势" hint={points.length > 1 ? `${points[0].label} 起` : undefined}>
          <div className="h-76 px-5 py-4">
            {points.length > 1 ? (
              <LoadBoundary>
                <Suspense fallback={null}>
                  <BalanceArea data={points} gradientID="channel-balance" threshold={channel.balance_threshold} />
                </Suspense>
              </LoadBoundary>
            ) : (
              <p className="flex h-full items-center justify-center text-sm text-muted-foreground">
                {history.loading ? "加载中…" : history.error ? `加载失败：${history.error}` : "采集两次以上后显示走势"}
              </p>
            )}
          </div>
        </Panel>
        <Panel title="倍率变动">
          {changeItems.length === 0 ? (
            <p className="px-5 py-20 text-center text-sm text-muted-foreground">{changes.loading ? "加载中…" : "这个渠道的倍率还没有变过"}</p>
          ) : (
            <ul className="divide-y divide-border">{changeItems.map((item) => <MultiplierChangeRow key={item.id} item={item} />)}</ul>
          )}
        </Panel>
      </div>
      <GatewayRoutes refs={refs} error={refsError} />
    </div>
  )
}

function GatewayRoutes({ refs, error }: { refs: ChannelRouteRef[] | null; error: string | null }) {
  const stats = useGatewayUsageSummary().data?.routes
  return (
    <Panel title="引用它的网关路由" hint="用量为近 24 小时">
      {!refs || refs.length === 0 ? (
        <div className="px-5 py-14 text-center text-sm text-muted-foreground">
          <p>{refs ? "还没有网关组使用这个渠道" : error ? `加载失败：${error}` : "加载中…"}</p>
          {refs ? <Button asChild variant="outline" size="sm" className="mt-4"><Link to="/gateway/groups?tab=routes">去网关组配置路由</Link></Button> : null}
        </div>
      ) : (
        <Table>
          <TableHeader>
            <TableRow className="bg-muted/45 hover:bg-muted/45">
              <TableHead className="pl-5">网关组</TableHead>
              <TableHead>源分组</TableHead>
              <TableHead>状态</TableHead>
              <TableHead className="text-right">计费倍率</TableHead>
              <TableHead className="text-right">请求</TableHead>
              <TableHead className="text-right">成功率</TableHead>
              <TableHead className="pr-5 text-right">平均首字</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {refs.map(({ group, route }) => {
              const stat = stats?.[String(route.id)]
              const cooling = !!route.temp_unschedulable_until && new Date(route.temp_unschedulable_until).getTime() > Date.now()
              const off = route.enabled === false || group.status !== "active"
              const [label, dot, pill] = off
                ? [route.enabled === false ? "路由停用" : "网关组停用", "bg-muted-foreground/45", "bg-muted text-muted-foreground"]
                : cooling
                  ? ["冷却中", "bg-warning", "bg-warning/12 text-warning"]
                  : ["启用", "bg-success", "bg-success/10 text-success"]
              const successPct = stat && stat.requests > 0 ? (stat.success / stat.requests) * 100 : null
              return (
                <TableRow key={route.id} className="h-13 transition-colors hover:bg-muted/40">
                  <TableCell className="pl-5">
                    <Link to={`/gateway/groups?group=${group.id}&route=${route.id}&tab=routes`} className="font-semibold transition-colors hover:text-brand">
                      {group.name}
                    </Link>
                  </TableCell>
                  <TableCell>
                    {route.source_group_name ? (
                      <span className="rounded-md bg-muted px-2 py-0.5 font-mono text-xs text-foreground/85">{route.source_group_name}</span>
                    ) : "—"}
                  </TableCell>
                  <TableCell>
                    <span className={cn("inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium", pill)}>
                      <span className={cn("size-1.5 rounded-full", dot)} />
                      {label}
                    </span>
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs font-medium tabular-nums">{formatRatio(route.billing_rate_multiplier)}</TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">{stat ? formatCompactNumber(stat.requests) : "—"}</TableCell>
                  <TableCell
                    className={cn(
                      "text-right font-mono text-xs font-medium tabular-nums",
                      successPct == null ? "text-muted-foreground" : successPct >= 95 ? "text-money" : successPct >= 80 ? "text-warning" : "text-danger",
                    )}
                  >
                    {successPct != null ? `${successPct.toFixed(1)}%` : "—"}
                  </TableCell>
                  <TableCell className="pr-5 text-right font-mono text-xs tabular-nums text-muted-foreground">
                    {formatDurationMS(stat?.avg_first_token_ms || null)}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}
    </Panel>
  )
}
