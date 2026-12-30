import { useState, type FormEvent } from "react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { dateTime, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { api, Field, FormError, Loading, Pick, SaveBar, useLoad, useSubmit, UserDialog } from "./parts"
import type { Paged, SiteGroup, SiteKey, SiteUser } from "./types"
import { accessForm, accessPatch, platformName, usableGroups, usd } from "./utils"

/** 能用哪些分组、专属倍率 */
export function AccessDialog({ user, groups, onClose, onSaved, onReplace }: { user: SiteUser; groups: SiteGroup[]; onClose: () => void; onSaved: () => void; onReplace: (group: SiteGroup) => void }) {
  const [form, setForm] = useState(() => accessForm(user, groups))
  const { busy, error, setError, run } = useSubmit()
  const usable = usableGroups(groups)
  const sections = [
    { title: "专属分组", hint: "勾选后这个用户才能看到和使用。", list: usable.filter((g) => g.is_exclusive), locked: false },
    { title: "公开分组", hint: form.restrict ? "只能用勾选的。" : "所有人都能用。", list: usable.filter((g) => !g.is_exclusive), locked: !form.restrict },
  ]

  function submit(event: FormEvent) {
    event.preventDefault()
    const result = accessPatch(user, groups, form)
    if ("error" in result) return setError(result.error)
    if (Object.keys(result.patch).length === 0) return onClose()
    void run(async () => {
      await api.put(`/users/${user.id}`, result.patch)
      toast.success("已保存，马上生效")
      onSaved()
      onClose()
    })
  }

  return (
    <UserDialog title="分组和专属倍率" user={user} wide onClose={onClose}>
      <form onSubmit={submit} className="space-y-6">
        {sections.map((s) => (
          <section key={s.title}>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h3 className="text-sm font-semibold">{s.title}</h3>
              <p className="text-xs text-muted-foreground">{s.hint}</p>
              {s.title === "公开分组" ? (
                <label className="ml-auto flex cursor-pointer items-center gap-2 text-sm">
                  只允许勾选的
                  <Switch checked={form.restrict} onCheckedChange={(restrict) => setForm((f) => ({
                    ...f, restrict,
                    // 关掉限制时全部勾回，看到的就是实际效果
                    selected: restrict ? f.selected : new Set([...f.selected, ...usable.filter((g) => !g.is_exclusive).map((g) => g.id)]),
                  }))} />
                </label>
              ) : null}
            </div>
            {s.list.length === 0 ? <p className="mt-3 text-sm text-muted-foreground">没有</p> : (
              <ul className="mt-2 divide-y divide-border">
                {s.list.map((g) => {
                  const on = form.selected.has(g.id)
                  const granted = g.is_exclusive && (user.allowed_groups ?? []).includes(g.id)
                  return (
                    <li key={g.id} className="flex items-center gap-3 py-2.5">
                      <label className={cn("flex min-w-0 flex-1 items-center gap-3", s.locked ? "cursor-default" : "cursor-pointer")}>
                        <Checkbox checked={on} disabled={s.locked} onCheckedChange={(v) => setForm((f) => {
                          const selected = new Set(f.selected)
                          if (v) selected.add(g.id)
                          else selected.delete(g.id)
                          return { ...f, selected }
                        })} />
                        <span className="min-w-0">
                          <span className="block truncate text-sm font-medium">{g.name}</span>
                          <span className="block text-xs text-muted-foreground">{platformName(g.platform)} · 默认 ×{g.rate_multiplier}</span>
                        </span>
                      </label>
                      {granted ? <Button type="button" size="sm" variant="ghost" onClick={() => onReplace(g)}>替换</Button> : null}
                      <Input aria-label={`${g.name} 的专属倍率`} inputMode="decimal" autoComplete="off" placeholder="默认倍率" className="h-9 w-28 text-right tabular-nums"
                        value={form.rates[g.id] ?? ""} onChange={(e) => { setForm((f) => ({ ...f, rates: { ...f.rates, [g.id]: e.target.value } })); setError(null) }} />
                    </li>
                  )
                })}
              </ul>
            )}
          </section>
        ))}
        <p className="text-xs leading-5 text-muted-foreground">右边填专属倍率，只对这个用户生效；清空就恢复默认倍率。订阅分组和停用的分组不在这里。</p>
        <FormError>{error}</FormError>
        <SaveBar busy={busy} onClose={onClose} />
      </form>
    </UserDialog>
  )
}

export function ReplaceGroupDialog({ user, from, groups, onClose, onSaved }: { user: SiteUser; from: SiteGroup; groups: SiteGroup[]; onClose: () => void; onSaved: () => void }) {
  const [to, setTo] = useState("")
  const { busy, error, setError, run } = useSubmit()
  const options = usableGroups(groups).filter((g) => g.is_exclusive && g.id !== from.id).map((g) => [String(g.id), `${g.name}（×${g.rate_multiplier}）`] as const)
  return (
    <UserDialog title="替换专属分组" user={user} description={`取消「${from.name}」的授权，改成下面这个，正在用它的密钥也一起换过去。`} onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => {
        e.preventDefault()
        if (!to) return setError("请选择要换成的分组")
        void run(async () => {
          const done = await api.post<{ migrated_keys: number }>(`/users/${user.id}/replace-group`, { from: from.id, to: Number(to) })
          toast.success(`已替换，换了 ${done.migrated_keys} 把密钥`)
          onSaved()
          onClose()
        })
      }}>
        {options.length === 0 ? <p className="text-sm text-muted-foreground">没有别的专属分组可以换。</p>
          : <Field id="r-to" label="换成"><Pick id="r-to" value={to} empty="请选择" options={options} onChange={(v) => { setTo(v); setError(null) }} /></Field>}
        <FormError>{error}</FormError>
        <SaveBar busy={busy} disabled={options.length === 0} label="替换" onClose={onClose} />
      </form>
    </UserDialog>
  )
}

