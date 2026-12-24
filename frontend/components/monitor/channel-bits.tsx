import { useEffect, useRef, useState, type ReactNode } from "react"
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
import { channelTypeLabel, formatRatio } from "@/lib/format"
import { useChannelRates } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { formatRunway, runwayTooltip } from "./balance-runway"
import { RUNWAY_SEGMENTS, channelInitial, channelStatusOf, runwaySegments, type ChannelRouteRef } from "./channel-list-utils"
import type { ChannelActions } from "./use-channel-actions"
import { useSiteIcon } from "./use-site-icon"

/** 站点图标；还没取到或站点没有图标时显示首字。 */
export function ChannelAvatar({ channel, className }: { channel: Pick<Channel, "id" | "name" | "site_url">; className?: string }) {
  const icon = useSiteIcon(channel)
  const [broken, setBroken] = useState<string | null>(null)
  const showIcon = icon !== "" && broken !== icon
  return (
    <span
      aria-hidden
      className={cn(
        "flex size-9 shrink-0 items-center justify-center overflow-hidden rounded-[10px] text-sm font-semibold text-foreground/80",
        // 图标多按浅色背景设计，深色模式下也垫白底，黑色 Logo 才看得见
        showIcon ? "bg-white ring-1 ring-foreground/10 ring-inset" : "bg-muted",
        className,
      )}
    >
      {showIcon ? <img src={icon} alt="" className="size-full object-contain" onError={() => setBroken(icon)} /> : channelInitial(channel.name)}
    </span>
  )
}

export function TypeLabel({ type }: { type: string }) {
  return (
    <span className="shrink-0 rounded-[5px] px-1.5 py-px text-xs font-medium bg-muted text-muted-foreground">
      {channelTypeLabel(type)}
    </span>
  )
}

const NEUTRAL = "bg-muted text-muted-foreground"
const DANGER = "bg-red-100 text-red-700 dark:bg-red-400/15 dark:text-red-300"

/** 状态标签，配色与 sub2api 的 badge 一致。 */
export function ChannelStatusLabel({ channel, alert, className }: { channel: Channel; alert?: BalanceAlertStatus; className?: string }) {
  const status = channelStatusOf(channel, alert?.level)
  const [label, tone] = !channel.monitor_enabled
    ? ["已暂停", NEUTRAL]
    : status === "failed"
      ? ["登录失败", DANGER]
      : status === "low"
        ? alert?.level === "exhausted"
          ? ["已耗尽", DANGER]
          : alert?.level === "critical"
            ? ["余额紧急", DANGER]
            : ["余额偏低", "bg-amber-100 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300"]
        : status === "idle"
          ? ["未采集", NEUTRAL]
          : ["健康", "bg-emerald-100 text-emerald-800 dark:bg-emerald-400/15 dark:text-emerald-300"]
  return <span className={cn("inline-flex w-fit items-center rounded-full px-2.5 py-0.5 text-xs font-medium whitespace-nowrap", tone, className)}>{label}</span>
}

/** 可用时长条：7 格，一格一天。余额能撑多久一眼可见，比单看金额更有用。 */
export function RunwayMeter({ alert, className }: { alert?: BalanceAlertStatus; className?: string }) {
  if (!alert) return <span className="text-sm text-muted-foreground">待评估</span>
  const exhausted = alert.level === "exhausted"
  const lit = exhausted ? 0 : runwaySegments(alert.runway_hours)
  const tone = alert.level === "ok" ? "bg-emerald-500" : alert.level === "warn" ? "bg-warning" : "bg-danger"
  const text = alert.level === "ok" ? "text-foreground" : alert.level === "warn" ? "text-warning" : "text-danger"
  const idle = !exhausted && alert.runway_hours == null
  return (
    <Tooltip delayDuration={200}>
      <TooltipTrigger asChild>
        <span className={cn("inline-flex items-center gap-2.5", className)}>
          <span className="flex gap-[3px]" aria-hidden>
            {Array.from({ length: RUNWAY_SEGMENTS }, (_, i) => (
              <span key={i} className={cn("h-3.5 w-[5px] rounded-full", i < lit ? tone : exhausted ? "bg-danger/20" : "bg-foreground/10")} />
            ))}
          </span>
          <span className={cn("whitespace-nowrap text-sm tabular-nums", idle ? "text-muted-foreground" : text)}>
            {exhausted ? "已耗尽" : idle ? "无消耗" : formatRunway(alert.runway_hours)}
          </span>
        </span>
      </TooltipTrigger>
      <TooltipContent side="top" sideOffset={6} className="max-w-72 whitespace-pre-line">{runwayTooltip(alert)}</TooltipContent>
    </Tooltip>
  )
}

/** 最低倍率 + 分组数。倍率变化慢，只在渠道重新采集后才重拉。 */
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
  return (
    <Link to={`/channels/${channel.id}?tab=catalog`} className="group/rate block whitespace-nowrap">
      <span className="block font-medium tabular-nums group-hover/rate:underline">{formatRatio(Math.min(...data.map((r) => r.ratio)))}</span>
      <span className="block text-xs text-muted-foreground">共 {data.length} 组</span>
    </Link>
  )
}

export function RouteRefsSummary({ channel, refs }: { channel: Channel; refs: Map<number, ChannelRouteRef[]> | null }) {
  if (!refs) return <span className="text-muted-foreground">…</span>
  const list = refs.get(channel.id) ?? []
  if (list.length === 0) return <span className="text-sm text-muted-foreground">未引用</span>
  const enabled = list.filter((ref) => ref.route.enabled !== false).length
  const names = [...new Set(list.map((ref) => ref.group.name))]
  return (
    <Tooltip delayDuration={200}>
      <TooltipTrigger asChild>
        <Link to={`/channels/${channel.id}`} className="group/refs block w-fit whitespace-nowrap text-sm tabular-nums">
          <span className="block group-hover/refs:underline">{names.length} 组</span>
          <span className="block text-xs text-muted-foreground">{enabled}/{list.length} 启用</span>
        </Link>
      </TooltipTrigger>
      <TooltipContent side="top" sideOffset={6}>{names.join("、")}</TooltipContent>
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
