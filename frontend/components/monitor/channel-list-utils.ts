import type { BalanceAlertStatus, BalanceSnapshot, Channel, GatewayGroup, GatewayRoute } from "@/lib/api-types"

export type ChannelStatus = "healthy" | "low" | "failed" | "idle"
export type StatusFilter = "all" | "attention" | "healthy" | "paused"
export type ChannelSort = "usage_desc" | "default" | "balance_asc" | "today_cost_desc" | "runway_asc" | "name_asc"
export type AlertIndex = Record<string, BalanceAlertStatus>

export const CHANNELS_VIEW_STORAGE_KEY = "flow-router:channels-view"

export function channelStatusOf(channel: Channel, alertLevel?: string): ChannelStatus {
  if (channel.last_error) return "failed"
  if (channel.last_balance == null) return "idle"
  if (channel.balance_threshold > 0 && channel.last_balance < channel.balance_threshold) return "low"
  if (alertLevel && alertLevel !== "ok") return "low"
  return "healthy"
}

function alertOf(channel: Channel, alerts: AlertIndex) {
  return alerts[`channel:${channel.id}`]
}

/** 需要人处理：登录失败或余额偏低。主动暂停的渠道不再提醒。 */
export function needsAttention(channel: Channel, alerts: AlertIndex): boolean {
  if (!channel.monitor_enabled) return false
  const status = channelStatusOf(channel, alertOf(channel, alerts)?.level)
  return status === "failed" || status === "low"
}

export function matchesStatus(channel: Channel, filter: StatusFilter, alerts: AlertIndex): boolean {
  if (filter === "all") return true
  if (filter === "paused") return !channel.monitor_enabled
  if (filter === "attention") return needsAttention(channel, alerts)
  return channel.monitor_enabled && channelStatusOf(channel, alertOf(channel, alerts)?.level) === "healthy"
}

export function countByStatus(channels: Channel[], alerts: AlertIndex): Record<StatusFilter, number> {
  const counts: Record<StatusFilter, number> = { all: 0, attention: 0, healthy: 0, paused: 0 }
  for (const channel of channels) {
    for (const key of Object.keys(counts) as StatusFilter[]) {
      if (matchesStatus(channel, key, alerts)) counts[key]++
    }
  }
  return counts
}

export interface ChannelFilterOptions {
  query: string
  status: StatusFilter
  type: "all" | Channel["type"]
  sort: ChannelSort
  /** 近 7 天请求数，仅 usage_desc 使用 */
  requests?: Record<number, number>
}

/** 空值无论升降序都沉底，免得「未采集」的渠道排在最前面。 */
function compareNullable(a: number | null | undefined, b: number | null | undefined, direction: 1 | -1) {
  if (a == null && b == null) return 0
  if (a == null) return 1
  if (b == null) return -1
  return (a - b) * direction
}

export function filterAndSortChannels(channels: Channel[], alerts: AlertIndex, options: ChannelFilterOptions): Channel[] {
  const query = options.query.trim().toLowerCase()
  const list = channels.filter((channel) => {
    if (options.type !== "all" && channel.type !== options.type) return false
    if (!matchesStatus(channel, options.status, alerts)) return false
    if (!query) return true
    return [channel.name, channel.site_url, channel.username, channel.last_error ?? ""].some((value) =>
      value.toLowerCase().includes(query),
    )
  })
  // 默认顺序沿用后端返回的顺序
  if (options.sort === "default") return list
  return list.sort((a, b) => {
    switch (options.sort) {
      // 没用过的都是 0，sort 是稳定的，所以它们保持手动顺序排在后面
      case "usage_desc":
        return (options.requests?.[b.id] ?? 0) - (options.requests?.[a.id] ?? 0)
      case "balance_asc":
        return compareNullable(a.last_balance, b.last_balance, 1)
      case "today_cost_desc":
        return compareNullable(a.today_cost, b.today_cost, -1)
      case "runway_asc":
        return compareNullable(alertOf(a, alerts)?.runway_hours, alertOf(b, alerts)?.runway_hours, 1)
      default:
        return a.name.localeCompare(b.name, "zh-CN")
    }
  })
}

export interface ChannelRouteRef {
  group: GatewayGroup
  route: GatewayRoute
}

/** 按监控渠道反查引用它的网关路由；直连渠道（gateway_provider_id > 0）不算。 */
export function buildChannelRouteRefs(
  entries: { group: GatewayGroup; routes: GatewayRoute[] }[],
): Map<number, ChannelRouteRef[]> {
  const refs = new Map<number, ChannelRouteRef[]>()
  for (const { group, routes } of entries) {
    for (const route of routes) {
      if (!route.source_channel_id || (route.gateway_provider_id ?? 0) > 0) continue
      const list = refs.get(route.source_channel_id) ?? []
      list.push({ group, route })
      refs.set(route.source_channel_id, list)
    }
  }
  return refs
}

export const CHANNEL_DETAIL_TABS = ["overview", "catalog", "keys", "billing", "config"] as const
export type ChannelDetailTab = (typeof CHANNEL_DETAIL_TABS)[number]

export function parseChannelDetailTab(raw: string | null | undefined): ChannelDetailTab {
  return CHANNEL_DETAIL_TABS.find((tab) => tab === raw) ?? "overview"
}

/** 后端按时间倒序返回；图表需要升序，并丢掉坏点。 */
export function normalizeBalanceHistory(items: BalanceSnapshot[]): { time: number; balance: number }[] {
  return items
    .map((item) => ({ time: new Date(item.sampled_at).getTime(), balance: item.balance }))
    .filter((point) => Number.isFinite(point.time) && Number.isFinite(point.balance))
    .sort((a, b) => a.time - b.time)
}

export const RUNWAY_SEGMENTS = 7

/** 可用时长换算成 7 格（一格一天）。不足一天但没耗尽时至少亮一格。 */
export function runwaySegments(hours: number | null | undefined): number {
  if (hours == null || !Number.isFinite(hours) || hours <= 0) return 0
  return Math.min(RUNWAY_SEGMENTS, Math.max(1, Math.floor(hours / 24)))
}

/** 站点地址只留主机名；解析不了就原样返回。 */
export function channelHost(siteURL: string): string {
  try {
    return new URL(siteURL).host
  } catch {
    return siteURL
  }
}

/** 渠道首字：英文取首字母，中文取首个汉字。 */
export function channelInitial(name: string): string {
  return ([...name.trim()][0] ?? "?").toUpperCase()
}
