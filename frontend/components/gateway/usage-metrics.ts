import type { GatewayUsageLog } from "@/lib/api-types"

type TokenCounts = Pick<GatewayUsageLog, "input_tokens" | "cache_read_tokens" | "cache_creation_tokens">

/** 缓存命中率 = 缓存读取 / 全部输入（未缓存 + 读 + 写）。没有输入（如失败请求）时为 null，和真正的 0% 区分开。 */
export function cacheHitRate(u: TokenCounts): number | null {
  const prompt = (u.input_tokens || 0) + (u.cache_read_tokens || 0) + (u.cache_creation_tokens || 0)
  if (prompt <= 0) return null
  return (u.cache_read_tokens || 0) / prompt
}

/** 缓存写入按保留时长拆开：Claude 的 1 小时缓存比 5 分钟的贵。上游没说明时为空。 */
export function cacheLifetimes(u: Pick<GatewayUsageLog, "cache_creation_5m_tokens" | "cache_creation_1h_tokens">): ["5m" | "1h", number][] {
  const parts: ["5m" | "1h", number][] = [["5m", u.cache_creation_5m_tokens ?? 0], ["1h", u.cache_creation_1h_tokens ?? 0]]
  return parts.filter(([, tokens]) => tokens > 0)
}

/** 由费用反推的每百万 Token 单价；没有用量或费用时为 null。 */
export function pricePerMillion(cost: number, tokens: number): string | null {
  if (!(cost > 0) || !(tokens > 0)) return null
  return `$${Number(((cost / tokens) * 1e6).toFixed(4))}`
}

/** 名称和 sub2api 一致。 */
export function tierLabel(tier?: string | null): string {
  const value = tier?.trim().toLowerCase()
  if (!value || value === "default" || value === "standard") return "Standard"
  if (value === "priority" || value === "fast") return "Fast"
  return value.charAt(0).toUpperCase() + value.slice(1)
}

/** 不能把 99.96% 显示成 100%，否则会误以为全部命中。 */
export function formatHitRate(rate: number | null): string {
  if (rate == null) return "—"
  if (rate <= 0) return "0%"
  if (rate >= 1) return "100%"
  return `${Math.min(99.9, Math.max(0.1, rate * 100)).toFixed(1)}%`
}

export function shortRequestID(id: string): string {
  return id.length > 14 ? `${id.slice(0, 6)}…${id.slice(-4)}` : id
}

/** 以 = + - @ 开头的文本会被表格软件当公式执行，前面补单引号。 */
function csvCell(value: string | number | null | undefined): string {
  if (value == null) return ""
  if (typeof value === "number") return Number.isFinite(value) ? String(value) : ""
  const text = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text
}

const CSV_COLUMNS: [string, (u: GatewayUsageLog) => string | number | null | undefined][] = [
  ["时间", (u) => u.created_at],
  ["Request ID", (u) => u.request_id],
  ["尝试", (u) => u.attempt || 1],
  ["成功", (u) => (u.success ? "是" : "否")],
  ["状态码", (u) => u.status_code],
  ["网关组", (u) => u.gateway_group_name],
  ["API 密钥", (u) => u.gateway_key_name],
  ["账户", (u) => u.provider_name || u.channel_name],
  ["请求模型", (u) => u.requested_model],
  ["上游模型", (u) => u.upstream_model],
  ["推理强度", (u) => u.reasoning_effort],
  ["服务档位", (u) => tierLabel(u.service_tier)],
  ["输入 Token", (u) => u.input_tokens],
  ["输出 Token", (u) => u.output_tokens],
  ["缓存读取", (u) => u.cache_read_tokens],
  ["缓存写入", (u) => u.cache_creation_tokens],
  ["缓存写入 5m", (u) => u.cache_creation_5m_tokens],
  ["缓存写入 1h", (u) => u.cache_creation_1h_tokens],
  ["推理 Token", (u) => u.reasoning_tokens],
  ["缓存命中率", (u) => formatHitRate(cacheHitRate(u)).replace("—", "")],
  ["标准费用", (u) => u.total_cost],
  ["实收费用", (u) => u.actual_cost],
  ["上游真实倍率", (u) => u.source_ratio],
  ["首字 ms", (u) => u.first_token_ms],
  ["总耗时 ms", (u) => u.duration_ms],
  ["错误", (u) => u.error_message],
]

export function usageToCSV(rows: GatewayUsageLog[]): string {
  return [
    CSV_COLUMNS.map(([label]) => label).join(","),
    ...rows.map((row) => CSV_COLUMNS.map(([, read]) => csvCell(read(row))).join(",")),
  ].join("\r\n")
}
