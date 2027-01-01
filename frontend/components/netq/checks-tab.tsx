import { useState, type FormEvent, type ReactNode } from "react"
import { ChevronRight, Copy, Settings2, Stethoscope } from "lucide-react"
import { toast } from "sonner"
import { EmptyState } from "@/components/empty-state"
import { Fresh, LoadingPanel } from "@/components/load-boundary"
import { Pick } from "@/components/site-users/parts"
import { DETAIL_TRIGGER, SplitDetail } from "@/components/split-detail"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Panel } from "@/components/ui/panel"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import { copyText } from "@/lib/clipboard"
import { relativeTime } from "@/lib/format"
import { useNetq } from "@/lib/queries"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import { Problem } from "./parts"
import {
  beijingTime, checkFinding, checksVerdict, ms, neighbour, PICK_LABEL,
  type CheckCommand, type CheckRow, type Checks, type CheckSettings, type EntryPick, type UserLine,
} from "./utils"

const DAYS = [["14", "近 14 天"], ["30", "近 30 天"], ["90", "近 90 天"]] as const
const message = (e: unknown) => (e instanceof Error ? e.message : "没有成功")

/** 从用户那边测：打开门户时自动测的，和用户跑诊断命令测的。回答「他该走哪个入口」。 */
export function ChecksTab({ open, onOpen }: { open: string; onOpen: (id: string) => void }) {
  const [days, setDays] = useState("14")
  const { data, error, stale, refetch } = useNetq<Checks>(`checks?days=${days}`)
  const settings = useNetq<CheckSettings>("check-settings")
  const [dialog, setDialog] = useState<"settings" | "command" | null>(null)
  if (!data || !settings.data) return error || settings.error ? <Problem error={error ?? settings.error!} /> : <LoadingPanel />

  const on = settings.data.enabled
  const row = data.list.find((r) => String(r.id) === open)
  const move = (step: 1 | -1) => { const next = neighbour(data.list.map((r) => String(r.id)), open, step); if (next) onOpen(next) }
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <div className="flex flex-wrap items-center gap-2">
        <Pick label="时间范围" className="w-36" value={days} onChange={setDays} options={DAYS} />
        <div className="ml-auto flex gap-2">
          <Button variant="outline" onClick={() => setDialog("settings")}><Settings2 className="size-4" />设置</Button>
          <Button disabled={!on} onClick={() => setDialog("command")}><Stethoscope className="size-4" />生成诊断命令</Button>
        </div>
      </div>

      {!on && data.list.length === 0 ? (
        <Panel>
          <EmptyState title="从用户那边测速还没开启" action={<Button size="sm" onClick={() => setDialog("settings")}>填写地址并开启</Button>}>
            开启后，用户打开门户时会在后台测一下两个入口各要多久，每人每天最多一次。也可以生成一行命令，发给说「卡」的用户。
          </EmptyState>
        </Panel>
      ) : (
        <SplitDetail open={!!row} title={row ? row.email || "这次测速" : ""} onClose={() => onOpen("")} onMove={data.list.length > 1 ? move : undefined} detail={row ? <CheckDetailView row={row} /> : null}>
          <Fresh stale={stale} className="space-y-4">
            <Panel className="p-6 shadow-md">
              <p data-verdict className="text-[17px] leading-snug font-semibold text-pretty">{checksVerdict(data)}</p>
              <p className="mt-2 text-sm text-muted-foreground">一个人至少测过 {data.needs[0]} 次、一家运营商至少 {data.needs[1]} 个人，并且七成以上结果一致，才给推荐。</p>
              {data.carriers.length > 0 ? <ul className="mt-5 space-y-4">{data.carriers.map((c) => <Versus key={c.isp} name={c.isp} note={`${c.users} 人，${c.checks} 次`} main={c.main} direct={c.direct} pick={c.pick} />)}</ul> : null}
            </Panel>

            {data.people.length > 0 ? (
              <Panel title="每个用户该走哪个" hint="按他自己测的">
                <ul className="divide-y divide-border">
                  {data.people.map((p) => (
                    <li key={`${p.user_id}-${p.isp}`} className="px-5 py-3.5"><Versus name={p.email || `编号 ${p.user_id}`} note={`${p.place}，${p.checks} 次，${relativeTime(new Date(p.last_at).toISOString())}`} main={p.main} direct={p.direct} pick={p.pick} /></li>
                  ))}
                </ul>
              </Panel>
            ) : null}

            <Panel title="测速记录" hint={data.list.length > 0 ? "点一行看细节" : undefined}>
              {data.list.length === 0 ? <EmptyState compact title="还没有人测过">用户打开门户时会自动测，一天内陆续有结果。</EmptyState> : (
                <ul className="divide-y divide-border">
                  {data.list.map((r) => (
                    <li key={r.id}>
                      <button type="button" {...DETAIL_TRIGGER} data-check={r.id} aria-expanded={r === row} onClick={() => onOpen(r === row ? "" : String(r.id))}
                        className={cn("group flex w-full cursor-pointer flex-wrap items-center gap-x-5 gap-y-1 px-5 py-3 text-left text-sm outline-none transition-colors hover:bg-muted/40 focus-visible:bg-muted/60", r === row && "bg-muted")}>
                        <span className="min-w-0 flex-1 basis-52">
                          <span className="block truncate font-medium">{r.email || `编号 ${r.user_id}`}</span>
                          <span className="block text-[13px] text-muted-foreground">{r.place}，{beijingTime(r.at)}，{r.source === "cmd" ? `诊断命令 ${r.code}` : "网页自动"}</span>
                        </span>
                        <span className="text-muted-foreground">主入口 <b className="font-medium text-foreground tabular-nums">{say(r.main)}</b></span>
                        <span className="text-muted-foreground">直连 <b className="font-medium text-foreground tabular-nums">{say(r.direct)}</b></span>
                        <ChevronRight aria-hidden className="size-4 text-muted-foreground opacity-40 transition-[opacity,translate] duration-150 group-hover:translate-x-0.5 group-hover:opacity-100 max-sm:hidden" />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
          </Fresh>
        </SplitDetail>
      )}

      {dialog === "settings" ? <SettingsDialog settings={settings.data} onClose={() => setDialog(null)} onSaved={() => { settings.refetch(); refetch() }} /> : null}
      {dialog === "command" ? <CommandDialog onClose={() => setDialog(null)} /> : null}
    </>
  )
}

const say = (v: number) => (v > 0 ? ms(v) : "连不上")

const TONE: Record<EntryPick, string> = { main: SOFT.emerald.badge, direct: SOFT.emerald.badge, same: SOFT.slate.badge, unsure: SOFT.slate.badge }

/** 两个入口并排比，快的那条是深色。 */
function Versus({ name, note, main, direct, pick }: { name: string; note: string; main: number; direct: number; pick: EntryPick }) {
  const most = Math.max(main, direct, 1)
  return (
    <div className="grid items-center gap-x-6 gap-y-2 md:grid-cols-[15rem_minmax(0,1fr)_5.5rem]">
      <p className="min-w-0"><span className="block truncate text-sm font-medium">{name}</span><span className="block text-xs text-muted-foreground">{note}</span></p>
      <div className="space-y-1.5">
        {([["主入口", main, direct], ["直连", direct, main]] as const).map(([label, v, other]) => (
          <p key={label} className="grid grid-cols-[3.25rem_minmax(0,1fr)_5rem] items-center gap-3 text-sm">
            <span className="text-muted-foreground">{label}</span>
            <span className="h-2.5 overflow-hidden rounded bg-muted"><span className={cn("block h-full rounded transition-[width] duration-400", v > 0 && (other === 0 || v <= other) ? "bg-foreground" : "bg-foreground/35")} style={{ width: `${(v / most) * 100}%` }} /></span>
            <span className="text-right tabular-nums">{say(v)}</span>
          </p>
        ))}
      </div>
      <span className={cn("justify-self-start rounded-md border px-1.5 text-xs leading-5 font-medium whitespace-nowrap md:justify-self-end", TONE[pick])}>{PICK_LABEL[pick]}</span>
    </div>
  )
}

function CheckDetailView({ row: r }: { row: CheckRow }) {
  const d = r.detail
  const finding = checkFinding(r)
  const entries = [["main", "主入口"], ["direct", "直连"]] as const
  return (
    <div className="space-y-5 px-5 pb-5 text-sm">
      <p className="text-muted-foreground">{[r.place, r.route_name && `主入口从${r.route_name}进`, d?.os, r.source === "cmd" ? `诊断命令 ${r.code}` : "网页自动测", beijingTime(r.at)].filter(Boolean).join("，")}</p>
      {finding ? <p className="rounded-lg bg-warning/[0.08] px-3 py-2 font-medium">{finding}</p> : null}
      <table className="w-full tabular-nums">
        <thead><tr className="text-left text-xs text-muted-foreground"><th className="pb-2 font-normal" /><th className="pb-2 text-right font-normal">主入口</th><th className="pb-2 text-right font-normal">直连</th></tr></thead>
        <tbody>
          <Line label="一个来回" values={entries.map(([k]) => say(r[k]))} strong />
          <Line label="第一次连上" values={entries.map(([k]) => (d && d[k].cold > 0 ? ms(d[k].cold) : "—"))} />
          <Line label="没通的次数" values={entries.map(([k]) => String(d?.[k].fails ?? 0))} />
          {d?.steps && Object.keys(d.steps).length > 0 ? (
            <>
              <Line label="解析域名" values={entries.map(([k]) => step(d.steps?.[k]?.dns))} />
              <Line label="建立连接" values={entries.map(([k]) => step(d.steps?.[k]?.connect))} />
              <Line label="加密握手" values={entries.map(([k]) => step(d.steps?.[k]?.tls))} />
            </>
          ) : null}
          {d?.ping && Object.keys(d.ping).length > 0 ? <Line label="ping 丢包" values={entries.map(([k]) => { const p = d.ping?.[k]; return !p ? "—" : p.loss >= 100 ? "不回应" : `${p.loss}%` })} /> : null}
        </tbody>
      </table>
      {d?.trace && d.trace.length > 0 ? (
        <div>
          <h3 className="font-semibold">到直连入口经过的路由</h3>
          <pre className="mt-2 overflow-x-auto rounded-lg bg-muted/60 p-3 font-mono text-xs leading-5">{d.trace.join("\n")}</pre>
        </div>
      ) : null}
    </div>
  )
}

const step = (v?: number) => (v === undefined ? "—" : v < 1 ? "不到 1 毫秒" : ms(v))

function Line({ label, values, strong }: { label: string; values: string[]; strong?: boolean }) {
  return <tr className="border-t border-border"><td className="py-2 text-muted-foreground">{label}</td>{values.map((v, i) => <td key={i} className={cn("py-2 text-right", strong && "font-semibold")}>{v}</td>)}</tr>
}

function Field({ id, label, hint, children }: { id: string; label: string; hint?: string; children: ReactNode }) {
  return <div className="space-y-1.5"><Label htmlFor={id}>{label}</Label>{children}{hint ? <p className="text-xs leading-5 text-muted-foreground">{hint}</p> : null}</div>
}

function SettingsDialog({ settings, onClose, onSaved }: { settings: CheckSettings; onClose: () => void; onSaved: () => void }) {
  const [form, setForm] = useState(settings)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const set = (key: keyof CheckSettings) => (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value })
  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await apiFetch("/netq/check-settings", { method: "PUT", body: JSON.stringify(form) })
      toast.success(form.enabled ? "已开启，一天内用户打开门户时会陆续测到" : "已保存，没有开启")
      onSaved()
      onClose()
    } catch (err) {
      setError(message(err))
      setBusy(false)
    }
  }
  return (
    <Dialog open onOpenChange={(v) => { if (!v) onClose() }}>
      <DialogContent>
        <DialogHeader><DialogTitle>从用户那边测速</DialogTitle><DialogDescription>只测网络，不记录用户在做什么。用户可以在门户的设置里关掉。</DialogDescription></DialogHeader>
        <form onSubmit={submit} className="space-y-4">
          <label className="flex items-center justify-between gap-4 text-sm font-medium">开启<Switch checked={form.enabled} onCheckedChange={(enabled) => setForm({ ...form, enabled })} /></label>
          <Field id="check-main" label="主入口"><Input id="check-main" placeholder="https://api.example.com" value={form.main_url} onChange={set("main_url")} /></Field>
          <Field id="check-direct" label="直连入口" hint="只告诉登录了的用户和拿到诊断命令的人，不会写在网页里。"><Input id="check-direct" placeholder="https://direct.example.com" value={form.direct_url} onChange={set("direct_url")} /></Field>
          <Field id="check-portal" label="门户地址" hint="诊断命令从这里下载。"><Input id="check-portal" placeholder="https://hub.example.com" value={form.portal_url} onChange={set("portal_url")} /></Field>
          {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
          <DialogFooter><Button type="button" variant="ghost" onClick={onClose}>取消</Button><Button type="submit" disabled={busy}>保存</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function CommandDialog({ onClose }: { onClose: () => void }) {
  const users = useNetq<UserLine[]>("users?hours=720").data ?? []
  const known = [...new Map(users.filter((u) => u.user_id > 0).map((u) => [String(u.user_id), u.email || `编号 ${u.user_id}`])).entries()]
  const [who, setWho] = useState("")
  const [id, setID] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [command, setCommand] = useState<CheckCommand | null>(null)
  async function submit(e: FormEvent) {
    e.preventDefault()
    const user = Number(who || id)
    if (!Number.isInteger(user) || user <= 0) return setError("选一个用户，或填用户编号")
    setBusy(true)
    setError(null)
    try {
      setCommand(await apiFetch<CheckCommand>("/netq/check-command", { method: "POST", body: JSON.stringify({ user_id: user, email: known.find(([k]) => k === String(user))?.[1] ?? "" }) }))
    } catch (err) {
      setError(message(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open onOpenChange={(v) => { if (!v) onClose() }}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{command ? "把这行命令发给用户" : "生成诊断命令"}</DialogTitle>
          <DialogDescription>{command ? `他粘贴到终端里回车，大约一分钟。结果会出现在「测速记录」里，编号 ${command.code}。命令 24 小时内有效。` : "给说「卡」的用户。只测网络，不读他的文件，也不用密码。"}</DialogDescription>
        </DialogHeader>
        {command ? (
          <div className="space-y-4">
            <CommandLine label="macOS 或 Linux" hint="打开「终端」" text={command.shell} />
            <CommandLine label="Windows" hint="打开「PowerShell」" text={command.powershell} />
            <DialogFooter><Button onClick={onClose}>完成</Button></DialogFooter>
          </div>
        ) : (
          <form onSubmit={submit} className="space-y-4">
            {known.length > 0 ? <Field id="check-who" label="用户"><Pick id="check-who" value={who} onChange={(v) => { setWho(v); setID("") }} empty="选一个最近用过的" options={known} /></Field> : null}
            <Field id="check-id" label={known.length > 0 ? "或者填用户编号" : "用户编号"}><Input id="check-id" inputMode="numeric" value={id} onChange={(e) => { setID(e.target.value); setWho("") }} /></Field>
            {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
            <DialogFooter><Button type="button" variant="ghost" onClick={onClose}>取消</Button><Button type="submit" disabled={busy}>生成</Button></DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}

function CommandLine({ label, hint, text }: { label: string; hint: string; text: string }) {
  return (
    <div>
      <p className="text-sm font-medium">{label}<span className="ml-2 font-normal text-muted-foreground">{hint}</span></p>
      <div className="mt-1.5 flex items-start gap-2 rounded-lg bg-muted px-3 py-2">
        <code className="min-w-0 flex-1 font-mono text-[13px] leading-6 break-all">{text}</code>
        <Button size="icon-sm" variant="ghost" aria-label={`复制 ${label} 的命令`} onClick={() => void copyText(text).then(() => toast.success("已复制"), () => toast.error("没有复制成功，请手动选中"))}><Copy className="size-4" /></Button>
      </div>
    </div>
  )
}
