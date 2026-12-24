import { DEFAULT_USAGE_RANGE, USAGE_RANGE_PRESETS, usageRangeFor, type UsageRangePreset } from "./usage-time.ts"

/** 使用记录的全部筛选条件。range 为空表示手动选的起止时间。 */
export interface UsageFilters {
  groupID: string
  keyID: string
  model: string
  requestID: string
  success: string
  range: UsageRangePreset | ""
  from: string
  to: string
  page: number
  pageSize: number
}

export const USAGE_PAGE_SIZES = [20, 50, 100, 200]
const DEFAULT_PAGE_SIZE = 50

function positiveInt(raw: string | null, fallback: number) {
  const value = Number(raw)
  return Number.isInteger(value) && value > 0 ? value : fallback
}

/**
 * 从网址还原筛选条件，缺省项用默认值。
 * 快捷范围只存名字（如 24h），打开时按当时的时间重算；手动时间存具体起止，
 * 格式是 datetime-local 的本地时间，调度图的跳转链接也是这样传的。
 */
export function parseUsageFilters(params: URLSearchParams, now = new Date()): UsageFilters {
  const pageSize = positiveInt(params.get("usage_size"), DEFAULT_PAGE_SIZE)
  const from = params.get("usage_from") ?? ""
  const to = params.get("usage_to") ?? ""
  const custom = from !== "" || to !== ""
  // 旧链接用空的 usage_from / usage_to 表示不限时间
  const unlimited = !custom && (params.has("usage_from") || params.has("usage_to"))
  const preset = USAGE_RANGE_PRESETS.find((item) => item.id === params.get("usage_range"))?.id
  const range = custom ? "" : (preset ?? (unlimited ? "all" : DEFAULT_USAGE_RANGE))
  return {
    groupID: params.get("usage_group") || "all",
    keyID: params.get("usage_key") || "all",
    model: params.get("usage_model") || "all",
    requestID: params.get("usage_request") ?? "",
    success: params.get("usage_result") || "all",
    range,
    ...(range === "" ? { from, to } : usageRangeFor(range, now)),
    page: positiveInt(params.get("usage_page"), 1),
    pageSize: USAGE_PAGE_SIZES.includes(pageSize) ? pageSize : DEFAULT_PAGE_SIZE,
  }
}

/** 只写入和默认值不同的条件，保持网址简短。 */
export function serializeUsageFilters(filters: UsageFilters): URLSearchParams {
  const params = new URLSearchParams()
  const set = (key: string, value: string, fallback = "all") => {
    if (value && value !== fallback) params.set(key, value)
  }
  set("usage_group", filters.groupID)
  set("usage_key", filters.keyID)
  set("usage_model", filters.model)
  set("usage_request", filters.requestID.trim())
  set("usage_result", filters.success)
  if (filters.range) set("usage_range", filters.range, DEFAULT_USAGE_RANGE)
  else if (filters.from || filters.to) {
    set("usage_from", filters.from)
    set("usage_to", filters.to)
  } else params.set("usage_range", "all")
  set("usage_page", String(filters.page), "1")
  set("usage_size", String(filters.pageSize), String(DEFAULT_PAGE_SIZE))
  return params
}
