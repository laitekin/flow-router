import { useEffect, useRef, type ReactNode } from "react"
import { Link } from "react-router-dom"
import {
  CreditCard, KeyRound, Layers, LogIn, MoreHorizontal, Pause, Pencil, Play, Trash2, XCircle,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { BalanceAlertStatus, Channel } from "@/lib/api-types"
import { channelAvatarGradient, channelMonogram } from "@/lib/channel-avatar"
import { channelTypeLabel, formatRatio } from "@/lib/format"
import { useChannelRates } from "@/lib/queries"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import { formatRunway, runwayTooltip } from "./balance-runway"
import { RUNWAY_SEGMENTS, channelStatusOf, runwaySegments, type ChannelRouteRef } from "./channel-list-utils"
import type { ChannelActions } from "./use-channel-actions"

const AVATAR_SIZE = {
  sm: "size-6 rounded-md text-[11px]",
  md: "size-8 rounded-lg text-xs",
  lg: "size-11 rounded-2xl text-base shadow-sm",
} as const

/** 按渠道名稳定生成的彩色首字母圆角徽标（OpenRouter 风格，一眼区分站点）。 */
export function ChannelAvatar({
  name,
  size = "md",
  dimmed = false,
  className,
}: {
  name: string
  size?: keyof typeof AVATAR_SIZE
  dimmed?: boolean
  className?: string
}) {
  return (
    <span
      aria-hidden
      className={cn(
        "inline-flex shrink-0 items-center justify-center bg-linear-to-br font-semibold text-white ring-1 ring-inset ring-white/20 select-none",
        AVATAR_SIZE[size],
        channelAvatarGradient(name),
        dimmed && "opacity-55 saturate-50",
        className,
      )}
    >
      {channelMonogram(name)}
    </span>
  )
}

export function TypeLabel({ type }: { type: string }) {
  const isNewAPI = type === "newapi"
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center rounded-md border px-1.5 py-0.5 text-[11px] leading-none font-medium",
        isNewAPI
          ? SOFT.violet.badge
          : "border-teal-200 bg-teal-500/10 text-teal-700 dark:border-teal-800/80 dark:text-teal-300",
      )}
    >
      {channelTypeLabel(type)}
    </span>
  )
}

/** 柔和胶囊状态标签：圆点 + 语义淡底，兼顾可扫视性与克制感。 */
export function ChannelStatusLabel({ channel, alert, className }: { channel: Channel; alert?: BalanceAlertStatus; className?: string }) {
  const status = channelStatusOf(channel, alert?.level)
  const [label, dot, pill] = !channel.monitor_enabled
    ? ["已暂停", "bg-muted-foreground/50", "bg-muted text-muted-foreground"]
    : status === "failed"
      ? ["登录失败", "bg-danger", "bg-danger/10 text-danger"]
      : status === "low"
        ? alert?.level === "exhausted"
          ? ["已耗尽", "bg-danger", "bg-danger/10 text-danger"]
          : alert?.level === "critical"
            ? ["余额紧急", "bg-danger", "bg-danger/10 text-danger"]
            : ["余额偏低", "bg-warning", "bg-warning/12 text-warning"]
        : status === "idle"
          ? ["未采集", "bg-muted-foreground/45", "bg-muted text-muted-foreground"]
          : ["健康", "bg-success", "bg-success/10 text-success"]
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium whitespace-nowrap", pill, className)}>
      <span className={cn("size-1.5 rounded-full", dot)} />
      {label}
    </span>
  )
}

/** 可用时长条：7 格圆角胶囊，一格一天。余额能撑多久一眼可见。 */
export function RunwayMeter({ alert, className }: { alert?: BalanceAlertStatus; className?: string }) {
  if (!alert) return <span className="text-xs text-muted-foreground">待评估</span>
  const exhausted = alert.level === "exhausted"
  const lit = exhausted ? 0 : runwaySegments(alert.runway_hours)
  const tone = alert.level === "ok" ? "bg-success" : alert.level === "warn" ? "bg-warning" : "bg-danger"
  const text = alert.level === "ok" ? "text-foreground" : alert.level === "warn" ? "text-warning" : "text-danger"
  const idle = !exhausted && alert.runway_hours == null
  return (
    <Tooltip delayDuration={200}>
      <TooltipTrigger asChild>
        <span className={cn("inline-flex items-center gap-2.5", className)}>
          <span className="flex gap-1" aria-hidden>
            {Array.from({ length: RUNWAY_SEGMENTS }, (_, i) => (
              <span
                key={i}
                className={cn(
                  "h-3.5 w-1.5 rounded-full transition-colors",
                  i < lit ? tone : exhausted ? "bg-danger/20" : "bg-foreground/10",
                )}
              />
            ))}
          </span>
          <span className={cn("font-mono text-xs font-medium whitespace-nowrap tabular-nums", idle ? "text-muted-foreground" : text)}>
            {exhausted ? "已耗尽" : idle ? "无消耗" : formatRunway(alert.runway_hours)}
          </span>
        </span>
      </TooltipTrigger>
      <TooltipContent side="top" sideOffset={6} className="max-w-72 whitespace-pre-line">{runwayTooltip(alert)}</TooltipContent>
    </Tooltip>
  )
}

