import { useMemo, useState, type Dispatch, type SetStateAction } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight, Check, ChevronDown, Loader2, Play, Plus, Trash2, Zap } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { cn } from "@/lib/utils"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { formatDurationMS, formatRatio, money } from "@/lib/format"
import { StatLine, SUMMARY_WINDOW_LABEL } from "./usage-stat"
import type {
  Channel,
  GatewayProviderOption,
  GatewayRateConvertMode,
  GatewayRoute,
  GatewayRouteCooldownState,
  GatewayRouteSourceKind,
  GatewayUpstreamProtocol,
  GatewayUsageStat,
  GatewayUserAgentMode,
  RateSnapshot,
} from "@/lib/api-types"
import {
  emptyRoute,
  formatRate,
  hasRouteCooldown,
  hasRoutePauseError,
  isRouteTempPaused,
  routeAccountRate,
  routeCooldownLabels,
  routeSourceKind,
  sourceGroupOptionValue,
  sourceGroupSelectValue,
} from "./gateway-utils"
import { assignRouteTiers } from "./route-tiers"
import { TierBadge } from "./tier-badge"

type ChannelOption = { id: number; name: string }

type SortedRouteRow = {
  route: Partial<GatewayRoute>
  index: number
  rate: number
}

const UA_MODE_OPTIONS: {
  value: GatewayUserAgentMode
  label: string
  description: string
}[] = [
  {
    value: "passthrough",
    label: "透传",
    description: "原样转发客户端 UA",
  },
  {
    value: "group",
    label: "网关组",
    description: "使用组级 User-Agent；组未填写则透传",
  },
  {
    value: "custom",
    label: "自定义",
    description: "本路由自定义 User-Agent，留空则透传",
  },
]

/**
 * 路由 User-Agent：外观像 Select；用 Popover 承载选项，
 * 选「自定义」后在选项下方展开输入框（Radix Select 内嵌 input 无法可靠聚焦输入）。
 */