const KEY_STATUS: Record<string, string> = { active: "可用", disabled: "已停用", inactive: "已停用", expired: "已过期", quota_exhausted: "额度用完" }
export function KeysDialog({ user, groups, onClose, onChanged }: { user: SiteUser; groups: SiteGroup[]; onClose: () => void; onChanged: () => void }) {
  const [page, setPage] = useState(1)
  const { data, error, reload } = useLoad<Paged<SiteKey>>(`/users/${user.id}/api-keys?page=${page}&page_size=20`)
  const { busy, error: failed, run } = useSubmit()
  const { confirm, dialog } = useConfirm()
  const pages = Math.max(1, Math.ceil((data?.total ?? 0) / 20))
  const allowed = new Set(user.allowed_groups ?? [])

  async function move(key: SiteKey, value: string) {
    const to = groups.find((g) => g.id === Number(value))
    const grant = to?.is_exclusive && !allowed.has(to.id)
    if (!(await confirm({
      title: `把「${key.name}」换到${to ? `「${to.name}」` : "未分组"}？`,
      description: to ? `马上按新分组的线路和价格计费。${grant ? "这是专属分组，会同时给这个用户授权。" : ""}` : "没有分组的密钥不能调用模型。",
      confirmLabel: "确定", destructive: !to,
    }))) return
    await run(async () => {
      await api.put(`/users/${user.id}/api-keys/${key.id}`, { group_id: Number(value || 0) })
      toast.success("已换分组")
      reload()
      onChanged()
    })
  }

  return (
    <UserDialog title="密钥" user={user} wide onClose={onClose}>
      {error ? <FormError>{error}</FormError> : !data ? <Loading /> : data.items.length === 0 ? <p className="py-10 text-center text-sm text-muted-foreground">还没有建过密钥</p> : (
        <ul className="divide-y divide-border">
          {data.items.map((k) => {
            const current = groups.find((g) => g.id === k.group_id)
            const limited = [["5 小时", k.usage_5h, k.rate_limit_5h], ["每天", k.usage_1d, k.rate_limit_1d], ["7 天", k.usage_7d, k.rate_limit_7d]].filter(([, , limit]) => Number(limit) > 0)
            // 当前分组已停用或是订阅分组时也要能看见
            const options = groups.filter((g) => (g.active && !g.subscription) || g.id === k.group_id).map((g) => [String(g.id), `${g.name}${g.active ? "" : "（已停用）"}`] as const)
            return (
              <li key={k.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
                <div className="min-w-0 flex-1 basis-60">
                  <p className="truncate text-sm font-medium">{k.name}<span className={cn("ml-2 text-xs font-normal", k.status === "active" ? "text-success" : "text-danger")}>{KEY_STATUS[k.status] ?? k.status}</span></p>
                  <p className="mt-0.5 text-xs text-muted-foreground"><code>{k.key}</code> · {dateTime(k.created_at)}创建 · {k.last_used_at ? `${relativeTime(k.last_used_at)}用过` : "没用过"}</p>
                  {k.quota ? <p className="mt-0.5 text-xs text-muted-foreground tabular-nums">额度 {usd(k.quota_used ?? 0)} / {usd(k.quota)}</p> : null}
                  {limited.length > 0 ? (
                    <p className="mt-0.5 text-xs text-muted-foreground tabular-nums">
                      {limited.map(([name, used, limit]) => `${name} ${usd(Number(used))} / ${usd(Number(limit))}`).join(" · ")}
                      <button type="button" className="ml-2 cursor-pointer underline underline-offset-4 hover:text-foreground" disabled={busy} onClick={async () => {
                        if (!(await confirm({ title: "清零限速用量？", description: `「${k.name}」这几个时间段的用量会从 0 重新算。`, confirmLabel: "清零" }))) return
                        await run(async () => { await api.put(`/users/${user.id}/api-keys/${k.id}`, { reset_rate_limit_usage: true }); toast.success("已清零"); reload() })
                      }}>清零</button>
                    </p>
                  ) : null}
                </div>
                <Pick label={`${k.name} 的分组`} className="w-52" value={k.group_id ? String(k.group_id) : ""} empty="未分组"
                  options={current || !k.group_id ? options : [[String(k.group_id), `分组 #${k.group_id}`] as const, ...options]} onChange={(v) => void move(k, v)} />
              </li>
            )
          })}
        </ul>
      )}
      <FormError>{failed}</FormError>
      {pages > 1 ? (
        <div className="flex items-center justify-center gap-3 text-sm">
          <Button size="sm" variant="outline" disabled={page <= 1} onClick={() => setPage(page - 1)}>上一页</Button>
          <span className="tabular-nums text-muted-foreground">{page} / {pages}</span>
          <Button size="sm" variant="outline" disabled={page >= pages} onClick={() => setPage(page + 1)}>下一页</Button>
        </div>
      ) : null}
      {dialog}
    </UserDialog>
  )
}
