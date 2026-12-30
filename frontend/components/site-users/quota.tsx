import { useEffect, useState, type FormEvent } from "react"
import { RotateCcw } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { api, FormError, Loading, Pick, SaveBar, useLoad, useSubmit, UserDialog } from "./parts"
import type { QuotaRow, QuotaWindow, SiteUser } from "./types"
import { hasLimit, parseAmount, platformName, quotaRows, usd, WINDOWS } from "./utils"

type Limits = Record<string, Record<QuotaWindow, string>>
type Response = { platform_quotas: Partial<QuotaRow>[] | null }
const text = (n: number | null) => (n == null ? "" : String(n))

/** 每个平台每天、每周、每月最多花多少 */
export function QuotaDialog({ user, onClose, onSaved }: { user: SiteUser; onClose: () => void; onSaved: () => void }) {
  const { data, setData, error: loadError } = useLoad<Response>(`/users/${user.id}/quotas`)
  const [limits, setLimits] = useState<Limits | null>(null)
  const [shown, setShown] = useState<string[]>([])
  const { busy, error, setError, run } = useSubmit()
  const { confirm, dialog } = useConfirm()
  const rows = quotaRows(data?.platform_quotas)

  useEffect(() => {
    if (!data || limits) return
    const all = quotaRows(data.platform_quotas)
    setLimits(Object.fromEntries(all.map((q) => [q.platform, { daily: text(q.daily_limit_usd), weekly: text(q.weekly_limit_usd), monthly: text(q.monthly_limit_usd) }])))
    const used = all.filter((q) => hasLimit(q) || q.daily_usage_usd || q.weekly_usage_usd || q.monthly_usage_usd).map((q) => q.platform)
    setShown(used.length > 0 ? used : ["openai", "anthropic"])
  }, [data])

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (!limits) return
    const quotas: Record<string, unknown>[] = []
    for (const { platform } of rows) {
      const [daily, weekly, monthly] = WINDOWS.map(([w]) => parseAmount(limits[platform][w]))
      if (daily === undefined || weekly === undefined || monthly === undefined) return setError(`${platformName(platform)} 的额度不对，要填 0 或正数`)
      quotas.push({ platform, daily_limit_usd: daily, weekly_limit_usd: weekly, monthly_limit_usd: monthly })
    }
    await run(async () => {
      await api.put(`/users/${user.id}/quotas`, { quotas })
      toast.success("已保存")
      onSaved()
      onClose()
    })
  }

  async function reset(platform: string, window: QuotaWindow, name: string) {
    if (!(await confirm({ title: `把 ${platformName(platform)} 的${name}用量清零？`, description: "从现在起重新算，额度本身不变。", confirmLabel: "清零" }))) return
    await run(async () => {
      setData(await api.post<Response>(`/users/${user.id}/quotas/reset`, { platform, window }))
      toast.success("已清零")
    })
  }

  return (
    <UserDialog title="平台额度" user={user} wide description="限制这个用户在每个平台上最多花多少美元。空着就是不限，填 0 就是不能用。" onClose={onClose}>
      {loadError ? <FormError>{loadError}</FormError> : !limits ? <Loading /> : (
        <form onSubmit={submit} className="space-y-4">
          {(user.subscriptions ?? []).some((s) => s.status === "active") ? <p className="rounded-xl bg-muted/60 px-4 py-3 text-sm">这个用户有生效中的订阅，订阅分组的消费不受这里限制。</p> : null}
          <div className="divide-y divide-border">
            {rows.filter((q) => shown.includes(q.platform)).map((q) => (
              <section key={q.platform} className="grid gap-2 py-3 sm:grid-cols-[7rem_repeat(3,1fr)] sm:items-start sm:gap-4">
                <h3 className="text-sm font-medium sm:pt-2">{platformName(q.platform)}</h3>
                {WINDOWS.map(([w, name]) => (
                  <div key={w}>
                    <div className="flex items-center gap-2">
                      <span className="w-8 shrink-0 text-xs text-muted-foreground">{name}</span>
                      <Input aria-label={`${platformName(q.platform)} ${name}额度`} inputMode="decimal" placeholder="不限" className="h-9 tabular-nums" value={limits[q.platform][w]}
                        onChange={(e) => { setLimits({ ...limits, [q.platform]: { ...limits[q.platform], [w]: e.target.value } }); setError(null) }} />
                    </div>
                    {q[`${w}_usage_usd`] > 0 ? (
                      <p className="mt-1 flex items-center gap-1 pl-10 text-xs text-muted-foreground tabular-nums">已用 {usd(q[`${w}_usage_usd`])}
                        <button type="button" disabled={busy} title="清零" aria-label={`清零 ${platformName(q.platform)} ${name}用量`} className="cursor-pointer rounded p-1 hover:bg-accent hover:text-foreground" onClick={() => void reset(q.platform, w, name)}><RotateCcw className="size-3" /></button>
                      </p>
                    ) : null}
                  </div>
                ))}
              </section>
            ))}
          </div>
          <div className="flex flex-wrap gap-2">
            <Pick label="加一个平台" className="w-48" value="" empty="加一个平台…" options={rows.filter((q) => !shown.includes(q.platform)).map((q) => [q.platform, platformName(q.platform)] as const)} onChange={(p) => p && setShown([...shown, p])} />
            <Button type="button" variant="ghost" className="ml-auto text-muted-foreground" onClick={async () => {
              if (await confirm({ title: "取消全部限额？", description: "会清空所有平台的额度，点保存后才生效。", confirmLabel: "清空" })) setLimits(Object.fromEntries(rows.map((q) => [q.platform, { daily: "", weekly: "", monthly: "" }])))
            }}>全部不限</Button>
          </div>
          <FormError>{error}</FormError>
          <SaveBar busy={busy} onClose={onClose} />
        </form>
      )}
      {dialog}
    </UserDialog>
  )
}
