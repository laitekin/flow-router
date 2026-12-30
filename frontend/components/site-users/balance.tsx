import { useRef, useState, type FormEvent } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { dateTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { api, Field, FormError, Loading, Pick, SaveBar, useLoad, useSubmit, UserDialog } from "./parts"
import type { BalanceRecord, SiteUser } from "./types"
import { BALANCE_FILTERS, balanceType, parseAmount, usd } from "./utils"

export function BalanceDialog({ user, operation, onClose, onSaved }: { user: SiteUser; operation: "add" | "subtract"; onClose: () => void; onSaved: () => void }) {
  const [amount, setAmount] = useState("")
  const [notes, setNotes] = useState("")
  const { busy, error, setError, run } = useSubmit()
  const add = operation === "add"
  const value = parseAmount(amount)
  const after = value ? user.balance + (add ? value : -value) : null
  // 同样的内容重试时编号不变，sub2api 只会算一次；内容改了就是新的一次
  const attempt = useRef({ content: "", key: "" })

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!value) return setError("请填写大于 0 的金额")
    if (!add && value > user.balance) return setError(`余额不够扣，现在是 ${usd(user.balance)}`)
    const content = JSON.stringify([value, notes])
    if (attempt.current.content !== content) attempt.current = { content, key: crypto.randomUUID() }
    void run(async () => {
      const saved = await api.post<SiteUser>(`/users/${user.id}/balance`, { amount: value, operation, notes }, { "Idempotency-Key": attempt.current.key })
      toast.success(`${add ? "已充值" : "已扣款"} ${usd(value)}，现在余额 ${usd(saved.balance)}`)
      onSaved()
      onClose()
    })
  }

  return (
    <UserDialog title={add ? "充值" : "扣款"} user={user} onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <div className="flex items-baseline justify-between rounded-xl bg-muted/60 px-4 py-3">
          <span className="text-sm text-muted-foreground">现在余额</span>
          <span className="text-lg font-semibold tabular-nums">{usd(user.balance)}</span>
        </div>
        <Field id="b-amount" label="金额（美元）">
          <div className="flex gap-2">
            <Input id="b-amount" inputMode="decimal" autoFocus autoComplete="off" className="tabular-nums" value={amount} onChange={(e) => { setAmount(e.target.value); setError(null) }} />
            {!add ? <Button type="button" variant="outline" disabled={user.balance <= 0} onClick={() => setAmount(String(user.balance))}>全部</Button> : null}
          </div>
        </Field>
        <Field id="b-notes" label="备注" hint="会写进余额记录，方便以后查。"><Input id="b-notes" autoComplete="off" value={notes} onChange={(e) => setNotes(e.target.value)} /></Field>
        <FormError>{error}</FormError>
        <SaveBar busy={busy} danger={!add} label={add ? "充值" : "扣款"} onClose={onClose}
          note={after != null ? <span className={cn("tabular-nums", after < 0 && "text-danger")}>{add ? "充值后" : "扣款后"} {usd(after)}</span> : null} />
      </form>
    </UserDialog>
  )
}

const SIZE = 20
export function BalanceHistoryDialog({ user, onClose, onAdjust }: { user: SiteUser; onClose: () => void; onAdjust: (operation: "add" | "subtract") => void }) {
  const [type, setType] = useState("")
  const [page, setPage] = useState(1)
  const { data, error } = useLoad<{ items: BalanceRecord[] | null; total: number; total_recharged: number }>(
    `/users/${user.id}/balance-history?page=${page}&page_size=${SIZE}${type ? `&type=${type}` : ""}`)
  const pages = Math.max(1, Math.ceil((data?.total ?? 0) / SIZE))
  return (
    <UserDialog title="余额记录" user={user} wide onClose={onClose}>
      <div className="grid grid-cols-2 gap-3">
        <Stat label="现在余额" value={usd(user.balance)} />
        <Stat label="累计充值" value={data ? usd(data.total_recharged) : "…"} />
      </div>
      <div className="flex flex-wrap gap-2">
        <Pick label="类型" className="w-44" value={type} options={BALANCE_FILTERS} empty="全部类型" onChange={(v) => { setType(v); setPage(1) }} />
        <Button variant="outline" className="ml-auto" onClick={() => onAdjust("add")}>充值</Button>
        <Button variant="outline" onClick={() => onAdjust("subtract")}>扣款</Button>
      </div>
      {error ? <FormError>{error}</FormError> : !data ? <Loading /> : (data.items ?? []).length === 0 ? <p className="py-10 text-center text-sm text-muted-foreground">没有记录</p> : (
        <ol className="divide-y divide-border">
          {(data.items ?? []).map((r) => {
            const money = !r.type.includes("concurrency") && r.type !== "subscription"
            return (
              <li key={r.id} className="flex items-start gap-4 py-3">
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-medium">{balanceType(r.type)}{r.group ? ` · ${r.group.name}` : ""}</p>
                  <p className="mt-0.5 text-xs text-muted-foreground">{dateTime(r.used_at ?? r.created_at)}{r.notes ? <span className="break-words"> · {r.notes}</span> : null}</p>
                </div>
                <span className={cn("shrink-0 text-sm font-semibold tabular-nums", r.value < 0 ? "text-danger" : "text-success")}>
                  {r.type === "subscription" ? `${r.validity_days} 天` : `${r.value > 0 ? "+" : ""}${money ? usd(r.value) : r.value}`}
                </span>
              </li>
            )
          })}
        </ol>
      )}
      {pages > 1 ? (
        <div className="flex items-center justify-center gap-3 text-sm">
          <Button size="sm" variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>上一页</Button>
          <span className="tabular-nums text-muted-foreground">{page} / {pages}</span>
          <Button size="sm" variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>下一页</Button>
        </div>
      ) : null}
    </UserDialog>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl bg-muted/60 px-4 py-3">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="mt-0.5 text-lg font-semibold tabular-nums">{value}</p>
    </div>
  )
}
