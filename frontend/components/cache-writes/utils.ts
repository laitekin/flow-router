// 大缓存写页面的纯函数，不依赖 React，用 node --test 覆盖

export type Verdict = "switch" | "maybe" | "changed" | "shrunk" | "expired" | "new"
export type Status = "pending" | "skipped" | "crediting" | "credited" | "ignored"

export interface CacheWrite {
  id: number
  usage_id: number
  group_name: string
  user_id: number
  user_email: string
  model: string
  occurred_at: string
  write_tokens: number
  read_tokens: number
  previous_tokens: number
  gap_seconds: number
  lost_tokens: number
  charged: number
  suggested: number
  subscription: boolean
  verdict: Verdict
  status: Status
  credited: number
  error?: string
  handled_at?: string
}

export interface CacheWriteSettings { groups: number[]; min_tokens: number; scanned_at?: string; error?: string }
export interface CacheWriteList { items: CacheWrite[]; settings: CacheWriteSettings | null }

export const VERDICT_LABEL: Record<Verdict, string> = {
  switch: "换号池", maybe: "可能换号池", changed: "内容变了", shrunk: "上下文变短", expired: "缓存过期", new: "首次写入",
}

/** token 数写成「万」，看着直观 */
export function tokens(n: number): string {
  if (n < 1000) return String(n)
  const wan = n / 10_000
  return `${wan >= 100 ? Math.round(wan) : Number(wan.toFixed(1))} 万`
}

export function gap(seconds: number): string {
  if (seconds < 60) return `${seconds} 秒`
  if (seconds < 3600) return `${Math.round(seconds / 60)} 分钟`
  if (seconds < 86_400) return `${Number((seconds / 3600).toFixed(1))} 小时`
  return `${Math.round(seconds / 86_400)} 天`
}

/** 用一句话说清楚为什么这么判断 */
export function explain(e: CacheWrite): string {
  const before = `${gap(e.gap_seconds)}前缓存里还有 ${tokens(e.previous_tokens)}`
  switch (e.verdict) {
    case "switch": return `${before}，这次一点没读到，重写了 ${tokens(e.write_tokens)}`
    case "maybe": return `${before}，这次没读到；会话编号也变了，补之前最好看一眼`
    case "changed": return `开头 ${tokens(e.read_tokens)}还读得到，说明号池没换，是请求内容或设置变了`
    case "shrunk": return `上下文从 ${tokens(e.previous_tokens)}变短了，是压缩了对话或另起了一段`
    case "expired": return `隔了 ${gap(e.gap_seconds)}才接着用，缓存自然过期`
    case "new": return "之前没有可以接着用的缓存，第一次写入本来就要付钱"
  }
}

export interface UserGroup { user_id: number; email: string; items: CacheWrite[]; total: number }

/** 待处理的按用户归到一起，欠得多的排前面 */
export function byUser(items: CacheWrite[]): UserGroup[] {
  const groups = new Map<number, UserGroup>()
  for (const item of items) {
    const g = groups.get(item.user_id) ?? { user_id: item.user_id, email: item.user_email || `用户 ${item.user_id}`, items: [], total: 0 }
    g.items.push(item)
    g.total += amountOf(item)
    groups.set(item.user_id, g)
  }
  return [...groups.values()].sort((a, b) => b.total - a.total)
}

/** 该补多少：上次没得到回音的，只能按当时的金额重试 */
export const amountOf = (e: CacheWrite) => (e.status === "crediting" ? e.credited : e.suggested)
