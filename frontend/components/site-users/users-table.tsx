import { useBusy } from "@/lib/activity"
import { EmptyState, NoMatches } from "@/components/empty-state"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { ArrowDown, ArrowUp, ChevronsUpDown, Columns3, Filter, Loader2, MoreHorizontal, Plus, RefreshCw, Search, X } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useColumnVisibility } from "@/components/ui/column-visibility"
import { useConfirm } from "@/components/ui/confirm-dialog"
import {
  DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { errorText } from "@/components/sub2api/shared"
import type { ColumnDef } from "@/lib/column-visibility"
import { fullDateTime, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { AccessDialog, KeysDialog, ReplaceGroupDialog } from "./access"
import { BalanceDialog, BalanceHistoryDialog } from "./balance"
import { BlacklistDialog, BulkLimitsDialog } from "./bulk"
import { ChangeList } from "./changes"
import { api, Loading, Pick, StatusBadge, UserDialog } from "./parts"
import { QuotaDialog } from "./quota"
import type { AttributeDef, Paged, QuotaRow, SiteGroup, SiteUser, UserUsage } from "./types"
import { UserFormDialog } from "./user-form"
import { attributeText, filterCount, hasLimit, listQuery, multiValue, nextSort, PAGE_SIZES, platformName, usableGroups, usd, WINDOWS, type ListState } from "./utils"

const USAGE_PLATFORMS = ["anthropic", "openai", "gemini", "antigravity"]
/** 列的编号 → 能排序的字段。用量有「今日」和「30 天」两个 */
const SORTS: Record<string, [string, string][]> = {
  user: [["email", "邮箱"]], id: [["id", "编号"]], role: [["role", "角色"]], balance: [["balance", "余额"]], concurrency: [["concurrency", "并发"]], status: [["status", "状态"]],
  active: [["last_active_at", "最近活跃"]], used: [["last_used_at", "最近调用"]], created: [["created_at", "注册时间"]],
  usage: [["usage_today", "今日"], ["usage_total", "30 天"]],
  ...Object.fromEntries(USAGE_PLATFORMS.map((p) => [`usage_${p}`, [[`usage_${p}_today`, "今日"], [`usage_${p}_total`, "30 天"]]])),
}

type Open =
  | { kind: "create" | "blacklist" | "limits" }
  | { kind: "edit" | "add" | "subtract" | "history" | "access" | "keys" | "quota" | "changes"; user: SiteUser }
  | { kind: "replace"; user: SiteUser; from: SiteGroup }

interface Extra { usage?: { stats: Record<string, UserUsage> }; attributes?: { attributes: Record<string, Record<string, string>> } }

export function UsersTable({ state, onState, groups, attributes }: { state: ListState; onState: (next: ListState) => void; groups: SiteGroup[]; attributes: AttributeDef[] }) {
  const fields = useMemo(() => attributes.filter((a) => a.enabled), [attributes])
  const columns = useMemo<ColumnDef[]>(() => [
    { id: "id", label: "编号", hidden: true },
    { id: "notes", label: "备注", hidden: true },
    ...fields.map((a) => ({ id: `attr${a.id}`, label: a.name })),
    { id: "balance", label: "余额" },
    { id: "usage", label: "用量" },
    ...USAGE_PLATFORMS.map((p) => ({ id: `usage_${p}`, label: `${platformName(p)} 用量`, hidden: true })),
    { id: "quota", label: "平台额度", hidden: true },
    { id: "groups", label: "专属分组", hidden: true },
    { id: "subscriptions", label: "订阅", hidden: true },
    { id: "concurrency", label: "并发", hidden: true },
    { id: "role", label: "角色", hidden: true },
    { id: "status", label: "状态" },
    { id: "used", label: "最近调用" },
    { id: "active", label: "最近活跃", hidden: true },
    { id: "created", label: "注册时间" },
  ], [fields])
  const cols = useColumnVisibility("flow-router:site-users-columns", columns)
  const shown = columns.filter((c) => cols.visible[c.id])

  const [list, setList] = useState<Paged<SiteUser> | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [version, setVersion] = useState(0)
  const [extra, setExtra] = useState<Extra>({})
  const [quotas, setQuotas] = useState<Record<number, Partial<QuotaRow>[]>>({})
  const [selected, setSelected] = useState<Map<number, SiteUser>>(new Map())
  const [open, setOpen] = useState<Open | null>(null)
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [search, setSearch] = useState(state.search)
  const [working, setWorking] = useState<string | null>(null)
  const { confirm, dialog } = useConfirm()
  const reload = () => setVersion((v) => v + 1)
  const query = listQuery(state)
  useBusy(loading)

  useEffect(() => {
    const abort = new AbortController()
    setLoading(true)
    api.get<Paged<SiteUser>>(`/users?${query}`, abort.signal)
      .then((data) => { if (abort.signal.aborted) return; setList({ items: data.items ?? [], total: data.total }); setError(null) })
      .catch((e) => { if (!abort.signal.aborted) setError(errorText(e)) })
      .finally(() => { if (!abort.signal.aborted) setLoading(false) })
    return () => abort.abort()
  }, [query, version])

  // 用量、自定义字段、平台额度另外取，表格先显示出来
  const ids = list?.items.map((u) => u.id).join(",") ?? ""
  const wantUsage = shown.some((c) => c.id.startsWith("usage"))
  const wantAttributes = shown.some((c) => c.id.startsWith("attr"))
  const wantQuota = !!cols.visible.quota
  useEffect(() => {
    if (!ids || (!wantUsage && !wantAttributes)) return
    let live = true
    api.post<Extra>("/users-extra", { user_ids: ids.split(",").map(Number), usage: wantUsage, attributes: wantAttributes })
      .then((data) => live && setExtra(data)).catch((e) => live && toast.error(`用量没有读到：${errorText(e)}`))
    return () => { live = false }
  }, [ids, wantUsage, wantAttributes, version])
  useEffect(() => {
    if (!ids || !wantQuota) return
    let live = true
    void (async () => {
      const all = ids.split(",").map(Number)
      for (let i = 0; i < all.length && live; i += 6) { // sub2api 没有批量接口，一次取 6 个
        const part = await Promise.all(all.slice(i, i + 6).map((id) => api.get<{ platform_quotas: Partial<QuotaRow>[] | null }>(`/users/${id}/quotas`).then((q) => [id, q.platform_quotas ?? []] as const, () => null)))
        if (live) setQuotas((q) => ({ ...q, ...Object.fromEntries(part.filter((x) => x != null)) }))
      }
    })()
    return () => { live = false }
  }, [ids, wantQuota, version])

  // 停手一会儿再搜
  const typed = useRef(state.search)
  useEffect(() => { if (state.search !== typed.current) { typed.current = state.search; setSearch(state.search) } }, [state.search])
  useEffect(() => {
    if (search === typed.current) return
    const timer = setTimeout(() => { typed.current = search; onState({ ...state, search, page: 1 }) }, 350)
    return () => clearTimeout(timer)
  }, [search, state])

  const pages = Math.max(1, Math.ceil((list?.total ?? 0) / state.size))
  useEffect(() => { if (list && list.total > 0 && state.page > pages) onState({ ...state, page: pages }) }, [list, pages])

  const active = filterCount(state)
  const filter = (patch: Partial<ListState>) => onState({ ...state, ...patch, page: 1 })
  const pageIDs = list?.items ?? []
  const allChecked = pageIDs.length > 0 && pageIDs.every((u) => selected.has(u.id))
  const toggle = (users: SiteUser[], on: boolean) => setSelected((old) => {
    const next = new Map(old)
    for (const u of users) if (on) next.set(u.id, u); else next.delete(u.id)
    return next
  })

  async function setStatus(user: SiteUser) {
    const off = user.status === "active"
    if (off && !(await confirm({ title: "停用这个用户？", description: `${user.email} 会马上不能登录和调用，余额和密钥保留，以后可以重新启用。`, confirmLabel: "停用", destructive: true }))) return
    try {
      await api.put(`/users/${user.id}`, { status: off ? "disabled" : "active" })
      toast.success(off ? "已停用" : "已启用")
      reload()
    } catch (e) {
      toast.error(errorText(e))
    }
  }

  async function remove(users: SiteUser[]) {
    const money = users.reduce((sum, u) => sum + Math.max(0, u.balance), 0)
    if (!(await confirm({
      title: users.length === 1 ? "删除这个用户？" : `删除 ${users.length} 个用户？`,
      description: `${users.length === 1 ? users[0].email : users.slice(0, 3).map((u) => u.email).join("、") + (users.length > 3 ? " 等" : "")} 的密钥会立即失效，不能恢复。${money > 0 ? `${users.length === 1 ? "账户" : "这些账户"}里还有 ${usd(money)} 余额。` : ""}`,
      confirmLabel: "删除", destructive: true,
    }))) return
    let done = 0
    const failed: string[] = []
    try {
      for (let i = 0; i < users.length; i += 20) {
        setWorking(`正在删除 ${i} / ${users.length}`)
        const part = users.slice(i, i + 20)
        for (const r of await api.post<{ id: number; error?: string }[]>("/users-delete", { user_ids: part.map((u) => u.id) })) {
          if (r.error) failed.push(`${users.find((u) => u.id === r.id)?.email}：${r.error}`)
          else { done++; setSelected((old) => { const next = new Map(old); next.delete(r.id); return next }) }
        }
      }
    } catch (e) {
      failed.push(errorText(e))
    } finally {
      setWorking(null)
    }
    if (done > 0) toast.success(`已删除 ${done} 个用户`)
    if (failed.length > 0) toast.error(failed.slice(0, 5).join("\n"), { duration: 12_000 })
    reload()
  }

  async function disableSelected() {
    const users = [...selected.values()]
    if (!(await confirm({ title: `停用 ${users.length} 个用户？`, description: "他们会马上不能登录和调用，余额和密钥保留，以后可以重新启用。管理员会自动跳过。", confirmLabel: "停用", destructive: true }))) return
    try {
      const { affected } = await api.post<{ affected: number }>("/users-disable", { user_ids: users.map((u) => u.id) })
      toast.success(`已停用 ${affected} 个用户`)
      setSelected(new Map())
      reload()
    } catch (e) {
      toast.error(errorText(e))
    }
  }

  const cell = (id: string, u: SiteUser): ReactNode => {
    if (id.startsWith("attr")) {
      const def = fields.find((a) => `attr${a.id}` === id)
      const text = def ? attributeText(def, extra.attributes?.attributes?.[u.id]?.[def.id]) : ""
      return text ? <span className="block max-w-48 truncate" title={text}>{text}</span> : <Dash />
    }
    if (id.startsWith("usage")) {
      const all = extra.usage?.stats?.[u.id]
      if (!extra.usage) return <Dash />
      const s = id === "usage" ? all : all?.by_platform?.find((p) => p.platform === id.slice(6))
      if (!s || (!s.today_actual_cost && !s.total_actual_cost)) return <Dash />
      return <div className="text-right tabular-nums"><div>{usd(s.today_actual_cost)}</div><div className="text-xs text-muted-foreground">30 天 {usd(s.total_actual_cost)}</div></div>
    }
    switch (id) {
      case "id": return <span className="tabular-nums text-muted-foreground">{u.id}</span>
      case "notes": return u.notes ? <span className="block max-w-56 truncate" title={u.notes}>{u.notes}</span> : <Dash />
      case "balance": return (
        <button type="button" title="查看余额记录" onClick={() => setOpen({ kind: "history", user: u })} className="cursor-pointer rounded-md text-right tabular-nums underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring">
          <span className={cn("font-medium", u.balance <= 0 && "text-muted-foreground")}>{usd(u.balance)}</span>
          {u.frozen_balance ? <span className="block text-xs text-muted-foreground">冻结 {usd(u.frozen_balance)}</span> : null}
        </button>
      )
      case "quota": {
        const limited = (quotas[u.id] ?? []).filter(hasLimit)
        if (limited.length === 0) return <span className="text-muted-foreground">{quotas[u.id] ? "不限" : "—"}</span>
        return <div className="space-y-0.5 text-xs">{limited.map((q) => <div key={q.platform}>{platformName(q.platform ?? "")} {WINDOWS.filter(([w]) => q[`${w}_limit_usd`] != null).map(([w, n]) => `${n} ${usd(q[`${w}_usage_usd`] ?? 0)} / ${usd(q[`${w}_limit_usd`])}`).join("，")}</div>)}</div>
      }
      case "groups": {
        const own = usableGroups(groups).filter((g) => g.is_exclusive && (u.allowed_groups ?? []).includes(g.id))
        const rates = Object.keys(u.group_rates ?? {}).length
        if (own.length === 0 && rates === 0 && !u.restrict_public_groups) return <Dash />
        return (
          <button type="button" onClick={() => setOpen({ kind: "access", user: u })} className="flex max-w-64 cursor-pointer flex-wrap gap-1 text-left">
            {own.map((g) => <Badge key={g.id} variant="secondary">{g.name}</Badge>)}
            {rates > 0 ? <Badge variant="outline">{rates} 个专属倍率</Badge> : null}
            {u.restrict_public_groups ? <Badge variant="outline">限制公开分组</Badge> : null}
          </button>
        )
      }
      case "subscriptions": {
        const subs = (u.subscriptions ?? []).filter((s) => s.status === "active")
        return subs.length === 0 ? <Dash /> : <div className="space-y-0.5 text-xs">{subs.map((s) => <div key={s.id}>{s.group?.name ?? `分组 #${s.group_id}`}{s.expires_at ? <span className="text-muted-foreground"> · 剩 {Math.max(0, Math.ceil((new Date(s.expires_at).getTime() - Date.now()) / 86_400_000))} 天</span> : null}</div>)}</div>
      }
      case "concurrency": return <span className="tabular-nums">{u.current_concurrency ?? 0} / {u.concurrency || "不限"}{u.rpm_limit ? <span className="block text-xs text-muted-foreground">每分钟 {u.rpm_limit}</span> : null}</span>
      case "role": return u.role === "admin" ? <Badge>管理员</Badge> : <span className="text-muted-foreground">普通用户</span>
      case "status": return <StatusBadge user={u} />
      case "used": return <When at={u.last_used_at} />
      case "active": return <When at={u.last_active_at} />
      case "created": return <When at={u.created_at} />
    }
    return null
  }
  const right = (id: string) => id === "balance" || id.startsWith("usage")

  const menu = (u: SiteUser) => (
    <DropdownMenu>
      <DropdownMenuTrigger asChild><Button variant="ghost" size="icon" className="size-9" aria-label={`${u.email} 的更多操作`}><MoreHorizontal className="size-4" /></Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        <DropdownMenuItem onSelect={() => setOpen({ kind: "edit", user: u })}>编辑资料</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setOpen({ kind: "access", user: u })}>分组和专属倍率</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setOpen({ kind: "keys", user: u })}>密钥</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setOpen({ kind: "quota", user: u })}>平台额度</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => setOpen({ kind: "add", user: u })}>充值</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setOpen({ kind: "subtract", user: u })}>扣款</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setOpen({ kind: "history", user: u })}>余额记录</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setOpen({ kind: "changes", user: u })}>修改记录</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={u.role === "admin" && u.status === "active"} onSelect={() => void setStatus(u)}>{u.status === "active" ? "停用" : "启用"}</DropdownMenuItem>
        <DropdownMenuItem disabled={u.role === "admin"} className="text-danger focus:text-danger" onSelect={() => void remove([u])}>删除</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )

  const filterFields = (
    <div className="grid gap-3 border-b border-border px-5 py-4 sm:grid-cols-2 lg:grid-cols-4">
      <Pick label="状态" value={state.status} empty="全部状态" options={[["active", "正常"], ["disabled", "已停用"]]} onChange={(status) => filter({ status })} />
      <Pick label="角色" value={state.role} empty="全部角色" options={[["user", "普通用户"], ["admin", "管理员"]]} onChange={(role) => filter({ role })} />
      <Pick label="专属分组授权" value={state.group} empty="全部专属授权" options={usableGroups(groups).filter((g) => g.is_exclusive).map((g) => [g.name, `有「${g.name}」授权`] as const)} onChange={(group) => filter({ group })} />
      <Pick label="密钥所在分组" value={state.keyGroup} empty="全部密钥分组" options={groups.map((g) => [String(g.id), `密钥在「${g.name}」${g.active ? "" : "（已停用）"}`] as const)} onChange={(keyGroup) => filter({ keyGroup })} />
      {fields.map((a) => {
        const value = state.attrs[a.id] ?? ""
        const put = (v: string) => { const attrs = { ...state.attrs }; if (v) attrs[a.id] = v; else delete attrs[a.id]; filter({ attrs }) }
        return a.type === "select" || a.type === "multi_select"
          ? <Pick key={a.id} label={a.name} value={a.type === "select" ? value : multiValue(value)[0] ?? value} empty={`全部${a.name}`} options={(a.options ?? []).map((o) => [o.value, `${a.name}：${o.label}`] as const)} onChange={put} />
          : <Input key={a.id} aria-label={a.name} placeholder={a.name} defaultValue={value} onBlur={(e) => e.target.value !== value && put(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") put(e.currentTarget.value) }} />
      })}
    </div>
  )

  return (
    <>
      <Panel>
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-5 py-3">
          <div className="relative min-w-0 flex-1 basis-56">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input type="search" aria-label="搜索用户" placeholder="搜索邮箱、用户名、备注" className="pl-9" value={search} onChange={(e) => setSearch(e.target.value)} />
          </div>
          <Button variant="outline" aria-expanded={filtersOpen} onClick={() => setFiltersOpen(!filtersOpen)}><Filter className="size-4" />筛选{active > 0 ? <Badge variant="secondary" className="px-1.5 tabular-nums">{active}</Badge> : null}</Button>
          <DropdownMenu>
            <DropdownMenuTrigger asChild><Button variant="outline" className="max-md:hidden"><Columns3 className="size-4" />显示列</Button></DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="max-h-[70vh] w-48 overflow-y-auto">
              {columns.map((c) => <DropdownMenuCheckboxItem key={c.id} checked={cols.visible[c.id]} onSelect={(e) => e.preventDefault()} onCheckedChange={(on) => (on ? cols.show(c.id) : cols.hide(c.id))}>{c.label}</DropdownMenuCheckboxItem>)}
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={cols.reset}>恢复默认</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <Button variant="outline" size="icon" aria-label="刷新" title="刷新" disabled={loading} onClick={reload}><RefreshCw className={cn("size-4", loading && "animate-spin")} /></Button>
          <Button onClick={() => setOpen({ kind: "create" })}><Plus className="size-4" />新建用户</Button>
        </div>
        {filtersOpen || active > 0 ? filterFields : null}
        {active > 0 ? <div className="border-b border-border px-5 py-2"><Button size="sm" variant="ghost" onClick={() => filter({ role: "", status: "", group: "", keyGroup: "", attrs: {} })}><X className="size-4" />清除筛选</Button></div> : null}

        {error ? <p role="alert" className="border-b border-border px-5 py-3 text-sm text-danger">{list ? "刷新失败，下面是上一次的数据。" : ""}{error}</p> : null}
        {!list ? (error ? null : <Loading />) : list.items.length === 0 ? (
          state.search || active > 0 ? <NoMatches title="没有符合条件的用户" onClear={() => { setSearch(""); filter({ search: "", role: "", status: "", group: "", keyGroup: "", attrs: {} }) }} /> : <EmptyState title="还没有用户" />
        ) : (
          <>
            <div className={cn("max-md:hidden", loading && "opacity-60 transition-opacity")}>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-10 pl-5"><Checkbox aria-label="选中这一页" checked={allChecked} onCheckedChange={(on) => toggle(pageIDs, !!on)} /></TableHead>
                    <SortHead label="用户" id="user" state={state} onState={onState} />
                    {shown.map((c) => <SortHead key={c.id} label={c.label} id={c.id} right={right(c.id)} state={state} onState={onState} />)}
                    <TableHead className="sticky right-0 bg-muted pr-5"><span className="sr-only">操作</span></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {list.items.map((u) => (
                    <TableRow key={u.id} className="group/row" data-state={selected.has(u.id) ? "selected" : undefined}>
                      <TableCell className="pl-5"><Checkbox aria-label={`选中 ${u.email}`} checked={selected.has(u.id)} onCheckedChange={(on) => toggle([u], !!on)} /></TableCell>
                      <TableCell>
                        <button type="button" onClick={() => setOpen({ kind: "edit", user: u })} className="block max-w-72 cursor-pointer rounded-md text-left outline-none focus-visible:ring-2 focus-visible:ring-ring">
                          <span className="block truncate font-medium underline-offset-4 hover:underline">{u.email}</span>
                          <span className="block truncate text-xs text-muted-foreground">{u.username || "没有用户名"}{u.role === "admin" ? " · 管理员" : ""}</span>
                        </button>
                      </TableCell>
                      {shown.map((c) => <TableCell key={c.id} className={cn(right(c.id) && "text-right")}>{cell(c.id, u)}</TableCell>)}
                      {/* 列多时横向滚动，操作一直留在右边 */}
                      <TableCell className="sticky right-0 bg-card pr-5 transition-colors group-data-[state=selected]/row:bg-muted">
                        <div className="flex items-center justify-end gap-1">
                          <Button size="sm" variant="outline" onClick={() => setOpen({ kind: "add", user: u })}>充值</Button>
                          {menu(u)}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
            <ul className={cn("divide-y divide-border md:hidden", loading && "opacity-60")}>
              {list.items.map((u) => {
                const usage = extra.usage?.stats?.[u.id]
                return (
                  <li key={u.id} className="flex items-start gap-3 px-4 py-3.5">
                    <Checkbox className="mt-0.5" aria-label={`选中 ${u.email}`} checked={selected.has(u.id)} onCheckedChange={(on) => toggle([u], !!on)} />
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-medium">{u.email}</p>
                      <p className="mt-0.5 truncate text-xs text-muted-foreground">{[u.username, u.role === "admin" && "管理员", u.last_used_at ? `${relativeTime(u.last_used_at)}调用过` : "没调用过"].filter(Boolean).join(" · ")}</p>
                      <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                        <span className="font-semibold tabular-nums">{usd(u.balance)}</span>
                        {usage?.total_actual_cost ? <span className="text-xs text-muted-foreground tabular-nums">30 天用了 {usd(usage.total_actual_cost)}</span> : null}
                        {u.status !== "active" ? <StatusBadge user={u} /> : null}
                      </div>
                    </div>
                    {menu(u)}
                  </li>
                )
              })}
            </ul>
          </>
        )}

        {list && list.total > 0 ? (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-border px-5 py-3 text-sm">
            <span className="text-muted-foreground tabular-nums">共 {list.total} 个用户</span>
            <Pick label="每页数量" className="h-9 w-28" value={String(state.size)} options={PAGE_SIZES.map((n) => [String(n), `每页 ${n}`] as const)} onChange={(v) => onState({ ...state, size: Number(v), page: 1 })} />
            <div className="ml-auto flex items-center gap-2">
              <Button size="sm" variant="outline" disabled={state.page <= 1} onClick={() => onState({ ...state, page: state.page - 1 })}>上一页</Button>
              <span className="tabular-nums">{state.page} / {pages}</span>
              <Button size="sm" variant="outline" disabled={state.page >= pages} onClick={() => onState({ ...state, page: state.page + 1 })}>下一页</Button>
            </div>
          </div>
        ) : null}
      </Panel>
      <button type="button" className="self-start cursor-pointer text-sm text-muted-foreground underline underline-offset-4 hover:text-foreground" onClick={() => setOpen({ kind: "blacklist" })}>按邮箱名单批量停用</button>

      {selected.size > 0 ? (
        <div role="status" className="sticky bottom-4 z-30 mx-auto flex w-full max-w-2xl flex-wrap items-center gap-2 rounded-xl border border-border bg-popover px-4 py-3 shadow-lg">
          <span className="text-sm font-medium tabular-nums">{working ?? `选了 ${selected.size} 个用户`}</span>
          {working ? <Loader2 className="size-4 animate-spin" /> : (
            <div className="ml-auto flex flex-wrap gap-2">
              <Button size="sm" variant="ghost" onClick={() => setSelected(new Map())}>取消</Button>
              <Button size="sm" variant="outline" disabled={selected.size > 500} onClick={() => setOpen({ kind: "limits" })}>改限额</Button>
              <Button size="sm" variant="outline" disabled={selected.size > 500} onClick={() => void disableSelected()}>停用</Button>
              <Button size="sm" variant="destructive" onClick={() => void remove([...selected.values()])}>删除</Button>
            </div>
          )}
        </div>
      ) : null}

      <Dialogs open={open} setOpen={setOpen} ids={[...selected.keys()]} groups={groups} attributes={attributes} reload={reload} clear={() => setSelected(new Map())} />
      {dialog}
    </>
  )
}

function Dialogs({ open, setOpen, ids, groups, attributes, reload, clear }: { open: Open | null; setOpen: (open: Open | null) => void; ids: number[]; groups: SiteGroup[]; attributes: AttributeDef[]; reload: () => void; clear: () => void }) {
  if (!open) return null
  const close = () => setOpen(null)
  switch (open.kind) {
    case "create": return <UserFormDialog attributes={attributes} onClose={close} onSaved={reload} />
    case "blacklist": return <BlacklistDialog onClose={close} onSaved={reload} />
    case "limits": return <BulkLimitsDialog ids={ids} onClose={close} onSaved={() => { clear(); reload() }} />
    case "edit": return <UserFormDialog user={open.user} attributes={attributes} onClose={close} onSaved={reload} />
    case "add": case "subtract": return <BalanceDialog user={open.user} operation={open.kind} onClose={close} onSaved={reload} />
    case "history": return <BalanceHistoryDialog user={open.user} onClose={close} onAdjust={(kind) => setOpen({ kind, user: open.user })} />
    case "access": return <AccessDialog user={open.user} groups={groups} onClose={close} onSaved={reload} onReplace={(from) => setOpen({ kind: "replace", user: open.user, from })} />
    case "replace": return <ReplaceGroupDialog user={open.user} from={open.from} groups={groups} onClose={close} onSaved={reload} />
    case "keys": return <KeysDialog user={open.user} groups={groups} onClose={close} onChanged={reload} />
    case "quota": return <QuotaDialog user={open.user} onClose={close} onSaved={reload} />
    case "changes": return (
      <UserDialog title="修改记录" user={open.user} description="只记从这里做的修改。" onClose={close}>
        <div className="-mx-6"><ChangeList userID={open.user.id} groups={groups} attributes={attributes} /></div>
      </UserDialog>
    )
  }
}

const Dash = () => <span className="text-muted-foreground">—</span>
function When({ at }: { at?: string | null }) {
  return at ? <time className="whitespace-nowrap text-muted-foreground" title={fullDateTime(at)}>{relativeTime(at)}</time> : <Dash />
}

function SortHead({ label, id, right, state, onState }: { label: string; id: string; right?: boolean; state: ListState; onState: (next: ListState) => void }) {
  const sorts = SORTS[id] ?? []
  const current = sorts.find(([field]) => field === state.sort)
  const icon = !current ? <ChevronsUpDown className="size-3 opacity-40" aria-hidden /> : state.desc ? <ArrowDown className="size-3" aria-hidden /> : <ArrowUp className="size-3" aria-hidden />
  const button = "-mx-1.5 inline-flex h-8 cursor-pointer items-center gap-1 rounded-md px-1.5 outline-none transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
  return (
    <TableHead className={cn("whitespace-nowrap", right && "text-right")} aria-sort={current ? (state.desc ? "descending" : "ascending") : undefined}>
      {sorts.length === 0 ? label : sorts.length === 1 ? (
        <button type="button" className={cn(button, current && "text-foreground")} onClick={() => onState(nextSort(state, sorts[0][0]))}>{label}{icon}</button>
      ) : (
        <DropdownMenu>
          <DropdownMenuTrigger className={cn(button, current && "text-foreground")}>{label}{current ? `（${current[1]}）` : ""}{icon}</DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuLabel>排序</DropdownMenuLabel>
            {sorts.flatMap(([field, name]) => [true, false].map((desc) => (
              <DropdownMenuCheckboxItem key={field + desc} checked={state.sort === field && state.desc === desc} onCheckedChange={() => onState({ ...state, sort: field, desc, page: 1 })}>{name}{desc ? "从多到少" : "从少到多"}</DropdownMenuCheckboxItem>
            )))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </TableHead>
  )
}
