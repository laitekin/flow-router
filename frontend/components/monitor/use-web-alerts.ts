import { useEffect, useRef, useState } from "react"
import { useNavigate } from "react-router-dom"
import { toast } from "sonner"
import type { BalanceAlertStatus, CacheWriteSummary, Channel } from "@/lib/api-types"
import type { Incident } from "@/components/netq/utils"
import {
  ALERTS_SEEN_STORAGE_KEY, collectWebAlerts, layoutPopups, markSeen, parseSeen, pendingAlerts, type SeenAlerts, type WebAlert,
} from "./web-alerts"

interface Popup {
  id: string
  rank: number
  title: string
  detail: string
  action: WebAlert["action"]
  /** 关掉这条等于看过了哪些告警 */
  covers: WebAlert[]
}

const SUMMARY_ID = "web-alerts:rest"
/** 放右下角：右上角是各页面自己的按钮，会被盖住。也不一直占着；切到别的标签页时不计时。 */
const DURATION_MS = 15_000

function readSeen(): SeenAlerts {
  return parseSeen(localStorage.getItem(ALERTS_SEEN_STORAGE_KEY))
}

function popupsOf(pending: WebAlert[]): Popup[] {
  const { single, rest } = layoutPopups(pending)
  const popups: Popup[] = single.map((alert) => ({ ...alert, id: `web-alert:${alert.id}`, covers: [alert] }))
  if (rest.length > 0) {
    popups.push({
      id: SUMMARY_ID,
      rank: rest[0].rank,
      title: `还有 ${rest.length} 条提醒`,
      detail: rest.map((alert) => alert.title).join("、"),
      action: { label: "查看全部", to: rest.every((alert) => alert.id.startsWith("provider:")) ? "/providers" : "/channels?status=attention" },
      covers: rest,
    })
  }
  return popups
}

/**
 * 余额不足、登录失败、有大缓存写要补、线路变差时在右下角弹窗。手动关掉或点了按钮算看过，不再重复；
 * 自己收起的下次打开网页还会提醒。数据没加载完时传 undefined。
 */
export function useWebAlerts(channels: Channel[] | undefined, statuses: BalanceAlertStatus[] | undefined, cacheWrites: CacheWriteSummary | null, lines: Incident[] | null) {
  const navigate = useNavigate()
  const [closed, setClosed] = useState(0)
  const shown = useRef(new Map<string, string>())
  const expired = useRef<SeenAlerts>({})

  useEffect(() => {
    if (!channels || !statuses) return
    const now = Date.now()
    const active = collectWebAlerts(channels, statuses, now, cacheWrites, lines)
    const unseen = pendingAlerts(active, readSeen(), now)
    localStorage.setItem(ALERTS_SEEN_STORAGE_KEY, JSON.stringify(unseen.seen))
    const fresh = pendingAlerts(unseen.pending, expired.current, now)
    expired.current = fresh.seen

    const popups = popupsOf(fresh.pending)
    const wanted = new Set(popups.map((popup) => popup.id))
    for (const id of shown.current.keys()) {
      if (wanted.has(id)) continue
      toast.dismiss(id)
      shown.current.delete(id)
    }
    // 后弹的叠在最上面，所以最急的最后弹
    for (const popup of popups.reverse()) {
      const signature = JSON.stringify(popup)
      if (shown.current.get(popup.id) === signature) continue
      shown.current.set(popup.id, signature)
      const gone = () => {
        shown.current.delete(popup.id)
        setClosed((count) => count + 1)
      }
      const close = () => {
        localStorage.setItem(ALERTS_SEEN_STORAGE_KEY, JSON.stringify(markSeen(popup.covers, readSeen(), Date.now())))
        gone()
      }
      toast[popup.rank > 1 ? "error" : "warning"](popup.title, {
        id: popup.id,
        description: popup.detail,
        duration: DURATION_MS,
        className: "web-alert",
        position: "bottom-right",
        onDismiss: close,
        onAutoClose: () => {
          expired.current = markSeen(popup.covers, expired.current, Date.now())
          gone()
        },
        action: {
          label: popup.action.label,
          onClick: () => {
            close()
            if (popup.action.to.startsWith("/")) navigate(popup.action.to)
            else window.open(popup.action.to, "_blank", "noopener,noreferrer")
          },
        },
      })
    }
  }, [channels, statuses, cacheWrites, lines, closed, navigate])

  // 退出登录时外壳卸载，弹窗跟着收起
  useEffect(() => {
    const current = shown.current
    return () => {
      for (const id of current.keys()) toast.dismiss(id)
      current.clear()
    }
  }, [])
}
