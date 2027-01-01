import { EmptyState } from "@/components/empty-state"
import { useEffect, useState } from "react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Panel } from "@/components/ui/panel"
import { apiFetch } from "@/lib/api"
import type { Sub2APIChange } from "@/lib/api-types"
import { dateTime } from "@/lib/format"
import { PlanLines } from "./review-dialog"
import { errorText } from "./shared"

const STATUS: Record<Sub2APIChange["status"], string> = {
  pending: "没有完成", applied: "已写入", partial: "只写入了一部分", failed: "没有写入", reverted: "已撤销",
}

export function HistoryTab({ onReverted }: { onReverted: () => void }) {
  const [changes, setChanges] = useState<Sub2APIChange[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState<number | null>(null)
  const { confirm, dialog } = useConfirm()

  const load = () => apiFetch<Sub2APIChange[]>("/sub2api/changes").then(setChanges).catch((e) => setError(errorText(e)))
  useEffect(() => { void load() }, [])

  async function revert(change: Sub2APIChange) {
    const ok = await confirm({
      title: "撤销这次修改？",
      description: `会把「${change.groups.map((g) => g.name).join("、")}」这次改动的设置写回原来的值，马上生效。`,
      confirmLabel: "撤销",
    })
    if (!ok) return
    setBusy(change.id)
    try {
      const undo = await apiFetch<Sub2APIChange>(`/sub2api/changes/${change.id}/revert`, { method: "POST" })
      if (undo.error) toast.error(undo.error, { duration: 15_000 })
      else toast.success("已撤销")
      await load()
      onReverted()
    } catch (e) {
      toast.error(errorText(e), { duration: 10_000 })
    } finally {
      setBusy(null)
    }
  }

  if (error) return <p role="alert" className="py-12 text-center text-sm text-danger">{error}</p>
  if (!changes) return <LoadingPanel shape="table" />
  if (changes.length === 0) return <Panel><EmptyState title="还没有修改过">在这里改过的价格和倍率都会留下记录，可以撤回。</EmptyState></Panel>
  return (
    <Panel>
      <ol className="divide-y divide-border">
        {changes.map((change) => {
          const revertible = change.status === "applied" || change.status === "partial" || change.status === "pending"
          return (
            <li key={change.id} className="px-5 py-4">
              <div className="flex flex-wrap items-center gap-2.5">
                <time className="text-sm font-medium tabular-nums">{dateTime(change.created_at)}</time>
                <Badge variant={change.status === "applied" ? "default" : "outline"}>{STATUS[change.status]}</Badge>
                {change.reverts_id ? <span className="text-sm text-muted-foreground">撤销之前的修改</span> : null}
                {revertible ? <Button size="sm" variant="outline" className="ml-auto" disabled={busy != null} onClick={() => void revert(change)}>{busy === change.id ? "撤销中…" : "撤销"}</Button> : null}
              </div>
              {change.error ? <p className="mt-2 text-sm text-danger">{change.error}</p> : null}
              <div className="mt-3 space-y-4">
                {change.groups.map((group) => (
                  <section key={group.group_id}>
                    <h3 className="text-sm font-semibold">{group.name}{!group.done && change.status !== "pending" ? <span className="ml-2 font-normal text-danger">没有写入</span> : null}</h3>
                    <PlanLines lines={group.lines} />
                  </section>
                ))}
              </div>
            </li>
          )
        })}
      </ol>
      {dialog}
    </Panel>
  )
}
