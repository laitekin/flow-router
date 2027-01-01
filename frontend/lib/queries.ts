"use client"

import type { Incident } from "@/components/netq/utils"
import { useEffect, useMemo, useState } from "react"
import { useBusy } from "@/lib/activity"
import { apiFetch } from "@/lib/api"
import { recall, remember, sameResource } from "@/lib/query-cache"
import { useRefreshTick } from "@/lib/refresh-context"
import { buildChannelRouteRefs, type ChannelRouteRef } from "@/components/monitor/channel-list-utils"
import type {
  AppVersion,
  BalanceAlertStatus,
  BalanceSnapshot,
  BalanceTrendPoint,
  CacheWriteSummary,
  CaptchaConfig,
  Channel,
  ChannelPage,
  CostTrendPoint,
  DashboardSummary,
  GatewayDispatchStats,
  GatewayDispatchErrors,
  GatewayDispatchFlow,
  GatewayDispatchTrends,
  GatewayDispatchWindow,
  GatewayGroup,
  GatewayPlugin,
  GatewayProviderOption,
  GatewayRoute,
  GatewayUsagePage,
  GatewayUsageStats,
  GatewayUsageSummary,
  NotificationChannel,
  NotificationLogPage,
  RateChangeLogPage,
  RateSnapshot,
  SystemConfigResponse,
  UpstreamAnnouncementPage,
} from "@/lib/api-types"

export interface QueryState<T> {
  data: T | null
  loading: boolean
  /** 正在取新参数的数据，眼下显示的还是上一份 */
  stale: boolean
  /** 眼下这份是什么时候读到的；用的是上次的内容时为空 */
  updatedAt: number | null
  error: string | null
  refetch: () => void
  setData: (data: T) => void
}

/**
 * In-flight 请求去重：同一个 URL 在同一个 tick 内只发一次，所有 useApi 共享 Promise。
 *
 * 为什么需要：useDashboardSummary() 在 5 个组件里都被调用，没去重的话每次 mount /
 * refresh 都会发 5 个相同请求。开发环境叠加 StrictMode 翻倍后会更夸张。
 */
const inflight = new Map<string, Promise<unknown>>()

/** Cache 已完成的响应一小段时间，便于同一帧内挂载的多个组件共享结果（即使第一次的 Promise 已经 resolve）。 */
interface CacheEntry {
  data: unknown
  expiresAt: number
}
const cache = new Map<string, CacheEntry>()
const CACHE_TTL_MS = 800

function cacheKey(path: string, tick: number, bump: number) {
  return `${path}#${tick}#${bump}`
}

function fetchShared<T>(path: string, key: string): Promise<T> {
  const now = Date.now()

  const cached = cache.get(key)
  if (cached && cached.expiresAt > now) {
    return Promise.resolve(cached.data as T)
  }

  const existing = inflight.get(key) as Promise<T> | undefined
  if (existing) return existing

  const p = apiFetch<T>(path)
    .then((d) => {
      cache.set(key, { data: d, expiresAt: Date.now() + CACHE_TTL_MS })
      return d
    })
    .finally(() => {
      // 让下一帧（refresh tick++）拉到新的数据，不要永远 hold 住旧 promise
      inflight.delete(key)
    })
  inflight.set(key, p)
  return p
}

/**
 * useApi 通用数据获取 hook（stale-while-revalidate）。
 * - 首次加载：loading = true，组件显示加载占位
 * - 后续刷新（refresh tick / refetch）：旧 data 继续展示，后台静默拉新
 * - 同一个接口换参数：旧 data 先留着，stale = true；换成另一个对象（路径不同）就不留
 * - remembered 的接口：再次进入页面时先给上次的内容。会带出表单的接口不要用
 * - 同 URL + 同 tick 的并发调用共享一次请求
 */
function useApi<T>(path: string | null, { watchRefresh = true, remembered = false } = {}): QueryState<T> {
  const [entry, setEntry] = useState<{ path: string; data: T; at: number } | null>(null)
  const [settled, setSettled] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [bump, setBump] = useState(0)
  const refreshTick = useRefreshTick()
  const globalTick = watchRefresh ? refreshTick : 0

  useEffect(() => {
    if (path === null) return
    let cancelled = false
    setError(null)
    fetchShared<T>(path, cacheKey(path, globalTick, bump))
      .then((d) => {
        if (remembered) remember(path, d)
        if (!cancelled) setEntry({ path, data: d, at: Date.now() })
      })
      .catch((e: Error) => {
        if (!cancelled) setError(e.message)
      })
      .finally(() => {
        if (!cancelled) setSettled(path)
      })
    return () => {
      cancelled = true
    }
  }, [path, bump, globalTick, remembered])

  const fresh = path === null || entry?.path === path
  const known = fresh || !remembered ? undefined : recall<T>(path)
  const kept = entry && (fresh || sameResource(entry.path, path)) ? entry.data : null
  const data = known ?? kept
  const pending = path !== null && settled !== path
  useBusy(pending)

  return {
    data,
    loading: pending && data === null,
    updatedAt: fresh ? entry?.at ?? null : null,
    stale: !fresh && known === undefined && data !== null,
    error,
    refetch: () => setBump((b) => b + 1),
    setData: (nextData) => {
      if (path === null) return
      if (remembered) remember(path, nextData)
      setEntry({ path, data: nextData, at: Date.now() })
    },
  }
}

