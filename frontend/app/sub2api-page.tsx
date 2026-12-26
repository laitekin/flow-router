import { useEffect, useMemo, useState, type FormEvent } from "react"
import { useSearchParams } from "react-router-dom"
import { ArrowDown, ArrowUp, Loader2, RefreshCw, Search, Settings2, TriangleAlert } from "lucide-react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import {
  cheapestOffer, groupVisibility, moveItem, offerPrice, pendingIssues, type PendingIssues,
} from "@/components/sub2api/overview-utils"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { apiFetch } from "@/lib/api"
import type { Sub2APIGroup, Sub2APIOverview, Sub2APISite, Sub2APIVendor } from "@/lib/api-types"
import { formatRatio, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

const TABS = ["models", "groups", "pending", "vendors"] as const
type TabKey = (typeof TABS)[number]

const errorText = (e: unknown) => (e instanceof Error ? e.message : "操作失败")

export default function Sub2APIPage() {
  const [site, setSite] = useState<Sub2APISite | null | undefined>(undefined)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    apiFetch<Sub2APISite | null>("/sub2api/site").then(setSite).catch((e) => setError(errorText(e)))
  }, [])

  if (error) return <p className="py-20 text-center text-sm text-danger" role="alert">加载失败：{error}</p>
  if (site === undefined) return <LoadingPanel />
  if (site === null) {
    return (
      <Panel className="mx-auto max-w-xl p-6">
        <h2 className="text-lg font-semibold">连接你的 sub2api</h2>
        <p className="mt-1.5 mb-5 text-sm leading-6 text-muted-foreground">
          连接后可以在这里查看所有分组、模型和价格，网站的模型广场也从这里取数据。目前只读取，不会改动 sub2api。
        </p>
        <SiteForm onSaved={setSite} />
      </Panel>
    )
  }
  return <Workspace site={site} onSiteChange={setSite} />
}

