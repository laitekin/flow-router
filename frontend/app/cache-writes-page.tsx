import { EmptyState, ErrorState } from "@/components/empty-state"
import { useEffect, useState, type FormEvent } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { CircleCheck, Loader2, Settings2 } from "lucide-react"
import { toast } from "sonner"
import { amountOf, byUser, explain, tokens, VERDICT_LABEL, type CacheWrite, type CacheWriteList, type CacheWriteSettings } from "@/components/cache-writes/utils"
import { LoadingPanel } from "@/components/load-boundary"
import { api, Field, FormError, SaveBar, useLoad, useSubmit, UserDialog } from "@/components/site-users/parts"
import type { SiteGroup } from "@/components/site-users/types"
import { parseAmount, usd } from "@/components/site-users/utils"
import { errorText } from "@/components/sub2api/shared"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { dateTime, relativeTime } from "@/lib/format"
import { useRefreshTick, useTriggerRefresh } from "@/lib/refresh-context"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"

const VIEWS = [["pending", "待处理"], ["handled", "已处理"], ["skipped", "不用补"]] as const
type View = (typeof VIEWS)[number][0]

const EMPTY: Record<View, [title: string, note?: string]> = {
  pending: ["没有要处理的", "发现新的会在这里列出来，并在右下角提醒。"],
  handled: ["还没有处理过", "补过钱或忽略的会放到这里。"],
  skipped: ["没有别的大缓存写"],
}

const COLLAPSE_MS = 260

const credit = (e: CacheWrite, amount: number) => api.post<CacheWrite>(`/cache-writes/${e.id}/credit`, { amount })
const setIgnored = (e: CacheWrite, ignored: boolean) => api.put(`/cache-writes/${e.id}/ignored`, { ignored })

