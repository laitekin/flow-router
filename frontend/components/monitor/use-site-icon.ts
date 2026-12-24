import { useEffect, useState } from "react"
import { apiFetch } from "@/lib/api"
import type { Channel } from "@/lib/api-types"

/** 同一站点在表格、卡片、搜索里会同时出现，整个页面只取一次。空串表示没有图标。 */
const icons = new Map<string, string>()
const pending = new Map<string, Promise<string>>()

function load(key: string, channelID: number): Promise<string> {
  const running = pending.get(key)
  if (running) return running
  const request = apiFetch<string>(`/channels/${channelID}/icon`)
    .then((icon) => (typeof icon === "string" && icon.startsWith("data:image/") ? icon : ""))
    // 图标只是装饰，取不到就显示首字，不打扰用户
    .catch(() => "")
    .then((icon) => {
      icons.set(key, icon)
      pending.delete(key)
      return icon
    })
  pending.set(key, request)
  return request
}

export function useSiteIcon({ id, site_url }: Pick<Channel, "id" | "site_url">): string {
  const key = `${id}:${site_url}`
  const [loaded, setLoaded] = useState<{ key: string; icon: string } | null>(null)
  useEffect(() => {
    if (icons.has(key)) return
    let cancelled = false
    void load(key, id).then((icon) => {
      if (!cancelled) setLoaded({ key, icon })
    })
    return () => {
      cancelled = true
    }
  }, [key, id])
  return icons.get(key) ?? (loaded?.key === key ? loaded.icon : "")
}