function SiteForm({ site, onSaved }: { site?: Sub2APISite; onSaved: (site: Sub2APISite) => void }) {
  const [baseURL, setBaseURL] = useState(site?.base_url ?? "")
  const [adminKey, setAdminKey] = useState("")
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const canKeepKey = site != null && baseURL.trim().replace(/\/+$/, "") === site.base_url

  async function submit(event: FormEvent) {
    event.preventDefault()
    setSaving(true)
    setError(null)
    try {
      const saved = await apiFetch<Sub2APISite>("/sub2api/site", {
        method: "PUT",
        body: JSON.stringify({ base_url: baseURL, admin_key: adminKey }),
      })
      toast.success("已连接 sub2api")
      onSaved(saved)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <div className="space-y-1.5">
        <Label htmlFor="sub2api-url">sub2api 地址</Label>
        <Input id="sub2api-url" required value={baseURL} onChange={(e) => setBaseURL(e.target.value)} placeholder="http://sub2api:8080" autoComplete="off" />
        <p className="text-xs text-muted-foreground">在同一台服务器上时，填内网地址更快。</p>
      </div>
      <div className="space-y-1.5">
        <Label htmlFor="sub2api-key">管理员 API Key</Label>
        <Input id="sub2api-key" type="password" required={!canKeepKey} value={adminKey} onChange={(e) => setAdminKey(e.target.value)}
          placeholder={canKeepKey ? "不改就留空" : ""} autoComplete="new-password" />
        <p className="text-xs text-muted-foreground">在 sub2api 后台的系统设置里获取，加密保存在这台服务器上。</p>
      </div>
      {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
      <Button type="submit" disabled={saving}>
        {saving ? <Loader2 className="size-4 animate-spin" /> : null}{saving ? "正在连接…" : "测试并保存"}
      </Button>
    </form>
  )
}

function Workspace({ site, onSiteChange }: { site: Sub2APISite; onSiteChange: (site: Sub2APISite | null) => void }) {
  const [params, setParams] = useSearchParams()
  const [overview, setOverview] = useState<Sub2APIOverview | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [refreshing, setRefreshing] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const { confirm, dialog } = useConfirm()
  const requested = params.get("tab") as TabKey | null
  const tab = requested && TABS.includes(requested) ? requested : "models"

  async function load(refresh: boolean) {
    setRefreshing(true)
    try {
      setOverview(await apiFetch<Sub2APIOverview>(`/sub2api/overview${refresh ? "?refresh=1" : ""}`))
      setError(null)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setRefreshing(false)
    }
  }

  // 换了站点（updated_at 变化）要重新读
  useEffect(() => { void load(false) }, [site.updated_at])

  async function disconnect() {
    const ok = await confirm({
      title: "断开 sub2api？",
      description: "会删除保存的地址和密钥，网站的模型广场将改用 sub2api 自带的数据，只显示绑了渠道的分组。sub2api 本身不受影响。",
      confirmLabel: "断开",
      destructive: true,
    })
    if (!ok) return
    try {
      await apiFetch("/sub2api/site", { method: "DELETE" })
      setSettingsOpen(false)
      onSiteChange(null)
    } catch (e) {
      toast.error(errorText(e))
    }
  }

  const issues = useMemo(() => (overview ? pendingIssues(overview) : null), [overview])
  const pendingCount = issues ? issues.unpriced.reduce((n, x) => n + x.models.length, 0) + issues.noAccount.length : 0
  const problem = error ?? overview?.error

  return (
    <>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <p className="min-w-0 truncate text-sm text-muted-foreground">
          <span className="font-medium text-foreground">{site.base_url}</span>
          {overview ? ` · ${relativeTime(overview.synced_at)}更新` : ""}
        </p>
        <div className="ml-auto flex gap-2">
          <Button variant="outline" size="sm" disabled={refreshing} onClick={() => void load(true)}>
            <RefreshCw className={cn("size-4", refreshing && "animate-spin")} />刷新
          </Button>
          <Button variant="outline" size="sm" onClick={() => setSettingsOpen(true)}><Settings2 className="size-4" />连接设置</Button>
        </div>
      </div>

      {problem ? (
        <p role="alert" className="flex items-start gap-2 rounded-xl border border-warning/30 bg-warning/8 px-4 py-3 text-sm">
          <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warning" />
          <span>{overview ? "暂时读不到 sub2api，下面和网站上都是上一次的数据。" : "读取 sub2api 失败。"}{problem}</span>
        </p>
      ) : null}

      {overview && issues ? (
        <Tabs value={tab} onValueChange={(value) => setParams({ tab: value }, { replace: true })} className="gap-4">
          <TabsList>
            <TabsTrigger value="models">模型 {overview.models.length}</TabsTrigger>
            <TabsTrigger value="groups">分组 {overview.groups.length}</TabsTrigger>
            <TabsTrigger value="pending">待处理{pendingCount > 0 ? <Badge variant="secondary" className="px-1.5 tabular-nums">{pendingCount}</Badge> : null}</TabsTrigger>
            <TabsTrigger value="vendors">厂商排序</TabsTrigger>
          </TabsList>
          <TabsContent value="models"><ModelsTab overview={overview} /></TabsContent>
          <TabsContent value="groups"><GroupsTab groups={overview.groups} /></TabsContent>
          <TabsContent value="pending"><PendingTab issues={issues} /></TabsContent>
          <TabsContent value="vendors">
            <VendorsTab key={overview.vendors.map((v) => v.key + v.label).join()} vendors={overview.vendors} onSaved={() => void load(false)} />
          </TabsContent>
        </Tabs>
      ) : problem ? null : <LoadingPanel label="正在读取 sub2api…" />}

      <Dialog open={settingsOpen} onOpenChange={setSettingsOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>连接设置</DialogTitle>
            <DialogDescription>换地址时要重新填写密钥。</DialogDescription>
          </DialogHeader>
          <SiteForm site={site} onSaved={(saved) => { setSettingsOpen(false); onSiteChange(saved) }} />
          <Button variant="ghost" className="justify-self-start text-danger hover:text-danger" onClick={() => void disconnect()}>断开连接</Button>
        </DialogContent>
      </Dialog>
      {dialog}
    </>
  )
}

function ModelsTab({ overview }: { overview: Sub2APIOverview }) {
  const [query, setQuery] = useState("")
  const [vendor, setVendor] = useState("")
  const [listedOnly, setListedOnly] = useState(false)
  const groups = useMemo(() => new Map(overview.groups.map((g) => [g.id, g])), [overview.groups])
  const order = useMemo(() => new Map(overview.vendors.map((v, i) => [v.key, i])), [overview.vendors])
  const labels = useMemo(() => new Map(overview.vendors.map((v) => [v.key, v.label])), [overview.vendors])
  const q = query.trim().toLowerCase()
  const matched = overview.models.filter((m) => (!listedOnly || m.listed) && (!q || m.name.toLowerCase().includes(q)))
  const rows = matched
    .filter((m) => !vendor || m.vendor === vendor)
    .sort((a, b) => (order.get(a.vendor) ?? 0) - (order.get(b.vendor) ?? 0) || Number(b.listed) - Number(a.listed))

  return (
    <Panel>
      <div className="space-y-3 border-b border-border p-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="relative w-full sm:w-72">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索模型" aria-label="搜索模型" className="pl-9" />
          </div>
          <Chip active={listedOnly} onClick={() => setListedOnly(!listedOnly)}>只看网站上展示的</Chip>
          <span className="ml-auto text-sm tabular-nums text-muted-foreground">
            {rows.length} 个，其中 {rows.filter((m) => m.listed).length} 个在网站展示
          </span>
        </div>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="按厂商筛选">
          <Chip active={!vendor} onClick={() => setVendor("")}>全部</Chip>
          {overview.vendors.map((v) => (
            <Chip key={v.key} active={vendor === v.key} onClick={() => setVendor(vendor === v.key ? "" : v.key)}>
              {v.label}<span className="tabular-nums opacity-60">{matched.filter((m) => m.vendor === v.key).length}</span>
            </Chip>
          ))}
        </div>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="pl-4">模型</TableHead>
            <TableHead>网站展示</TableHead>
            <TableHead>最低实付（输入 / 输出，每百万）</TableHead>
            <TableHead className="pr-4">分组</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((model) => {
            const best = cheapestOffer(model, groups)
            return (
              <TableRow key={model.name}>
                <TableCell className="pl-4">
                  <div className="font-medium">{model.name}</div>
                  <div className="text-xs text-muted-foreground">{labels.get(model.vendor)}</div>
                </TableCell>
                <TableCell>{model.listed ? <Badge>展示中</Badge> : <Badge variant="outline" className="text-muted-foreground">不展示</Badge>}</TableCell>
                <TableCell className={cn("tabular-nums", !best && "text-warning")}>{best ? offerPrice(best) : "没有价格"}</TableCell>
                <TableCell className="pr-4 whitespace-normal">
                  <div className="flex flex-wrap gap-1">
                    {model.offers.map((offer) => (
                      <Badge key={offer.group_id} variant="secondary" className={cn(!offer.priced && "text-warning")} title={offerPrice(offer)}>
                        {groups.get(offer.group_id)?.name}
                      </Badge>
                    ))}
                  </div>
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {rows.length === 0 ? <p className="py-12 text-center text-sm text-muted-foreground">没有符合条件的模型</p> : null}
    </Panel>
  )
}

function GroupsTab({ groups }: { groups: Sub2APIGroup[] }) {
  return (
    <Panel>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="pl-4">分组</TableHead>
            <TableHead>网站展示</TableHead>
            <TableHead className="text-right">倍率</TableHead>
            <TableHead className="text-right">可用账号</TableHead>
            <TableHead className="text-right">模型</TableHead>
            <TableHead className="pr-4">模型白名单</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {groups.map((group) => {
            const visibility = groupVisibility(group)
            return (
              <TableRow key={group.id} className={cn(!group.active && "opacity-55")}>
                <TableCell className="pl-4">
                  <div className="font-medium">{group.name}</div>
                  <div className="text-xs text-muted-foreground">{group.platform}</div>
                </TableCell>
                <TableCell>
                  <Badge variant={visibility.shown ? "default" : "outline"} className={cn(!visibility.shown && "text-muted-foreground")}>{visibility.label}</Badge>
                  {visibility.reason ? <div className="mt-1 text-xs text-muted-foreground">{visibility.reason}</div> : null}
                </TableCell>
                <TableCell className="text-right tabular-nums">{formatRatio(group.rate_multiplier)}</TableCell>
                <TableCell className={cn("text-right tabular-nums", group.active && group.accounts === 0 && "text-warning")}>{group.accounts}</TableCell>
                <TableCell className="text-right tabular-nums">
                  {group.model_count}
                  {group.unpriced_count > 0 ? <div className="text-xs text-warning">{group.unpriced_count} 个没有价格</div> : null}
                </TableCell>
                <TableCell className="pr-4 text-muted-foreground">{group.allowlist ? "已开启" : "未开启"}</TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </Panel>
  )
}

function PendingTab({ issues }: { issues: PendingIssues }) {
  if (issues.unpriced.length === 0 && issues.noAccount.length === 0) {
    return <Panel className="py-16 text-center text-sm text-muted-foreground">没有需要处理的</Panel>
  }
  return (
    <div className="space-y-6">
      {issues.unpriced.length > 0 ? (
        <Panel title="没有价格的模型" hint="用户能调用，但 sub2api 按 $0 扣费，所以没有在网站上展示">
          <ul className="divide-y divide-border">
            {issues.unpriced.map(({ group, models }) => (
              <li key={group.id} className="px-5 py-4">
                <p className="text-sm font-medium">{group.name}<span className="ml-2 font-normal text-muted-foreground">{models.length} 个</span></p>
                <div className="mt-2 flex flex-wrap gap-1.5">{models.map((name) => <Badge key={name} variant="secondary">{name}</Badge>)}</div>
              </li>
            ))}
          </ul>
        </Panel>
      ) : null}
      {issues.noAccount.length > 0 ? (
        <Panel title="没有可用账号的分组" hint="这些分组现在调用不了，网站上也不展示">
          <div className="flex flex-wrap gap-1.5 px-5 py-4">{issues.noAccount.map((g) => <Badge key={g.id} variant="secondary">{g.name}</Badge>)}</div>
        </Panel>
      ) : null}
      <p className="text-sm text-muted-foreground">请到 sub2api 后台给模型定价、停用模型，或为分组添加账号，处理后点「刷新」。</p>
    </div>
  )
}

function VendorsTab({ vendors, onSaved }: { vendors: Sub2APIVendor[]; onSaved: () => void }) {
  const [list, setList] = useState(vendors)
  const [saving, setSaving] = useState(false)
  const changed = list.some((v, i) => v.key !== vendors[i].key || v.label !== vendors[i].label)

  async function save() {
    setSaving(true)
    try {
      await apiFetch("/sub2api/vendors", { method: "PUT", body: JSON.stringify(list.map(({ key, label }) => ({ key, label }))) })
      toast.success("已保存，网站上马上生效")
      onSaved()
    } catch (e) {
      toast.error(errorText(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Panel
      title="厂商排序"
      hint={<span className="max-sm:hidden">网站的模型广场按这个顺序和名称显示</span>}
      action={<Button size="sm" disabled={!changed || saving} onClick={() => void save()}>{saving ? "保存中…" : "保存"}</Button>}
    >
      <ol className="divide-y divide-border">
        {list.map((vendor, index) => (
          <li key={vendor.key} className="flex items-center gap-3 px-5 py-2.5">
            <span className="w-6 shrink-0 text-sm tabular-nums text-muted-foreground">{index + 1}</span>
            <Input
              value={vendor.label}
              maxLength={20}
              aria-label={`第 ${index + 1} 个厂商的名称`}
              onChange={(e) => setList(list.map((v) => (v.key === vendor.key ? { ...v, label: e.target.value } : v)))}
              className="h-9 max-w-52"
            />
            <span className="ml-auto text-sm tabular-nums text-muted-foreground max-sm:hidden">{vendor.model_count > 0 ? `展示 ${vendor.model_count} 个模型` : "没有在展示的模型"}</span>
            <div className="flex shrink-0 max-sm:ml-auto">
              <Button variant="ghost" size="icon" className="size-9" disabled={index === 0} aria-label={`上移 ${vendor.label}`} onClick={() => setList(moveItem(list, index, index - 1))}><ArrowUp className="size-4" /></Button>
              <Button variant="ghost" size="icon" className="size-9" disabled={index === list.length - 1} aria-label={`下移 ${vendor.label}`} onClick={() => setList(moveItem(list, index, index + 1))}><ArrowDown className="size-4" /></Button>
            </div>
          </li>
        ))}
      </ol>
    </Panel>
  )
}

function Chip({ active, onClick, children }: { active: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        "inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
        active ? "border-foreground bg-foreground text-background" : "border-border hover:bg-accent",
      )}
    >
      {children}
    </button>
  )
}