export default function CacheWritesPage() {
  const [params, setParams] = useSearchParams()
  const view: View = VIEWS.find(([id]) => id === params.get("view"))?.[0] ?? "pending"
  const list = useLoad<CacheWriteList>(`/cache-writes?view=${view}`)
  const groups = useLoad<SiteGroup[]>("/users-groups")
  const tick = useRefreshTick()
  const refresh = useTriggerRefresh()
  /** 正在填金额的那一笔，就地展开 */
  const [paying, setPaying] = useState<number | null>(null)
  /** 处理完、正在收起的 */
  const [leaving, setLeaving] = useState<ReadonlySet<number>>(new Set())
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [busyUser, setBusyUser] = useState<number | null>(null)
  const { confirm, dialog } = useConfirm()

  const { reload } = list
  useEffect(() => { if (tick > 0) reload() }, [tick]) // 跟着全局每 30 秒刷新一次
  /** 重新读列表，顺便让侧栏的数字跟着变 */
  const changed = () => { list.reload(); refresh() }
  // 新列表到了就不再收着：忽略的那笔会出现在「已处理」里
  useEffect(() => { setLeaving(new Set()) }, [list.data])
  /** 处理完的先平滑收起，再重新读 */
  const finish = (id: number) => {
    setPaying(null)
    setLeaving((s) => new Set(s).add(id))
    setTimeout(changed, COLLAPSE_MS)
  }

  // 切换标签时上一页的内容不能留着
  const [shownView, setShownView] = useState<View | null>(null)
  useEffect(() => { if (list.data) setShownView(view) }, [list.data])
  const items = shownView === view ? list.data?.items : undefined
  const settings = list.data?.settings

  if (list.error && !list.data) {
    return (
      <ErrorState title="大缓存写没有读到" error={list.error} onRetry={list.reload} action={<Button size="sm" variant="outline" asChild><Link to="/sub2api">检查连接</Link></Button>} />
    )
  }
  if (!list.data) return <LoadingPanel shape="table" />

  async function ignore(e: CacheWrite, ignored: boolean) {
    try {
      await setIgnored(e, ignored)
      toast.success(ignored ? "已忽略，可以在「已处理」里放回来" : "已放回待处理")
      finish(e.id)
    } catch (err) {
      toast.error(errorText(err))
      changed()
    }
  }

  /** 逐条补：每条在 sub2api 都有自己的余额记录，中途失败也知道补到了哪一条。 */
  async function creditAll(email: string, userID: number, rows: CacheWrite[], total: number) {
    const ok = await confirm({ title: `给 ${email} 补 ${usd(total)}？`, description: `一共 ${rows.length} 笔，会逐笔加到用户余额里。`, confirmLabel: `补 ${usd(total)}` })
    if (!ok) return
    setBusyUser(userID)
    let done = 0
    try {
      for (const row of rows) {
        await credit(row, amountOf(row))
        done++
      }
      toast.success(`已给 ${email} 补 ${usd(total)}`)
    } catch (err) {
      toast.error(`补了 ${done} 笔后停下了：${errorText(err)}`)
    } finally {
      setBusyUser(null)
      changed()
    }
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <Tabs value={view} onValueChange={(v) => setParams(v === "pending" ? {} : { view: v }, { replace: true })}>
          <TabsList>{VIEWS.map(([id, label]) => <TabsTrigger key={id} value={id}>{label}</TabsTrigger>)}</TabsList>
        </Tabs>
        <div className="ml-auto flex items-center gap-3">
          <WatchLine settings={settings ?? null} groups={groups.data ?? []} />
          <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}><Settings2 className="size-3.5" />设置</Button>
        </div>
      </div>

      {list.error ? <p role="alert" className="rounded-lg border border-amber-300 px-3 py-2 text-sm dark:border-amber-800">刷新失败：{list.error}</p> : null}
      {settings?.error ? <p role="alert" className="rounded-lg border border-amber-300 px-3 py-2 text-sm dark:border-amber-800">最近一次检查失败，会自动重试：{settings.error}</p> : null}
      {settings && settings.groups.length === 0 ? <p className="rounded-lg border px-3 py-2 text-sm">还没选要盯的分组，点「设置」选一下。</p> : null}

      {!items ? <LoadingPanel shape="table" /> : items.length === 0 ? (
        <Panel><EmptyState icon={view === "pending" ? CircleCheck : undefined} title={EMPTY[view][0]}>{EMPTY[view][1]}</EmptyState></Panel>
      ) : view === "pending" ? byUser(items).map((g) => (
        <Panel key={g.user_id}>
          <header className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b px-5 py-3">
            <div className="min-w-0">
              <h2 className="text-[15px] font-semibold break-all">
                <Link to={`/sub2api/users?q=${encodeURIComponent(g.email)}`} className="hover:underline">{g.email}</Link>
              </h2>
              <p className="text-xs text-muted-foreground">编号 {g.user_id}，{g.items.length} 笔</p>
            </div>
            <Button className="ml-auto" disabled={busyUser !== null} onClick={() => void creditAll(g.email, g.user_id, g.items, g.total)}>
              {busyUser === g.user_id ? "正在补…" : `全部补 ${usd(g.total)}`}
            </Button>
          </header>
          <ul className="divide-y">
            {g.items.map((e) => (
              <Row key={e.id} item={e} leaving={leaving.has(e.id)} form={paying === e.id ? <CreditForm item={e} onClose={() => setPaying(null)} onDone={() => finish(e.id)} onFailed={changed} /> : null}>
                <Button size="sm" variant="outline" aria-expanded={paying === e.id} disabled={busyUser !== null} onClick={() => setPaying(paying === e.id ? null : e.id)}>{e.status === "crediting" ? "重试" : "补"} {usd(amountOf(e))}</Button>
                {e.status === "pending" ? <Button size="sm" variant="ghost" disabled={busyUser !== null} onClick={() => void ignore(e, true)}>忽略</Button> : null}
              </Row>
            ))}
          </ul>
        </Panel>
      )) : (
        <Panel>
          <ul className="divide-y">
            {items.map((e) => (
              <Row key={e.id} item={e} showUser leaving={leaving.has(e.id)} form={paying === e.id ? <CreditForm item={e} onClose={() => setPaying(null)} onDone={() => finish(e.id)} onFailed={changed} /> : null}>
                {e.status === "credited" ? <span className={cn("text-sm font-medium tabular-nums", SOFT.emerald.text)}>已补 {usd(e.credited)}</span> : null}
                {e.status === "ignored" ? <><span className="text-sm text-muted-foreground">已忽略</span><Button size="sm" variant="ghost" onClick={() => void ignore(e, false)}>放回来</Button></> : null}
                {e.status === "skipped" ? <Button size="sm" variant="ghost" aria-expanded={paying === e.id} onClick={() => setPaying(paying === e.id ? null : e.id)}>还是要补</Button> : null}
              </Row>
            ))}
          </ul>
        </Panel>
      )}

      {settingsOpen && list.data ? (
        <SettingsDialog settings={settings ?? { groups: [], min_tokens: 100_000 }} groups={groups.data ?? []} onClose={() => setSettingsOpen(false)} onSaved={changed} />
      ) : null}
      {dialog}
    </div>
  )
}

