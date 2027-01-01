import { Skeleton } from "@/components/ui/skeleton"
import { LineChart, TriangleAlert } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { lazy, Suspense, useMemo } from "react"
import { Link } from "react-router-dom"
import { LoadBoundary, RowsSkeleton } from "@/components/load-boundary"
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
              <LoadBoundary><Suspense fallback={null}><BalanceArea data={points} gradientID="channel-balance" /></Suspense></LoadBoundary>
            ) : (
              history.loading ? <Skeleton className="wait-in size-full" /> : (
                <div className="flex h-full items-center justify-center">{history.error ? <EmptyState compact icon={TriangleAlert} title="走势没有读到">{history.error}</EmptyState> : <EmptyState compact icon={LineChart} title="还画不出走势">至少要采集到两次余额，默认 15 分钟采一次。</EmptyState>}</div>
              )
            )}
          </div>
        </Panel>
        <Panel title="倍率变动">
          {changeItems.length === 0 ? (
            changes.loading ? <RowsSkeleton /> : <EmptyState title="倍率还没有变过" />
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
        refs ? <EmptyState title="还没有网关组使用这个渠道" action={<Button asChild variant="outline" size="sm"><Link to="/gateway/groups?tab=routes">去网关组配置路由</Link></Button>} />
          : error ? <EmptyState icon={TriangleAlert} title="网关路由没有读到">{error}</EmptyState> : <RowsSkeleton rows={3} />
      ) : (
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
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
              const [label, dot] = off ? [route.enabled === false ? "路由停用" : "网关组停用", "bg-muted-foreground/40"] : cooling ? ["冷却中", "bg-warning"] : ["启用", "bg-success"]
              return (
                <TableRow key={route.id} className="h-12">
                  <TableCell className="pl-5">
                    <Link to={`/gateway/groups?group=${group.id}&route=${route.id}&tab=routes`} className="font-medium hover:text-brand">{group.name}</Link>
                  </TableCell>
                  <TableCell>{route.source_group_name || "—"}</TableCell>
                  <TableCell><span className={cn("inline-flex items-center gap-2", off && "text-muted-foreground")}><span className={cn("size-1.5 rounded-full", dot)} />{label}</span></TableCell>
                  <TableCell className="text-right tabular-nums">{formatRatio(route.billing_rate_multiplier)}</TableCell>
                  <TableCell className="text-right tabular-nums">{stat ? formatCompactNumber(stat.requests) : "—"}</TableCell>
                  <TableCell className="text-right tabular-nums">{stat && stat.requests > 0 ? `${((stat.success / stat.requests) * 100).toFixed(1)}%` : "—"}</TableCell>
                  <TableCell className="pr-5 text-right tabular-nums">{formatDurationMS(stat?.avg_first_token_ms || null)}</TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}
    </Panel>
  )
}
