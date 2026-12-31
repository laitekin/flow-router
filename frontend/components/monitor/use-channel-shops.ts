import { useCallback, useEffect, useRef, useState } from "react"
import { apiFetch } from "@/lib/api"
import type { Channel, ChannelShop } from "@/lib/api-types"

/** 一个渠道的卡网店铺。后端要访问所有上游站点，首次较慢，之后缓存 10 分钟；search 跳过缓存重找。 */
export function useChannelShops(channel: Channel) {
  const [shops, setShops] = useState<ChannelShop[]>([])
  const [state, setState] = useState<"loading" | "ready" | "error">("loading")
  const latest = useRef(0)

  const load = useCallback((refresh: boolean) => {
    const request = ++latest.current
    setState("loading")
    apiFetch<Record<number, ChannelShop[]>>(`/channels/shops${refresh ? "?refresh=1" : ""}`)
      .then((all) => {
        if (request !== latest.current) return
        setShops(all[channel.id] ?? [])
        setState("ready")
      })
      .catch(() => {
        if (request === latest.current) setState("error")
      })
  }, [channel.id])

  // 改了充值链接或站点地址，缓存里的结果就不对了
  const source = `${channel.recharge_url ?? ""} ${channel.site_url}`
  const loadedSource = useRef(source)
  useEffect(() => {
    load(loadedSource.current !== source)
    loadedSource.current = source
    return () => { latest.current++ }
  }, [load, source])

  return { shops, state, search: () => load(true) }
}
