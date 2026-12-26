import { useEffect, useState, type FormEvent } from "react"
import { Loader2 } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select"
import { apiFetch } from "@/lib/api"
import type { Sub2APICostSettings, Sub2APICostSource } from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { parsePrice } from "./edits"
import { parseSource, sourceValue } from "./profit-utils"
import { errorText } from "./shared"

/** 指定每个 sub2api 账号的成本从哪里算，以及卖给用户的额度值多少钱。 */
export function CostDialog({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [settings, setSettings] = useState<Sub2APICostSettings | null>(null)
  const [sources, setSources] = useState<Record<number, Sub2APICostSource>>({})
  const [rates, setRates] = useState<Record<number, string>>({})
  const [credit, setCredit] = useState("")
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    apiFetch<Sub2APICostSettings>("/sub2api/cost-settings").then((s) => {
      setSettings(s)
      setCredit(String(s.credit_price))
      setSources(Object.fromEntries(s.sources.map((x) => [x.account_id, x])))
      setRates(Object.fromEntries(s.sources.filter((x) => x.kind === "rate").map((x) => [x.account_id, String(x.rate ?? 0)])))
    }).catch((e) => setError(errorText(e)))
  }, [])

  function pick(accountID: number, value: string) {
    if (!settings) return
    const next = { ...sources }
    const source = parseSource(value, accountID, settings)
    if (source) next[accountID] = source
    else delete next[accountID]
    setSources(next)
    if (value === "rate") setRates({ ...rates, [accountID]: rates[accountID] ?? "" })
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    const price = parsePrice(credit)
    if (!price) return setError("每 1 美元额度的售价要大于 0")
    const list: Sub2APICostSource[] = []
    for (const source of Object.values(sources)) {
      if (source.kind !== "rate") {
        list.push(source)
        continue
      }
      const rate = parsePrice(rates[source.account_id] ?? "")
      if (rate === undefined || Number.isNaN(rate)) {
        return setError(`请填写「${settings?.accounts.find((a) => a.id === source.account_id)?.name}」的倍率`)
      }
      list.push({ ...source, rate })
    }
    setSaving(true)
    setError(null)
    try {
      await apiFetch("/sub2api/cost-settings", { method: "PUT", body: JSON.stringify({ credit_price: price, sources: list }) })
      toast.success("已保存")
      onSaved()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !saving && onClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>成本来源</DialogTitle>
          <DialogDescription>只用来算利润，不会改动 sub2api，也不影响扣费。</DialogDescription>
        </DialogHeader>
        {!settings ? (
          error ? <p role="alert" className="text-sm text-danger">{error}</p>
            : <p role="status" className="flex items-center gap-2 py-6 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" />正在读取账号…</p>
        ) : (
          <form onSubmit={submit} className="space-y-5">
            <div className="space-y-1.5">
              <Label htmlFor="credit-price">卖给用户的 1 美元额度，收多少元</Label>
              <Input id="credit-price" inputMode="decimal" autoComplete="off" value={credit} onChange={(e) => { setCredit(e.target.value); setError(null) }} className="w-32 tabular-nums" />
            </div>
            <div>
              <p className="text-sm font-medium">sub2api 账号用的是哪个上游</p>
              <ul className="mt-2 divide-y divide-border rounded-xl border border-border">
                {settings.accounts.map((account) => {
                  const source = sources[account.id]
                  return (
                    <li key={account.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3.5 py-2.5">
                      <div className="min-w-40 flex-1">
                        <p className="text-sm">{account.name}</p>
                        <p className="text-xs text-muted-foreground">{account.groups.join("、") || "没有绑定分组"}</p>
                      </div>
                      {source?.kind === "rate" ? (
                        <Input inputMode="decimal" autoComplete="off" aria-label={`${account.name} 的倍率`} placeholder="倍率" value={rates[account.id] ?? ""}
                          onChange={(e) => { setRates({ ...rates, [account.id]: e.target.value }); setError(null) }} className="w-20 tabular-nums" />
                      ) : null}
                      <Select value={sourceValue(source, settings)} onValueChange={(value) => pick(account.id, value)}>
                        <SelectTrigger aria-label={`${account.name} 的成本来源`} className="w-full sm:w-64"><SelectValue /></SelectTrigger>
                        <SelectContent>
                          <SelectItem value="none">不知道</SelectItem>
                          {sourceValue(source, settings) === "missing" ? <SelectItem value="missing" disabled>{source?.source_group}（上游已删除）</SelectItem> : null}
                          <SelectItem value="rate">直接填倍率</SelectItem>
                          <SelectGroup>
                            <SelectLabel>经过 flow-router 网关的密钥</SelectLabel>
                            {settings.keys.map((key) => <SelectItem key={key.id} value={`key:${key.id}`}>{key.group_name || key.name}{key.group_name && key.group_name !== key.name ? `（${key.name}）` : ""}</SelectItem>)}
                          </SelectGroup>
                          <SelectGroup>
                            <SelectLabel>直连上游分组</SelectLabel>
                            {settings.upstreams.map((up, i) => <SelectItem key={i} value={`up:${i}`}>{up.channel_name} · {up.group}（{formatRatio(up.ratio)}）</SelectItem>)}
                          </SelectGroup>
                        </SelectContent>
                      </Select>
                    </li>
                  )
                })}
              </ul>
            </div>
            {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
            <DialogFooter><Button type="submit" disabled={saving}>{saving ? "保存中…" : "保存"}</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
