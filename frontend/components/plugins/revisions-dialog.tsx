import { useEffect, useState } from "react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { errorText } from "@/components/sub2api/shared"
import { apiFetch } from "@/lib/api"
import type { GatewayPlugin, GatewayPluginRevision } from "@/lib/api-types"
import { copyText } from "@/lib/clipboard"
import { dateTime } from "@/lib/format"

export function RevisionsDialog({ plugin, onClose, onChanged }: {
  plugin: GatewayPlugin
  onClose: () => void
  onChanged: (data: { items: GatewayPlugin[] }) => void
}) {
  const [items, setItems] = useState<GatewayPluginRevision[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const base = `/gateway/plugins/${plugin.id}/revisions`
  useEffect(() => {
    apiFetch<{ items: GatewayPluginRevision[] }>(base).then((r) => setItems(r.items)).catch((e) => setError(errorText(e)))
  }, [base])

  async function run(action: () => Promise<void>) {
    setBusy(true)
    try {
      await action()
    } catch (e) {
      toast.error(errorText(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{plugin.name}的历史版本</DialogTitle>
          <DialogDescription>切换版本只换代码，开关、范围和配置不变。保留最近 20 个版本。</DialogDescription>
        </DialogHeader>
        {error ? <p className="text-sm text-danger" role="alert">{error}</p> : null}
        <ul className="divide-y divide-border">
          {items?.map((rev) => (
            <li key={rev.id} className="flex flex-wrap items-center gap-2 py-2.5 text-sm">
              <span className="font-medium">{rev.version}</span>
              <span className="text-muted-foreground">{dateTime(rev.created_at)}</span>
              {rev.id === plugin.revision_id ? <Badge>使用中</Badge> : null}
              <span className="ml-auto flex gap-1">
                <Button size="sm" variant="ghost" disabled={busy} onClick={() => void run(async () => {
                  await copyText((await apiFetch<GatewayPluginRevision>(`${base}/${rev.id}`)).source ?? "")
                  toast.success("已复制代码")
                })}>复制代码</Button>
                {rev.id === plugin.revision_id ? null : (
                  <Button size="sm" variant="outline" disabled={busy} onClick={() => void run(async () => {
                    onChanged(await apiFetch(`${base}/${rev.id}/activate`, { method: "POST" }))
                    toast.success(`已切换到 ${rev.version}`)
                  })}>切换到此版本</Button>
                )}
              </span>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  )
}