function RouteUserAgentSelect({
  mode,
  custom,
  onModeChange,
  onCustomChange,
}: {
  mode: GatewayUserAgentMode
  custom: string
  onModeChange: (mode: GatewayUserAgentMode) => void
  onCustomChange: (value: string) => void
}) {
  const [open, setOpen] = useState(false)
  const customTrim = custom.trim()
  const modeLabel =
    UA_MODE_OPTIONS.find((o) => o.value === mode)?.label ?? "透传"
  const triggerTitle =
    mode === "custom" && customTrim ? `自定义：${customTrim}` : modeLabel

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          title={triggerTitle}
          className={cn(
            "border-input bg-transparent shadow-xs dark:bg-input/30 dark:hover:bg-input/50",
            "focus-visible:border-ring focus-visible:ring-ring/50",
            "flex h-9 w-[6.5rem] items-center justify-between gap-1 rounded-md border px-3 py-2 text-sm whitespace-nowrap outline-none focus-visible:ring-[3px]",
          )}
        >
          <span className="min-w-0 flex-1 truncate text-left">{modeLabel}</span>
          <ChevronDown className="size-4 shrink-0 opacity-50" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        align="start"
        className="w-64 p-1"
        // 选「自定义」时由 input autoFocus 接管，避免 Popover 抢焦点到触发器
        onOpenAutoFocus={(e) => {
          if (mode === "custom") e.preventDefault()
        }}
      >
        <div
          className="flex flex-col gap-0.5"
          role="listbox"
          aria-label="User-Agent 策略"
        >
          {UA_MODE_OPTIONS.map((opt) => {
            const selected = mode === opt.value
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={selected}
                className={cn(
                  "hover:bg-accent hover:text-accent-foreground relative flex w-full cursor-default flex-col items-start rounded-sm py-1.5 pr-8 pl-2 text-left text-sm outline-hidden",
                  selected && "bg-accent/60",
                )}
                onClick={() => {
                  onModeChange(opt.value)
                  if (opt.value !== "custom") {
                    setOpen(false)
                  }
                }}
              >
                <span className="font-medium leading-none">{opt.label}</span>
                <span className="mt-0.5 text-xs leading-snug font-normal text-muted-foreground">
                  {opt.description}
                </span>
                {selected ? (
                  <Check className="absolute top-2 right-2 size-4" />
                ) : null}
              </button>
            )
          })}
        </div>
        {mode === "custom" ? (
          <div className="mt-1 border-t border-border px-2 pt-2 pb-2">
            <Input
              key="ua-custom-input"
              autoFocus
              className="h-8 w-full text-xs"
              value={custom}
              placeholder="自定义 User-Agent，留空则透传"
              onChange={(e) => onCustomChange(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault()
                  setOpen(false)
                }
                e.stopPropagation()
              }}
            />
            <p className="mt-1 text-[11px] leading-4 text-muted-foreground">
              回车或点击外部关闭
            </p>
          </div>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

type RoutesPanelProps = {
  busy: boolean
  rateSort: string
  onRateSortChange: (v: string) => void
  /** 组级开关状态（编辑组对话框配置）；仅用于说明文案，路由栏不提供开关 */
  rateResortEnabled: boolean
  onSaveSort: () => void
  routeDrafts: Partial<GatewayRoute>[]
  setRouteDrafts: Dispatch<SetStateAction<Partial<GatewayRoute>[]>>
  sortedRouteRows: SortedRouteRow[]
  channelList: ChannelOption[]
  providerOptions: GatewayProviderOption[]
  sourceGroupsByChannel: Record<number, RateSnapshot[]>
  onLoadSourceGroups: (channelID: number) => void
  onLoadProviderOptions: () => void
  onSaveRoutes: () => void
  onEnsureKeys: () => void
  /** 打开「快速配置」向导 */
  onQuickSetup?: () => void
  onClearRoutePause: (routeID?: number) => void
  onShowPauseError: (route: Partial<GatewayRoute>) => void
  /** 各路由仍生效的冷却（key 为路由 id） */
  routeCooldowns?: Record<number, GatewayRouteCooldownState>
  /** 先测试上游，成功后解除冷却并恢复调度 */
  onReleaseCooldown?: (routeID?: number) => void
  releasingRouteID?: number | null
  highlightedRouteID?: number | null
  /** 各路由 24h 用量（按尝试计，key 为路由 id） */
  stats?: Record<string, GatewayUsageStat>
}

function channelLinkTitle(channel?: Pick<Channel, "name"> & Partial<Channel>) {
  if (!channel) return "打开渠道详情"
  return `打开 ${channel.name} · 余额 ${money(channel.last_balance)}${channel.last_error ? " · 登录失败" : ""}`
}

export function RoutesPanel({
  busy,
  rateSort,
  onRateSortChange,
  rateResortEnabled,
  onSaveSort,
  routeDrafts,
  setRouteDrafts,
  sortedRouteRows,
  channelList,
  providerOptions,
  sourceGroupsByChannel,
  onLoadSourceGroups,
  onLoadProviderOptions,
  onSaveRoutes,
  onEnsureKeys,
  onQuickSetup,
  onClearRoutePause,
  onShowPauseError,
  routeCooldowns,
  onReleaseCooldown,
  releasingRouteID,
  highlightedRouteID,
  stats,
}: RoutesPanelProps) {
  // 主备分档：与后端调度一致（不可调度的路由不分档）
  const tierByIndex = useMemo(() => {
    const now = Date.now()
    const entries = assignRouteTiers(
      sortedRouteRows.map(({ route: r, index, rate }) => {
        const cooldown = r.id ? routeCooldowns?.[r.id] : undefined
        const paused = isRouteTempPaused(r.temp_unschedulable_until, now) || hasRouteCooldown(cooldown)
        return {
          item: index,
          index,
          rate: Number.isFinite(rate) ? rate : 0,
          weight: r.weight == null ? 1 : Math.max(0, Number(r.weight) || 0),
          state: r.enabled === false ? ("disabled" as const) : paused ? ("paused" as const) : ("active" as const),
        }
      }),
      rateSort,
    )
    return new Map(entries.map((e) => [e.item, e]))
  }, [sortedRouteRows, routeCooldowns, rateSort])

  return (
    <div className="space-y-4">
<Card className="overflow-hidden border-border shadow-none">
  <CardContent className="space-y-3 p-4 sm:p-5">
    <div className="flex flex-wrap items-center gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Label className="shrink-0 whitespace-nowrap text-sm">
          路由顺序
        </Label>
        <Select value={rateSort} onValueChange={onRateSortChange}>
          <SelectTrigger className="h-9 w-[6.5rem]">
            <SelectValue placeholder="排序" />
          </SelectTrigger>
          <SelectContent className="min-w-[11rem]">
            <SelectItem value="asc" description="低倍率先试">
              升序
            </SelectItem>
            <SelectItem value="desc" description="高倍率先试">
              降序
            </SelectItem>
            <SelectItem value="manual" description="在接线台拖动调整">
              手动
            </SelectItem>
          </SelectContent>
        </Select>
        <Button
          size="sm"
          variant="outline"
          className="h-9"
          disabled={busy}
          onClick={() => void onSaveSort()}
        >
          保存排序
        </Button>
      </div>
      <div className="flex-1" />
      {onQuickSetup ? (
        <Button size="sm" variant="outline" className="h-9" onClick={onQuickSetup} disabled={busy}>
          <Zap className="size-3.5" /> 快速配置
        </Button>
      ) : null}
      <Button
        size="sm"
        variant="outline"
        className="h-9"
        onClick={() => setRouteDrafts([...routeDrafts, emptyRoute()])}
      >
        <Plus className="size-3.5" /> 手动添加
      </Button>
      <Button
        size="sm"
        className="h-9"
        onClick={() => void onSaveRoutes()}
        disabled={busy}
      >
        保存路由
      </Button>
      <Button
        size="sm"
        variant="secondary"
        className="h-9"
        onClick={() => void onEnsureKeys()}
        disabled={busy}
      >
        <Play className="size-3.5" /> 确保上游密钥
      </Button>
    </div>
    <p className="text-xs leading-5 text-muted-foreground">
      列表顺序 = 尝试顺序：
      {rateSort === "manual"
        ? "按接线台里拖好的顺序逐条尝试，倍率只用来算成本。"
        : `按账号计费倍率${rateSort === "desc" ? "从高到低" : "从低到高"}排列，同倍率的路由是同一档，档内按权重分流。`}
      （
      <TierBadge tier={0} className="mx-0.5 align-middle" />→
      <TierBadge tier={1} className="mx-0.5 align-middle" />→
      <TierBadge tier={2} className="mx-0.5 align-middle" />
      …）整档失败 / 冷却才顺延到下一档。
      {rateResortEnabled
        ? "已在编辑组中开启「渠道分组价格倍率重排」：倍率扫描结束后会按源分组实时倍率自动重写顺序与计费倍率。"
        : "未开启价格倍率重排时，仅保存路由 / 改排序方向会落库顺序；可在编辑组中开启。"}
      点「保存排序」写入组配置；「保存路由」也会按当前排序写回 position。
    </p>
    <div className="overflow-x-auto">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-8 text-center" title="尝试顺序">#</TableHead>
            <TableHead className="min-w-40" title="按尝试计：每次重试 / 顺延都算一次">
              {SUMMARY_WINDOW_LABEL} 健康
            </TableHead>
            <TableHead>类型</TableHead>
            <TableHead>来源</TableHead>
            <TableHead>源分组</TableHead>
            <TableHead>上游协议</TableHead>
            <TableHead>User-Agent</TableHead>
            <TableHead>权重</TableHead>
            <TableHead className="min-w-28">倍率换算</TableHead>
            <TableHead className="min-w-32">账号计费倍率</TableHead>
            <TableHead>启用</TableHead>
            <TableHead>上游 Key</TableHead>
            <TableHead />
          </TableRow>
        </TableHeader>
        <TableBody>
          {sortedRouteRows.map(({ route: r, index: idx }, order) => {
            const tierEntry = tierByIndex.get(idx)
            const kind = routeSourceKind(r)
            const chId = Number(r.source_channel_id) || 0
            const providerID = Number(r.gateway_provider_id) || 0
            const sgs = sourceGroupsByChannel[chId] ?? []
            const provider = providerOptions.find((p) => p.id === providerID)
            const calculatedRate =
              kind === "provider"
                ? (r.rate_convert_mode as string) === "custom"
                  ? Number(r.rate_convert_value) ||
                    provider?.default_billing_rate ||
                    1
                  : provider?.default_billing_rate || 1
                : routeAccountRate(r, sgs)
            const cooldown = r.id ? routeCooldowns?.[r.id] : undefined
            const uaMode: GatewayUserAgentMode =
              r.user_agent_mode === "group" || r.user_agent_mode === "custom"
                ? r.user_agent_mode
                : "passthrough"
            return (
              <TableRow
                key={r.id ?? `new-${idx}`}
                id={r.id ? `gateway-route-${r.id}` : undefined}
                className={cn(
                  "transition-colors duration-300",
                  highlightedRouteID === r.id &&
                    "bg-primary/10 ring-1 ring-inset ring-primary/40",
                )}
              >
                <TableCell className="text-center text-xs tabular-nums text-muted-foreground">
                  <div className="flex flex-col items-center gap-1">
                    <TierBadge
                      tier={tierEntry?.tier ?? -1}
                      inactiveLabel={tierEntry?.state === "paused" ? "冷却" : "停用"}
                      title={
                        tierEntry && tierEntry.tier >= 0
                          ? tierEntry.tierSize > 1
                            ? `同档 ${tierEntry.tierSize} 条按权重分流，本条 ${Math.round(tierEntry.share * 100)}%`
                            : tierEntry.tier === 0
                              ? "主路由：首选"
                              : `备用第 ${tierEntry.tier} 档`
                          : "不参与调度"
                      }
                    />
                    {tierEntry && tierEntry.tierSize > 1 ? (
                      <span className="text-[11px] tabular-nums text-muted-foreground">{Math.round(tierEntry.share * 100)}%</span>
                    ) : (
                      <span className="text-[11px] tabular-nums text-muted-foreground/60">{order + 1}</span>
                    )}
                  </div>
                </TableCell>
                <TableCell>
                  {r.id ? (
                    <div className="space-y-0.5">
                      {isRouteTempPaused(r.temp_unschedulable_until) ||
                      hasRouteCooldown(cooldown) ? (
                        <div className="text-xs font-medium text-red-600 dark:text-red-400">
                          冷却中 · 本次跳过
                        </div>
                      ) : r.enabled === false ? (
                        <div className="text-xs text-muted-foreground">已停用</div>
                      ) : null}
                      <StatLine stat={stats?.[String(r.id)]} showCost={false} />
                      {stats?.[String(r.id)]?.avg_first_token_ms != null ? (
                        <div className="text-xs tabular-nums text-muted-foreground">
                          首字 {formatDurationMS(stats[String(r.id)].avg_first_token_ms)} · 费用 $
                          {stats[String(r.id)].cost.toFixed(2)}
                        </div>
                      ) : null}
                    </div>
                  ) : (
                    <span className="text-xs text-muted-foreground">保存后统计</span>
                  )}
                </TableCell>
                <TableCell>
                  <Select
                    value={kind}
                    onValueChange={(v) => {
                      const nextKind = v as GatewayRouteSourceKind
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        if (nextKind === "provider") {
                          next[idx] = {
                            ...next[idx],
                            source_kind: "provider",
                            source_channel_id: 0,
                            source_group_id: null,
                            source_group_name: "",
                            rate_convert_mode: "custom",
                            rate_convert_value:
                              next[idx].rate_convert_value ?? 1,
                          }
                        } else {
                          next[idx] = {
                            ...next[idx],
                            source_kind: "monitor",
                            gateway_provider_id: 0,
                            rate_convert_mode: "raw",
                          }
                        }
                        return next
                      })
                      if (nextKind === "provider") void onLoadProviderOptions()
                    }}
                  >
                    <SelectTrigger className="w-28">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="monitor">监控渠道</SelectItem>
                      <SelectItem value="provider">直连渠道</SelectItem>
                    </SelectContent>
                  </Select>
                </TableCell>
                <TableCell>
                  {kind === "provider" ? (
                    <Select
                      value={providerID ? String(providerID) : ""}
                      onValueChange={(v) => {
                        const id = Number(v)
                        const p = providerOptions.find((x) => x.id === id)
                        setRouteDrafts((prev) => {
                          const next = [...prev]
                          next[idx] = {
                            ...next[idx],
                            source_kind: "provider",
                            gateway_provider_id: id,
                            source_channel_id: 0,
                            rate_convert_mode: "custom",
                            rate_convert_value:
                              p?.default_billing_rate ?? 1,
                            upstream_protocol:
                              (p?.upstream_protocol as GatewayUpstreamProtocol) ||
                              next[idx].upstream_protocol ||
                              "auto",
                          }
                          return next
                        })
                      }}
                    >
                      <SelectTrigger className="min-w-36">
                        <SelectValue placeholder="选择直连渠道" />
                      </SelectTrigger>
                      <SelectContent>
                        {providerOptions.map((p) => (
                          <SelectItem key={p.id} value={String(p.id)}>
                            {p.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ) : (
                    <div className="flex items-center gap-1">
                    <Select
                      value={chId ? String(chId) : ""}
                      onValueChange={(v) => {
                        const id = Number(v)
                        void onLoadSourceGroups(id)
                        setRouteDrafts((prev) => {
                          const next = [...prev]
                          next[idx] = {
                            ...next[idx],
                            source_kind: "monitor",
                            source_channel_id: id,
                            gateway_provider_id: 0,
                            source_group_id: null,
                            source_group_name: "",
                          }
                          return next
                        })
                      }}
                    >
                      <SelectTrigger className="min-w-32">
                        <SelectValue placeholder="选择监控渠道" />
                      </SelectTrigger>
                      <SelectContent>
                        {channelList.map((ch) => (
                          <SelectItem key={ch.id} value={String(ch.id)}>
                            {ch.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                      {chId > 0 ? (
                        <Button asChild variant="ghost" size="icon-sm" className="text-muted-foreground">
                          <Link to={`/channels/${chId}`} aria-label="打开渠道详情" title={channelLinkTitle(channelList.find((ch) => ch.id === chId))}>
                            <ArrowUpRight className="size-4" />
                          </Link>
                        </Button>
                      ) : null}
                    </div>
                  )}
                </TableCell>
                <TableCell>
                  {kind === "provider" ? (
                    <span className="text-xs text-muted-foreground">—</span>
                  ) : (
                  <Select
                    value={sourceGroupSelectValue(r)}
                    onValueChange={(value) => {
                      if (value === "none") {
                        setRouteDrafts((prev) => {
                          const next = [...prev]
                          next[idx] = {
                            ...next[idx],
                            source_group_id: null,
                            source_group_name: "",
                          }
                          return next
                        })
                        return
                      }
                      const sg = sgs.find(
                        (g) => sourceGroupOptionValue(g) === value,
                      )
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          // sub2api 有 remote_group_id，newapi 常仅有名称；两者都要落库名称便于展示
                          source_group_id:
                            sg?.remote_group_id != null
                              ? sg.remote_group_id
                              : null,
                          source_group_name: (sg?.model_name ?? "").trim(),
                        }
                        return next
                      })
                    }}
                  >
                    <SelectTrigger className="min-w-36">
                      {(() => {
                        const selected = sgs.find(
                          (g) =>
                            sourceGroupOptionValue(g) ===
                            sourceGroupSelectValue(r),
                        )
                        if (selected) {
                          return (
                            <SelectValue>
                              {selected.model_name} ·{" "}
                              {formatRatio(selected.ratio)}
                            </SelectValue>
                          )
                        }
                        return <SelectValue placeholder="源分组" />
                      })()}
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="none">不绑定分组</SelectItem>
                      {sgs.map((g) => (
                        <SelectItem
                          key={sourceGroupOptionValue(g)}
                          value={sourceGroupOptionValue(g)}
                        >
                          <span className="flex flex-col items-start">
                            <span>
                              {g.model_name} · {formatRatio(g.ratio)}
                            </span>
                            {g.description ? (
                              <span className="max-w-96 whitespace-normal break-words text-xs text-muted-foreground">
                                {g.description}
                              </span>
                            ) : null}
                          </span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  )}
                </TableCell>
                <TableCell>
                  <Select
                    value={(r.upstream_protocol as string) || "auto"}
                    onValueChange={(v) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          upstream_protocol: v as GatewayUpstreamProtocol,
                        }
                        return next
                      })
                    }}
                  >
                    <SelectTrigger className="w-36">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent className="min-w-[14rem]">
                      <SelectItem value="auto" description="入站协议 + 模型启发">
                        自动
                      </SelectItem>
                      <SelectItem
                        value="openai_chat"
                        description="/v1/chat/completions"
                      >
                        OpenAI Chat
                      </SelectItem>
                      <SelectItem
                        value="openai_responses"
                        description="/v1/responses"
                      >
                        OpenAI Responses
                      </SelectItem>
                      <SelectItem value="anthropic" description="/v1/messages">
                        Anthropic
                      </SelectItem>
                      <SelectItem value="openai" description="兼容，等同 Chat">
                        openai
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </TableCell>
                <TableCell>
                  <RouteUserAgentSelect
                    mode={uaMode}
                    custom={r.user_agent_custom ?? ""}
                    onModeChange={(mode) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          user_agent_mode: mode,
                          // 切走自定义时保留草稿，避免来回切换丢内容；保存时仍按 mode 清空
                          user_agent_custom: next[idx].user_agent_custom ?? "",
                        }
                        return next
                      })
                    }}
                    onCustomChange={(value) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          user_agent_custom: value,
                        }
                        return next
                      })
                    }}
                  />
                </TableCell>
                <TableCell>
                  <Input
                    className="w-16"
                    type="number"
                    value={r.weight ?? 1}
                    onChange={(e) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          weight: Number(e.target.value) || 1,
                        }
                        return next
                      })
                    }}
                  />
                </TableCell>
                <TableCell>
                  <Select
                    value={(r.rate_convert_mode as string) || "raw"}
                    onValueChange={(v) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          rate_convert_mode: v as GatewayRateConvertMode,
                        }
                        return next
                      })
                    }}
                  >
                    <SelectTrigger className="w-28">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="raw">原值</SelectItem>
                      <SelectItem value="multiply_100">x100</SelectItem>
                      <SelectItem value="divide_100">/100</SelectItem>
                      <SelectItem value="custom">自定义</SelectItem>
                    </SelectContent>
                  </Select>
                </TableCell>
                <TableCell>
                  <Input
                    className="w-32"
                    type="number"
                    step="0.01"
                    title="账号计费倍率（原值显示源分组倍率）"
                    value={
                      (r.rate_convert_mode as string) === "custom"
                        ? String(r.rate_convert_value ?? 0)
                        : formatRate(calculatedRate)
                    }
                    disabled={(r.rate_convert_mode as string) !== "custom"}
                    onChange={(e) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = {
                          ...next[idx],
                          rate_convert_value: Number(e.target.value || 0),
                        }
                        return next
                      })
                    }}
                  />
                </TableCell>
                <TableCell>
                  <Switch
                    checked={r.enabled !== false}
                    onCheckedChange={(v) => {
                      setRouteDrafts((prev) => {
                        const next = [...prev]
                        next[idx] = { ...next[idx], enabled: v }
                        return next
                      })
                    }}
                  />
                </TableCell>

                <TableCell className="text-xs max-w-36">
                  <div className="truncate">
                    {kind === "provider" ? (
                      provider ? (
                        <span title={provider.base_url}>
                          {provider.name}
                          {provider.api_key_hint
                            ? ` · ${provider.api_key_hint}`
                            : ""}
                        </span>
                      ) : (
                        <span className="text-muted-foreground">
                          未选直连渠道
                        </span>
                      )
                    ) : (
                      r.source_api_key_name || (
                        <span className="text-muted-foreground">未确保</span>
                      )
                    )}
                  </div>
                  {(hasRoutePauseError(r) || hasRouteCooldown(cooldown)) && (
                    <div className="mt-1 flex flex-wrap items-center gap-1">
                      {routeCooldownLabels(cooldown).map((b) => (
                        <Badge
                          key={b.label}
                          variant="destructive"
                          title={b.title}
                          className="whitespace-pre-line"
                        >
                          {b.label}
                        </Badge>
                      ))}
                      {!hasRoutePauseError(r) ? null : isRouteTempPaused(r.temp_unschedulable_until) ? (
                        <Badge variant="destructive" title={
                          r.temp_unschedulable_until
                            ? `冷却至 ${new Date(r.temp_unschedulable_until).toLocaleString("zh-CN")}`
                            : undefined
                        }>
                          暂停中
                          {r.temp_unschedulable_until
                            ? ` · ${new Date(r.temp_unschedulable_until).toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit" })}`
                            : ""}
                        </Badge>
                      ) : (
                        <Badge variant="secondary">已恢复</Badge>
                      )}
                      {hasRoutePauseError(r) ? (
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-6 px-1.5 text-xs"
                          onClick={() => onShowPauseError(r)}
                        >
                          错误
                        </Button>
                      ) : null}
                      {r.id && onReleaseCooldown &&
                      (isRouteTempPaused(r.temp_unschedulable_until) || hasRouteCooldown(cooldown)) ? (
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-6 px-1.5 text-xs"
                          disabled={releasingRouteID != null}
                          title="先用真实请求测试该路由，成功后解除暂停 / 密钥冷却 / 模型冷却并恢复调度；失败则保留冷却并显示原因"
                          onClick={() => void onReleaseCooldown(r.id)}
                        >
                          {releasingRouteID === r.id ? (
                            <Loader2 className="mr-1 size-3 animate-spin" />
                          ) : null}
                          解除冷却并测试
                        </Button>
                      ) : null}
                      {r.id && hasRoutePauseError(r) ? (
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-6 px-1.5 text-xs"
                          onClick={() => void onClearRoutePause(r.id)}
                        >
                          清除
                        </Button>
                      ) : null}
                    </div>
                  )}
                </TableCell>
                <TableCell className="text-right">
                  <Button
                    size="icon"
                    variant="ghost"
                    className="size-8 text-muted-foreground hover:text-destructive"
                    title="删除路由（保存后生效）"
                    onClick={() =>
                      setRouteDrafts((prev) => prev.filter((_, i) => i !== idx))
                    }
                  >
                    <Trash2 className="size-3.5" />
                  </Button>
                </TableCell>
              </TableRow>
            )
          })}
          {routeDrafts.length === 0 && (
            <TableRow>
              <TableCell colSpan={13} className="py-10 text-center">
                <p className="text-sm text-foreground">还没有路由</p>
                <p className="mt-1 text-xs text-muted-foreground">
                  用「快速配置」勾选渠道分组，一键完成路由、上游密钥和模型同步
                </p>
                {onQuickSetup ? (
                  <Button size="sm" className="mt-3" onClick={onQuickSetup}>
                    <Zap className="size-3.5" /> 快速配置
                  </Button>
                ) : null}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
    </div>
  </CardContent>
</Card>

    </div>
  )
}
