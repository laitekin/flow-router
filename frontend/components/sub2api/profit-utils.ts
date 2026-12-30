import type { Sub2APICostSettings, Sub2APICostSource, Sub2APIMargin, Sub2APIProfitLine, Sub2APIProfitModel } from "@/lib/api-types"

export const profitOf = (line: Sub2APIProfitLine) => line.revenue - line.unknown - line.cost

/** 毛利率只看知道成本的那部分收入；没有收入时没有意义。 */
export function marginOf(line: Sub2APIProfitLine): number | null {
  const known = line.revenue - line.unknown
  return known > 0 ? profitOf(line) / known : null
}

export const tokensOf = (line: Sub2APIProfitLine) => line.input_tokens + line.output_tokens + line.cache_read_tokens + line.cache_creation_tokens

export const share = (part: number, whole: number): number | null => (whole > 0 ? part / whole : null)

/** 缓存读取占全部输入的比例。 */
export const hitRate = (line: Sub2APIProfitLine) => share(line.cache_read_tokens, line.input_tokens + line.cache_read_tokens + line.cache_creation_tokens)

/** 金额小到显示成 ±0.00 时当作不赚不亏，免得一堆零头标红。 */
export const lostMoney = (line: Sub2APIProfitLine) => profitOf(line) <= -0.005

export const losesNow = (now: Sub2APIMargin | null) => now != null && now.low < -0.0005

export const isLosing = (row: Sub2APIProfitModel) => lostMoney(row) || losesNow(row.now)

export function yuan(value: number): string {
  const text = Math.abs(value).toFixed(2)
  return `${value < 0 && text !== "0.00" ? "−" : ""}¥${text}`
}

const percentText = (value: number) => {
  const n = Math.round(value * 100)
  return n < 0 ? `−${-n}` : String(n)
}

export const percent = (value: number) => `${percentText(value)}%`

export function marginRange(now: Sub2APIMargin): string {
  const low = percentText(now.low)
  const high = percentText(now.high)
  return low === high ? `${low}%` : `${low}% ~ ${high}%`
}

/** 下拉框里的值；分组名里可能有任何字符，用序号代替。 */
export function sourceValue(source: Sub2APICostSource | undefined, settings: Sub2APICostSettings): string {
  if (!source) return "none"
  if (source.kind === "gateway") return `key:${source.gateway_key_id}`
  if (source.kind === "rate") return "rate"
  const index = settings.upstreams.findIndex((u) => u.channel_id === source.channel_id && u.group === source.source_group)
  return index < 0 ? "missing" : `up:${index}`
}

export function parseSource(value: string, accountID: number, settings: Sub2APICostSettings): Sub2APICostSource | undefined {
  if (value === "rate") return { account_id: accountID, kind: "rate", rate: 1 }
  const [kind, id] = value.split(":")
  if (kind === "key") return { account_id: accountID, kind: "gateway", gateway_key_id: Number(id) }
  const upstream = kind === "up" ? settings.upstreams[Number(id)] : undefined
  return upstream && { account_id: accountID, kind: "upstream", channel_id: upstream.channel_id, source_group: upstream.group }
}