const REMEMBERED = { remembered: true }

export function useDashboardSummary() {
  return useApi<DashboardSummary>("/dashboard/summary", REMEMBERED)
}

/** 本地自然日起止（RFC3339），用于网关用量「今日」统计 */
function localDayRangeISO(day = new Date()): { from: string; to: string } {
  const start = new Date(day.getFullYear(), day.getMonth(), day.getDate(), 0, 0, 0, 0)
  const end = new Date(day.getFullYear(), day.getMonth(), day.getDate(), 23, 59, 59, 999)
  return { from: start.toISOString(), to: end.toISOString() }
}

/** 网关使用记录聚合统计（默认今日本地时区） */
export function useGatewayUsageStatsToday() {
  const { from, to } = localDayRangeISO()
  const qs = new URLSearchParams({ from, to })
  return useApi<GatewayUsageStats>(`/gateway/usage/stats?${qs}`, REMEMBERED)
}

export function useGatewayDispatchStats(window: GatewayDispatchWindow) {
  return useApi<GatewayDispatchStats>(`/gateway/dispatch/stats?window=${window}`, REMEMBERED)
}

export function useGatewayDispatchTrends(from?: string, to?: string, bucket = "5m") {
  const qs = new URLSearchParams({ bucket })
  if (from) qs.set("from", from)
  if (to) qs.set("to", to)
  return useApi<GatewayDispatchTrends>(`/gateway/dispatch/trends?${qs}`, REMEMBERED)
}

export function useGatewayDispatchErrors(from?: string, to?: string) {
  const qs = new URLSearchParams()
  if (from) qs.set("from", from)
  if (to) qs.set("to", to)
  const suffix = qs.toString()
  return useApi<GatewayDispatchErrors>(`/gateway/dispatch/errors${suffix ? `?${suffix}` : ""}`, REMEMBERED)
}

export function useGatewayDispatchFlow(from?: string, to?: string, group?: number) {
  const params = new URLSearchParams()
  if (from) params.set("from", from)
  if (to) params.set("to", to)
  if (group) params.set("group", String(group))
  const suffix = params.toString()
  return useApi<GatewayDispatchFlow>(`/gateway/dispatch/flow${suffix ? `?${suffix}` : ""}`, REMEMBERED)
}


export function useAppVersion() {
  return useApi<AppVersion>("/version", { watchRefresh: false, remembered: true })
}

export function useBalanceTrend(days = 7) {
  return useApi<BalanceTrendPoint[]>(`/dashboard/balance-trend?days=${days}`, REMEMBERED)
}

export function useCostTrend(days = 7) {
  return useApi<CostTrendPoint[]>(`/dashboard/cost-trend?days=${days}`, REMEMBERED)
}

/** 余额分级提醒状态（监控渠道 + 直连渠道） */
export function useBalanceAlerts() {
  return useApi<{ items: BalanceAlertStatus[] }>("/balance-alerts", REMEMBERED)
}

export function useCacheWriteSummary() {
  return useApi<CacheWriteSummary>("/sub2api/cache-writes/summary", REMEMBERED)
}

/** 使用记录里最近的几条，条件和使用记录页一样 */
export function useUsagePreview(f: { result: string; group: number | null; from: string; to: string; size: number }) {
  const qs = new URLSearchParams({ result: f.result, from: f.from, to: f.to, page: "1", page_size: String(f.size) })
  if (f.group) qs.set("group_id", String(f.group))
  return useApi<GatewayUsagePage>(`/gateway/usage?${qs}`, REMEMBERED)
}

/** 线路质量的几个接口，跟着全局刷新 */
export function useNetq<T>(path: string) {
  return useApi<T>(`/netq/${path}`, REMEMBERED)
}

/** 还没恢复的线路劣化 */
export function useOpenIncidents() {
  return useNetq<Incident[]>("incidents?open=1")
}

export function useChannels() {
  return useApi<Channel[]>("/channels", REMEMBERED)
}

export function useChannelsPage(page = 1, pageSize = 9) {
  return useApi<ChannelPage>(`/channels?page=${page}&page_size=${pageSize}`)
}

export function useChannelRates(channelID: number | null, onlyWithKeys = false, watchRefresh = true) {
  const path =
    channelID == null
      ? null
      : onlyWithKeys
        ? `/channels/${channelID}/rates?only_with_keys=1`
        : `/channels/${channelID}/rates`
  return useApi<RateSnapshot[]>(path, { watchRefresh })
}