function WatchLine({ settings, groups }: { settings: CacheWriteSettings | null; groups: SiteGroup[] }) {
  if (!settings) return <span className="text-xs text-muted-foreground">第一次检查还没跑完，稍等一分钟</span>
  const names = settings.groups.map((id) => groups.find((g) => g.id === id)?.name ?? `分组 ${id}`).join("、")
  return (
    <span className="text-xs text-muted-foreground">
      {names ? `盯着 ${names}，` : ""}一次写 {tokens(settings.min_tokens)} token 以上，{settings.scanned_at ? `${relativeTime(settings.scanned_at)}检查过` : "正在重新检查"}
    </span>
  )
}

const VERDICT_TONE = { switch: SOFT.rose.badge, maybe: SOFT.amber.badge, changed: SOFT.slate.badge, shrunk: SOFT.slate.badge, expired: SOFT.slate.badge, new: SOFT.slate.badge }

/** form 有内容时在这一行下面展开；leaving 时整行收起。 */
function Row({ item: e, showUser, leaving, form, children }: { item: CacheWrite; showUser?: boolean; leaving: boolean; form: React.ReactNode; children: React.ReactNode }) {
  return (
    <li data-cache-write={e.id} inert={leaving} className={cn("grid transition-[grid-template-rows,opacity] duration-[250ms]", leaving ? "grid-rows-[0fr] opacity-0" : "grid-rows-[1fr]")}>
      <div className="min-h-0 overflow-hidden">
      <div className={cn("flex flex-wrap items-center gap-x-5 gap-y-2 px-5 py-3 transition-colors duration-150", form && "bg-muted/40")}>
      <div className="min-w-0 flex-1 basis-72">
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
          <span className={cn("rounded-md border px-1.5 text-xs leading-5 font-medium", VERDICT_TONE[e.verdict])}>{VERDICT_LABEL[e.verdict]}</span>
          <span className="tabular-nums">{dateTime(e.occurred_at)}</span>
          <span className="text-muted-foreground">{e.model}</span>
          {showUser ? <Link to={`/sub2api/users?q=${encodeURIComponent(e.user_email)}`} className="break-all hover:underline">{e.user_email}</Link> : null}
        </p>
        <p className="mt-1 text-[13px] leading-5 text-muted-foreground">{explain(e)}</p>
        {e.subscription ? <p className="text-[13px] text-muted-foreground">这个用户走订阅额度，没有扣余额。</p> : null}
        {e.status === "crediting" ? <p className={cn("text-[13px]", SOFT.amber.text)}>上次没收到结果，可能已经补上了。点重试会先核对余额记录，不会重复补。</p> : null}
        {e.error && e.status !== "credited" ? <p className={cn("text-[13px] break-words", SOFT.rose.text)}>{e.error}</p> : null}
      </div>
      <p className="text-xs text-muted-foreground sm:text-right">这次写缓存扣了<br /><span className="text-sm text-foreground tabular-nums">{usd(e.charged)}</span></p>
      <div className="ml-auto flex min-w-36 items-center justify-end gap-1">{children}</div>
      </div>
      {form}
      </div>
    </li>
  )
}

