import { useState } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { api, Field, FormError, SaveBar, useSubmit, UserDialog } from "./parts"
import { parseCount } from "./utils"

export function BulkLimitsDialog({ ids, onClose, onSaved }: { ids: number[]; onClose: () => void; onSaved: () => void }) {
  const [concurrency, setConcurrency] = useState("")
  const [rpm, setRpm] = useState("")
  const { busy, error, setError, run } = useSubmit()
  return (
    <UserDialog title={`修改 ${ids.length} 个用户的限额`} description="只改填了的项，空着的保持原样。0 表示不限。" onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => {
        e.preventDefault()
        const body: Record<string, unknown> = { user_ids: ids }
        for (const [key, raw] of [["concurrency", concurrency], ["rpm_limit", rpm]]) {
          if (!raw.trim()) continue
          const n = parseCount(raw)
          if (n == null) return setError("要填 0 或正整数")
          body[key] = n
        }
        if (Object.keys(body).length === 1) return setError("至少填一项")
        void run(async () => {
          const done = await api.post<{ affected: number }>("/users-limits", body)
          toast.success(`已修改 ${done.affected} 个用户`)
          onSaved()
          onClose()
        })
      }}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field id="bulk-c" label="并发数"><Input id="bulk-c" inputMode="numeric" placeholder="不改" value={concurrency} onChange={(e) => { setConcurrency(e.target.value); setError(null) }} /></Field>
          <Field id="bulk-r" label="每分钟请求数"><Input id="bulk-r" inputMode="numeric" placeholder="不改" value={rpm} onChange={(e) => { setRpm(e.target.value); setError(null) }} /></Field>
        </div>
        <FormError>{error}</FormError>
        <SaveBar busy={busy} label={`修改 ${ids.length} 个用户`} onClose={onClose} />
      </form>
    </UserDialog>
  )
}

type Match = { id: number; email: string; username: string }
/** 按邮箱名单找出在用的用户，再决定停用哪些 */
export function BlacklistDialog({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [text, setText] = useState("")
  const [found, setFound] = useState<Match[] | null>(null)
  const [chosen, setChosen] = useState<Set<number>>(new Set())
  const { busy, error, setError, run } = useSubmit()
  const { confirm, dialog } = useConfirm()
  return (
    <UserDialog title="按邮箱名单停用" description="把邮箱贴进来，每行一个。同一个收件箱的变体（加点、加后缀）也能找到。" onClose={onClose}>
      <Textarea aria-label="邮箱名单" rows={6} spellCheck={false} className="font-mono text-sm" placeholder={"someone@example.com\nother@example.com"} value={text} onChange={(e) => { setText(e.target.value); setFound(null); setError(null) }} />
      {found ? (
        found.length === 0 ? <p className="text-sm text-muted-foreground">没有找到在用的普通用户。</p> : (
          <ul className="max-h-60 divide-y divide-border overflow-y-auto">
            {found.map((u) => (
              <li key={u.id}>
                <label className="flex cursor-pointer items-center gap-3 py-2 text-sm">
                  <Checkbox checked={chosen.has(u.id)} onCheckedChange={(on) => setChosen((c) => { const next = new Set(c); if (on) next.add(u.id); else next.delete(u.id); return next })} />
                  <span className="min-w-0 truncate">{u.email}</span>{u.username ? <span className="ml-auto shrink-0 text-muted-foreground">{u.username}</span> : null}
                </label>
              </li>
            ))}
          </ul>
        )
      ) : null}
      <FormError>{error}</FormError>
      <div className="flex justify-end gap-2">
        <Button variant={found?.length ? "outline" : "default"} disabled={busy} onClick={() => {
          const emails = [...new Set(text.split(/[\s,;，；]+/).filter(Boolean))]
          if (emails.length === 0) return setError("请先填写邮箱")
          void run(async () => {
            const { items } = await api.post<{ items: Match[] | null }>("/users-blacklist", { emails })
            setFound(items ?? [])
            setChosen(new Set((items ?? []).map((u) => u.id)))
          })
        }}>查找</Button>
        {found?.length ? <Button variant="destructive" disabled={busy || chosen.size === 0} onClick={async () => {
          if (!(await confirm({ title: `停用 ${chosen.size} 个用户？`, description: "他们会马上不能登录和调用，余额和密钥保留，以后可以重新启用。", confirmLabel: "停用", destructive: true }))) return
          await run(async () => {
            const { affected } = await api.post<{ affected: number }>("/users-disable", { user_ids: [...chosen] })
            toast.success(`已停用 ${affected} 个用户`)
            onSaved()
            onClose()
          })
        }}>停用选中的 {chosen.size} 个</Button> : null}
      </div>
      {dialog}
    </UserDialog>
  )
}
