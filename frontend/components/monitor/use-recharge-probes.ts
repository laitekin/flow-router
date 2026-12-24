import { useCallback, useEffect, useRef, useState } from "react"
import { apiFetch } from "@/lib/api"
import type { ChannelRechargeInfo } from "@/lib/api-types"
import { classifyRechargeError, type RechargeProbe } from "./recharge-utils"

/** 探测要实时请求上游（可能触发登录），所以限并发，并在本次打开网页期间缓存 10 分钟。 */
const CONCURRENCY = 4
const TTL_MS = 10 * 60_000
const cache = new Map<number, { probe: RechargeProbe; at: number }>()

async function probe(channelID: number): Promise<RechargeProbe> {
  let result: RechargeProbe
  try {
    result = { state: "ready", info: await apiFetch<ChannelRechargeInfo>(`/channels/${channelID}/recharge-info`) }
  } catch (error) {
    result = classifyRechargeError(error instanceof Error ? error.message : "读取失败")
  }
  // 失败可能只是临时的，不缓存
  if (result.state !== "error") cache.set(channelID, { probe: result, at: Date.now() })
  return result
}

/** ids 的顺序就是探测顺序，常用的排前面能先出结果。 */
export function useRechargeProbes(ids: number[]) {
  const [probes, setProbes] = useState<Record<number, RechargeProbe>>({})
  const alive = useRef(true)
  const started = useRef(new Set<number>())
  const queue = useRef<number[]>([])
  const active = useRef(0)

  const pump = useCallback(() => {
    while (alive.current && active.current < CONCURRENCY && queue.current.length > 0) {
      const id = queue.current.shift()!
      active.current++
      void probe(id).then((result) => {
        active.current--
        if (!alive.current) return
        setProbes((prev) => ({ ...prev, [id]: result }))
        pump()
      })
    }
  }, [])

  useEffect(() => {
    alive.current = true
    // 严格模式会卸载再挂载一次；未完成的探测要重新排队
    const startedNow = started.current
    return () => {
      alive.current = false
      startedNow.clear()
      queue.current = []
      active.current = 0
    }
  }, [])

  const key = ids.join(",")
  useEffect(() => {
    const fresh: Record<number, RechargeProbe> = {}
    for (const id of key ? key.split(",").map(Number) : []) {
      if (started.current.has(id)) continue
      started.current.add(id)
      const hit = cache.get(id)
      if (hit && Date.now() - hit.at < TTL_MS) fresh[id] = hit.probe
      else {
        fresh[id] = { state: "loading" }
        queue.current.push(id)
      }
    }
    if (Object.keys(fresh).length > 0) setProbes((prev) => ({ ...prev, ...fresh }))
    pump()
  }, [key, pump])

  const retry = useCallback(
    (targets: number[]) => {
      for (const id of targets) cache.delete(id)
      queue.current.push(...targets)
      setProbes((prev) => ({ ...prev, ...Object.fromEntries(targets.map((id) => [id, { state: "loading" } as const])) }))
      pump()
    },
    [pump],
  )

  return { probes, retry }
}
