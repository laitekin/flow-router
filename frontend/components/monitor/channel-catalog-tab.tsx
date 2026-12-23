import { useEffect, useState } from "react"
import { RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { apiFetch } from "@/lib/api"
import type { GroupCatalog } from "@/lib/api-types"
import { cn } from "@/lib/utils"
import { GroupCatalogView } from "./group-catalog-view"

/** 实时向上游读取，所以不跟随全局轮询，只在进入和手动刷新时请求。 */
export function ChannelCatalogTab({ channelID, onCreateKey }: { channelID: number; onCreateKey: (group: GroupCatalog) => void }) {
  const [groups, setGroups] = useState<GroupCatalog[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [tick, setTick] = useState(0)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setError(null)
    apiFetch<GroupCatalog[] | null>(`/channels/${channelID}/catalog`)
      .then((data) => !cancelled && setGroups(data ?? []))
      .catch((e: Error) => !cancelled && setError(e.message || "加载失败"))
      .finally(() => !cancelled && setLoading(false))
    return () => {
      cancelled = true
    }
  }, [channelID, tick])

  return (
    <Panel
      title="分组与模型"
      hint="实时读取上游，实际价 = 基础价 × 倍率"
      action={<Button variant="ghost" size="sm" disabled={loading} onClick={() => setTick(tick + 1)}><RefreshCw className={cn("size-4", loading && "animate-spin")} />刷新</Button>}
    >
      <div className="p-5">
        {error ? <p className="mb-4 rounded-lg border border-danger/25 bg-danger/5 px-4 py-3 text-sm break-words text-danger" role="alert">读取上游失败：{error}</p> : null}
        {groups ? (
          <GroupCatalogView groups={groups} maxHeightClass="" onCreateKey={onCreateKey} />
        ) : loading ? (
          <p className="py-16 text-center text-sm text-muted-foreground">正在向上游读取分组…</p>
        ) : null}
      </div>
    </Panel>
  )
}