function ratioPillClass(ratio: number) {
  if (ratio <= 0.8) return SOFT.emerald.badge
  if (ratio > 2) return SOFT.rose.badge
  if (ratio > 1.2) return SOFT.amber.badge
  return "border-border bg-muted/70 text-foreground/85"
}

/** 最低倍率胶囊 + 分组数。倍率变化慢，只在渠道重新采集后才重拉。 */
export function RateSummary({ channel }: { channel: Channel }) {
  const { data, refetch } = useChannelRates(channel.id, channel.only_created_key_groups_enabled, false)
  const refetchRef = useRef(refetch)
  refetchRef.current = refetch
  const seen = useRef(channel.updated_at)
  useEffect(() => {
    if (seen.current === channel.updated_at) return
    seen.current = channel.updated_at
    refetchRef.current()
  }, [channel.updated_at])

  if (!data) return <span className="text-muted-foreground">…</span>
  if (data.length === 0) return <span className="text-muted-foreground">—</span>
  const minRatio = Math.min(...data.map((r) => r.ratio))
  return (
    <Link to={`/channels/${channel.id}?tab=catalog`} className="group/rate inline-flex items-center gap-1.5 whitespace-nowrap">
      <span
        className={cn(
          "inline-flex items-center rounded-md border px-1.5 py-0.5 font-mono text-xs font-semibold tabular-nums transition-opacity group-hover/rate:opacity-85",
          ratioPillClass(minRatio),
        )}
      >
        {formatRatio(minRatio)}
      </span>
      <span className="text-xs text-muted-foreground">{data.length} 组</span>
    </Link>
  )
}

export function RouteRefsSummary({ channel, refs }: { channel: Channel; refs: Map<number, ChannelRouteRef[]> | null }) {
  if (!refs) return <span className="text-muted-foreground">…</span>
  const list = refs.get(channel.id) ?? []
  if (list.length === 0) return <span className="text-xs text-muted-foreground">未引用</span>
  const enabled = list.filter((ref) => ref.route.enabled !== false).length
  const names = [...new Set(list.map((ref) => ref.group.name))]
  const allOff = enabled === 0
  return (
    <Tooltip delayDuration={200}>
      <TooltipTrigger asChild>
        <Link to={`/channels/${channel.id}`} className="inline-flex items-center gap-1 whitespace-nowrap">
          <span
            className={cn(
              "max-w-28 truncate rounded-md px-2 py-0.5 text-xs font-medium",
              allOff ? "bg-danger/10 text-danger" : "bg-muted text-foreground/85 hover:text-brand",
            )}
          >
            {allOff ? `0/${list.length} 启用` : names[0]}
          </span>
          {!allOff && names.length > 1 ? (
            <span className="rounded-md bg-brand/10 px-1.5 py-0.5 font-mono text-[11px] font-semibold tabular-nums text-brand">
              +{names.length - 1}
            </span>
          ) : null}
        </Link>
      </TooltipTrigger>
      <TooltipContent side="top" sideOffset={6}>
        {`${names.join("、")}（${enabled}/${list.length} 路由启用）`}
      </TooltipContent>
    </Tooltip>
  )
}

export function ChannelMenu({
  channel, actions, compact = false, onDeleted, trigger,
}: {
  channel: Channel
  actions: ChannelActions
  /** 详情页已有标签页，不需要重复的跳转项 */
  compact?: boolean
  onDeleted?: () => void
  trigger?: ReactNode
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        {trigger ?? (
          <Button variant="ghost" size="icon-sm" className="text-muted-foreground" aria-label={`${channel.name} 的更多操作`} disabled={actions.busy}>
            <MoreHorizontal className="size-4" />
          </Button>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        {compact ? null : (
          <>
            {([
              ["catalog", "分组与模型", Layers],
              ["keys", "API 密钥", KeyRound],
              ["billing", "充值与兑换", CreditCard],
              ["config", "编辑配置", Pencil],
            ] as const).map(([tab, label, Icon]) => (
              <DropdownMenuItem key={tab} asChild>
                <Link to={`/channels/${channel.id}?tab=${tab}`}><Icon className="size-4" />{label}</Link>
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem disabled={actions.syncing} onSelect={() => void actions.startStream(channel, "test-login")}>
              <LogIn className="size-4" />测试登录
            </DropdownMenuItem>
          </>
        )}
        <DropdownMenuItem onSelect={() => actions.setMonitor([channel], !channel.monitor_enabled)}>
          {channel.monitor_enabled ? <Pause className="size-4" /> : <Play className="size-4" />}
          {channel.monitor_enabled ? "暂停监控" : "恢复监控"}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => void actions.clearLogin(channel)}>
          <XCircle className="size-4" />清空登录信息
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive" onSelect={() => void actions.remove(channel, onDeleted)}>
          <Trash2 className="size-4" />删除渠道
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