// useMultiChannelRates 把多个上游渠道的倍率分组拉回来合并去重，
// 供订阅规则"多选渠道 + 指定分组"场景使用。复用 fetchShared 缓存，
// 单渠道请求仍与 useChannelRates 共享，不会重复打接口。
export function useMultiChannelRates(channelIDs: number[]) {
  const [data, setData] = useState<RateSnapshot[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [bump, setBump] = useState(0)
  const refreshTick = useRefreshTick()
  const key = channelIDs.slice().sort((a, b) => a - b).join(",")

  useEffect(() => {
    if (channelIDs.length === 0) {
      setData(null)
      setLoading(false)
      return
    }
    let cancelled = false
    setLoading(true)
    Promise.all(
      channelIDs.map((id) =>
        fetchShared<RateSnapshot[]>(
          `/channels/${id}/rates`,
          cacheKey(`/channels/${id}/rates`, refreshTick, bump),
        ),
      ),
    )
      .then((results) => {
        if (cancelled) return
        setData(results.flat())
      })
      .catch(() => {
        if (!cancelled) setData(null)
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
    // channelIDs 是数组引用，用排序后的 key 字符串做依赖避免每次渲染都触发
  }, [key, refreshTick, bump])

  return { data, loading, refetch: () => setBump((b) => b + 1) }
}

export function useRateChanges(page = 1, pageSize = 20, channelID?: number) {
  const q = new URLSearchParams()
  q.set("page", String(page))
  q.set("page_size", String(pageSize))
  if (channelID != null) q.set("channel_id", String(channelID))
  return useApi<RateChangeLogPage>(`/rate-changes?${q.toString()}`, REMEMBERED)
}

export function useNotificationChannels() {
  return useApi<NotificationChannel[]>("/notifications/channels")
}

export function useNotificationLogs(page = 1, pageSize = 20) {
  return useApi<NotificationLogPage>(
    `/notifications/logs?page=${page}&page_size=${pageSize}`,
    REMEMBERED,
  )
}

export function useAnnouncements(page = 1, pageSize = 20) {
  return useApi<UpstreamAnnouncementPage>(
    `/announcements?page=${page}&page_size=${pageSize}`,
    REMEMBERED,
  )
}

export function useCaptchaConfigs(enabled = true) {
  return useApi<CaptchaConfig[]>(enabled ? "/captcha-configs" : null)
}

export function useSystemConfig() {
  return useApi<SystemConfigResponse>("/settings/config")
}

/** 余额采样默认 15 分钟一次，700 个点约覆盖 7 天。 */
export function useChannelBalanceHistory(channelID: number, limit = 700) {
  return useApi<BalanceSnapshot[]>(`/channels/${channelID}/balance-history?limit=${limit}`, REMEMBERED)
}

export function useGatewayGroups(enabled = true) {
  return useApi<{ items: GatewayGroup[] | null }>(enabled ? "/gateway/groups" : null)
}

export function useGatewayPlugins() {
  return useApi<{ items: GatewayPlugin[] }>("/gateway/plugins")
}

export function useGatewayProviderOptions() {
  return useApi<{ items: GatewayProviderOption[] }>("/gateway/providers/options")
}

export function useGatewayUsageSummary() {
  return useApi<GatewayUsageSummary>("/gateway/stats/summary?window=24h", REMEMBERED)
}

/**
 * 反查每个监控渠道被哪些网关路由引用。后端没有聚合接口，只能逐组拉路由，
 * 而路由配置很少变化，所以每 4 个刷新周期（约 2 分钟）才重拉一次。
 */
export function useChannelRouteRefs() {
  const [refs, setRefs] = useState<Map<number, ChannelRouteRef[]> | null>(null)
  const [error, setError] = useState<string | null>(null)
  const tick = Math.floor(useRefreshTick() / 4)

  useEffect(() => {
    let cancelled = false
    const load = async () => {
      // 注意：这两个接口返回 { items }，apiFetch 只解包 { data }
      const { items } = await fetchShared<{ items: GatewayGroup[] | null }>("/gateway/groups", cacheKey("refs:/gateway/groups", tick, 0))
      const entries = await Promise.all(
        (items ?? []).map(async (group) => {
          const path = `/gateway/groups/${group.id}/routes`
          const res = await fetchShared<{ items: GatewayRoute[] | null }>(path, cacheKey(`refs:${path}`, tick, 0))
          return { group, routes: res.items ?? [] }
        }),
      )
      if (cancelled) return
      setRefs(buildChannelRouteRefs(entries))
      setError(null)
    }
    load().catch((e: Error) => {
      if (!cancelled) setError(e.message || "加载网关路由失败")
    })
    return () => {
      cancelled = true
    }
  }, [tick])

  return { refs, error }
}

const EMPTY_REQUESTS: Record<number, number> = {}

/** 每个监控渠道近 7 天承接的请求数，用来判断「常用」。变化慢，只在进入页面时取一次。 */
export function useChannelRequests(): Record<number, number> {
  const { data } = useApi<GatewayUsageSummary>("/gateway/stats/summary?window=7d", { watchRefresh: false, remembered: true })
  return useMemo(
    () => (data?.channels ? Object.fromEntries(Object.entries(data.channels).map(([id, stat]) => [id, stat.requests])) : EMPTY_REQUESTS),
    [data],
  )
}