/** 就地确认：金额能改，按下「补」才真的加钱。 */
function CreditForm({ item, onClose, onDone, onFailed }: { item: CacheWrite; onClose: () => void; onDone: () => void; onFailed: () => void }) {
  const retry = item.status === "crediting"
  const [amount, setAmount] = useState(amountOf(item) > 0 ? amountOf(item).toFixed(2) : "")
  const { busy, error, setError, run } = useSubmit()
  const value = parseAmount(amount)

  function submit(event: FormEvent) {
    event.preventDefault()
    if (!value) return setError("请填写大于 0 的金额")
    void run(async () => {
      try {
        const saved = await credit(item, value)
        toast.success(`已给 ${item.user_email} 补 ${usd(saved.credited)}`)
      } catch (err) {
        onFailed()
        throw err
      }
      onDone()
    })
  }

  return (
    <form onSubmit={submit} aria-label={`给 ${item.user_email} 补余额`} onKeyDown={(e) => { if (e.key === "Escape" && !busy) onClose() }}
      className="flex flex-wrap items-end gap-x-4 gap-y-3 bg-muted/40 px-5 pt-1 pb-4 animate-in fade-in-0 slide-in-from-top-1 duration-200">
      <p className="basis-full text-[13px] text-muted-foreground">
        写缓存扣了 {usd(item.charged)}，其中 {tokens(item.lost_tokens)} token 本来只要读，多扣了 <span className="font-medium text-foreground tabular-nums">{usd(item.suggested)}</span>。
        {retry ? "上次没收到结果，只能按原来的金额重试。" : "会加到余额里，余额记录注明是缓存补偿。"}
      </p>
      <label htmlFor="cw-amount" className="flex items-center gap-2 text-sm">补给 <span className="max-w-60 truncate font-medium">{item.user_email}</span> 美元
        <Input id="cw-amount" inputMode="decimal" autoFocus autoComplete="off" className="w-28 bg-card tabular-nums" disabled={retry || busy} value={amount} onChange={(e) => { setAmount(e.target.value); setError(null) }} />
      </label>
      <div className="flex gap-2">
        <Button type="submit" disabled={busy}>{busy ? <Loader2 className="size-4 animate-spin" /> : null}{value ? `确认补 ${usd(value)}` : "确认补"}</Button>
        <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>取消</Button>
      </div>
      <FormError>{error}</FormError>
    </form>
  )
}

function SettingsDialog({ settings, groups, onClose, onSaved }: { settings: CacheWriteSettings; groups: SiteGroup[]; onClose: () => void; onSaved: () => void }) {
  const [picked, setPicked] = useState(new Set(settings.groups))
  const [min, setMin] = useState(String(settings.min_tokens / 10_000))
  const { busy, error, run } = useSubmit()
  // 只有 Claude 会按写入缓存收钱；已经选了的不管什么平台都列出来，免得取消不掉
  const options = groups.filter((g) => (g.platform === "anthropic" && g.active) || picked.has(g.id))
  const toggle = (id: number) => setPicked((s) => { const next = new Set(s); if (!next.delete(id)) next.add(id); return next })

  function submit(event: FormEvent) {
    event.preventDefault()
    void run(async () => {
      await api.put("/cache-writes/settings", { groups: [...picked], min_tokens: Math.round(Number(min) * 10_000) || 0 })
      toast.success("已保存，最近 7 天也重新看了一遍")
      onSaved()
      onClose()
    })
  }

  return (
    <UserDialog title="大缓存写设置" description="改完会重新看最近 7 天，已经处理过的不受影响。" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <fieldset className="space-y-1">
          <legend className="mb-1.5 text-sm font-medium">盯哪些分组</legend>
          {options.map((g) => (
            <label key={g.id} className="flex min-h-9 cursor-pointer items-center gap-2.5 text-sm">
              <Checkbox checked={picked.has(g.id)} onCheckedChange={() => toggle(g.id)} />{g.name}
            </label>
          ))}
          {options.length === 0 ? <p className="text-sm text-muted-foreground">没有 Claude 分组</p> : null}
        </fieldset>
        <Field id="cw-min" label="一次写多少才算大（万 token）" hint="一般 10 万就够；调低会多出很多几毛钱的。">
          <Input id="cw-min" inputMode="decimal" className="tabular-nums" value={min} onChange={(e) => setMin(e.target.value)} />
        </Field>
        <FormError>{error}</FormError>
        <SaveBar busy={busy} onClose={onClose} />
      </form>
    </UserDialog>
  )
}
