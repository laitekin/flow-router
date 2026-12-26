import { useEffect, useState } from "react"
import { Loader2, TriangleAlert } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { apiFetch } from "@/lib/api"
import type { Sub2APIChange, Sub2APIPlan, Sub2APIPlanLine } from "@/lib/api-types"
import { toRequest, type Draft } from "./edits"
import { errorText } from "./shared"

/** 打开时向后端要预览；确认后按这份预览写入。 */
export function ReviewDialog({ draft, onClose, onApplied }: { draft: Draft; onClose: () => void; onApplied: (complete: boolean) => void }) {
  const [plan, setPlan] = useState<Sub2APIPlan | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let stale = false
    setPlan(null)
    setError(null)
    apiFetch<Sub2APIPlan>("/sub2api/changes/preview", { method: "POST", body: JSON.stringify(toRequest(draft)) })
      .then((p) => !stale && setPlan(p))
      .catch((e) => !stale && setError(errorText(e)))
    return () => { stale = true }
  }, [draft, attempt])

  async function apply() {
    if (!plan) return
    setSaving(true)
    try {
      const change = await apiFetch<Sub2APIChange>("/sub2api/changes", {
        method: "POST",
        body: JSON.stringify({ edits: toRequest(draft), fingerprint: plan.fingerprint }),
      })
      if (change.error) toast.error(change.error, { duration: 15_000 })
      else toast.success("已写入 sub2api，可以在「修改记录」里撤销")
      onApplied(change.status === "applied")
    } catch (e) {
      setPlan(null)
      setError(errorText(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !saving && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>确认修改</DialogTitle>
          <DialogDescription>保存后马上生效，会影响正在使用的用户和扣费。</DialogDescription>
        </DialogHeader>
        {error ? (
          <p role="alert" className="text-sm text-danger">{error}</p>
        ) : !plan ? (
          <p role="status" className="flex items-center gap-2 py-6 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" />正在读取 sub2api 现在的设置…</p>
        ) : (
          <div className="space-y-5">
            {plan.groups.map((group) => (
              <section key={group.group_id}>
                <h3 className="text-sm font-semibold">{group.name}</h3>
                <PlanLines lines={group.lines} />
                {group.warnings.length > 0 ? (
                  <ul className="mt-2 space-y-1.5 rounded-lg bg-warning/8 px-3 py-2.5 text-sm leading-5">
                    {group.warnings.map((text) => (
                      <li key={text} className="flex gap-2"><TriangleAlert className="mt-0.5 size-4 shrink-0 text-warning" /><span>{text}</span></li>
                    ))}
                  </ul>
                ) : null}
              </section>
            ))}
          </div>
        )}
        <DialogFooter className="gap-2">
          <Button variant="outline" disabled={saving} onClick={onClose}>再改改</Button>
          {error ? <Button onClick={() => setAttempt(attempt + 1)}>重新预览</Button> : (
            <Button disabled={!plan || saving} onClick={() => void apply()}>{saving ? <Loader2 className="size-4 animate-spin" /> : null}{saving ? "正在写入…" : "写入 sub2api"}</Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function PlanLines({ lines }: { lines: Sub2APIPlanLine[] }) {
  return (
    <dl className="mt-1.5 space-y-1.5 text-sm">
      {lines.map((line) => (
        <div key={line.title}>
          <dt className="text-muted-foreground">{line.title}</dt>
          <dd className="break-words tabular-nums">
            {line.before ? <><span className="text-muted-foreground line-through">{line.before}</span> → </> : null}{line.after}
          </dd>
        </div>
      ))}
    </dl>
  )
}
