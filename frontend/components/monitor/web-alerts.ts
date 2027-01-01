import type { BalanceAlertLevel, BalanceAlertStatus, CacheWriteSummary, Channel } from "@/lib/api-types"
import { money } from "../../lib/format.ts"
import { incidentFigures, type Incident } from "../netq/utils.ts"
import { channelStatusOf } from "./channel-list-utils.ts"

export const ALERTS_SEEN_STORAGE_KEY = "flow-router:alerts-seen"

/** 弹窗最多几条；再多就留两条最急的，其余合成一条汇总。 */
const MAX_POPUPS = 3
/** 恢复不到半小时又出现的算同一次，免得时好时坏的渠道反复弹。 */
const GRACE_MS = 30 * 60_000

const RANK: Record<BalanceAlertLevel, number> = { ok: 0, warn: 1, critical: 2, exhausted: 3 }
const LEVEL_TITLE: Record<BalanceAlertLevel, string> = { ok: "", warn: "余额偏低", critical: "余额紧急", exhausted: "余额已耗尽" }

export interface WebAlert {
  /** 对象 + 类别，同一个 id 同时只弹一条 */
  id: string
  /** 越大越急；关掉后只有变得更急才再弹 */
  rank: number
  title: string
  detail: string
  /** 这次告警从什么时候开始，没有就是不知道 */
  since?: number
  /** 站内地址以 / 开头，其余是外部链接 */
  action: { label: string; to: string }
}

/** 关掉过的告警：当时的急迫程度，以及最后一次看到它还在的时间。 */
export type SeenAlerts = Record<string, { rank: number; at: number }>

function balanceAlert(status: BalanceAlertStatus, balance: number | null | undefined, action: WebAlert["action"]): WebAlert {
  const since = Date.parse(status.level_since)
  return {
    id: `${status.subject_kind}:${status.subject_id}:balance`,
    rank: RANK[status.level],
    title: `${status.name} ${LEVEL_TITLE[status.level]}`,
    detail: [balance == null ? "" : `当前 ${money(balance)}`, status.level === "exhausted" ? "" : status.reason].filter(Boolean).join("，"),
    since: Number.isFinite(since) ? since : undefined,
    action,
  }
}

/** 现在需要提醒的事，最急的在前。暂停监控的渠道和已静默的余额提醒不算。 */
export function collectWebAlerts(channels: Channel[], statuses: BalanceAlertStatus[], now: number, cacheWrites?: CacheWriteSummary | null, lines?: Incident[] | null): WebAlert[] {
  const out: WebAlert[] = []
  if (cacheWrites && cacheWrites.count > 0) {
    out.push({
      // 编号里带上最新一笔：关掉之后又有新的，会再弹
      id: `cache-writes:${cacheWrites.latest_id}`,
      rank: RANK.exhausted,
      title: `${cacheWrites.count} 笔大缓存写待处理`,
      detail: `涉及 ${cacheWrites.users} 个用户，建议共补 ${money(cacheWrites.amount)}`,
      action: { label: "去处理", to: "/sub2api/cache-writes" },
    })
  }
  for (const line of lines ?? []) {
    out.push({
      id: `line:${line.id}`,
      rank: line.severity > 1 ? RANK.exhausted : RANK.critical,
      title: line.title,
      detail: [incidentFigures(line), line.users > 0 ? `影响 ${line.users} 个用户` : ""].filter(Boolean).join("，"),
      since: line.started_at,
      action: { label: "看详情", to: "/line-quality?view=events" },
    })
  }
  const firing = (status: BalanceAlertStatus) => status.level !== "ok" && !(status.snooze_until && Date.parse(status.snooze_until) > now)
  const byChannel = new Map(statuses.filter((s) => s.subject_kind === "channel").map((s) => [s.subject_id, s]))

  for (const channel of channels) {
    if (!channel.monitor_enabled) continue
    const status = byChannel.get(channel.id)
    const recharge = { label: "去充值", to: `/recharge?channel=${channel.id}` }
    if (status) {
      if (firing(status)) out.push(balanceAlert(status, channel.last_balance, recharge))
    } else if (channelStatusOf(channel) === "low") {
      // 还没有分级评估结果时，只看手填阈值
      out.push({
        id: `channel:${channel.id}:balance`,
        rank: RANK.warn,
        title: `${channel.name} ${LEVEL_TITLE.warn}`,
        detail: `当前 ${money(channel.last_balance)}，低于阈值 ${money(channel.balance_threshold)}`,
        action: recharge,
      })
    }
    if (channel.last_error) {
      out.push({
        id: `channel:${channel.id}:login`,
        rank: RANK.warn,
        title: `${channel.name} 登录失败`,
        detail: channel.last_error,
        action: { label: "检查凭据", to: `/channels/${channel.id}?tab=config` },
      })
    }
  }

  for (const status of statuses) {
    if (status.subject_kind !== "provider" || !firing(status)) continue
    const url = status.recharge_url?.trim() ?? ""
    out.push(balanceAlert(status, status.budget_remaining ?? status.last_balance,
      /^https?:\/\//i.test(url) ? { label: "去充值", to: url } : { label: "查看", to: "/providers" }))
  }
  return out.sort((a, b) => b.rank - a.rank)
}

function isSeen(alert: WebAlert, seen: SeenAlerts): boolean {
  const entry = seen[alert.id]
  if (!entry || alert.rank > entry.rank) return false
  // 网页关着的时候恢复过、后来又出现的，是新的一次
  return !(alert.since != null && alert.since - entry.at > GRACE_MS)
}

/** 留下还没关掉的，并更新「关掉过」的记录：还在的续期，消失超过半小时的忘掉。 */
export function pendingAlerts(alerts: WebAlert[], seen: SeenAlerts, now: number): { pending: WebAlert[]; seen: SeenAlerts } {
  const pending = alerts.filter((alert) => !isSeen(alert, seen))
  const pendingIDs = new Set(pending.map((alert) => alert.id))
  const activeIDs = new Set(alerts.map((alert) => alert.id))
  const next: SeenAlerts = {}
  for (const [id, entry] of Object.entries(seen)) {
    if (pendingIDs.has(id)) continue
    if (activeIDs.has(id)) next[id] = { rank: entry.rank, at: now }
    else if (now - entry.at <= GRACE_MS) next[id] = entry
  }
  return { pending, seen: next }
}

export function markSeen(alerts: WebAlert[], seen: SeenAlerts, now: number): SeenAlerts {
  return { ...seen, ...Object.fromEntries(alerts.map((alert) => [alert.id, { rank: alert.rank, at: now }])) }
}

export function layoutPopups(pending: WebAlert[]): { single: WebAlert[]; rest: WebAlert[] } {
  if (pending.length <= MAX_POPUPS) return { single: pending, rest: [] }
  return { single: pending.slice(0, MAX_POPUPS - 1), rest: pending.slice(MAX_POPUPS - 1) }
}

export function parseSeen(raw: string | null): SeenAlerts {
  try {
    const value: unknown = JSON.parse(raw ?? "{}")
    if (!value || typeof value !== "object") return {}
    return Object.fromEntries(Object.entries(value as SeenAlerts).filter(([, e]) => typeof e?.rank === "number" && typeof e?.at === "number"))
  } catch {
    return {}
  }
}
