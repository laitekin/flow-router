import { ErrorState } from "@/components/empty-state"
import { useEffect, useMemo, useState, type FormEvent } from "react"
import { useBlocker, useSearchParams } from "react-router-dom"
import { ArrowDown, ArrowUp, Loader2, RefreshCw, Settings2, TriangleAlert } from "lucide-react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { countEdits, EMPTY_DRAFT, type Draft } from "@/components/sub2api/edits"
import { GroupsTab } from "@/components/sub2api/groups-tab"
import { HistoryTab } from "@/components/sub2api/history-tab"
import { ModelsTab } from "@/components/sub2api/models-tab"
import { moveItem, pendingIssues } from "@/components/sub2api/overview-utils"
import { PendingTab } from "@/components/sub2api/pending-tab"
import { PriceDialog, type PriceTarget } from "@/components/sub2api/price-dialog"
import { ProfitTab } from "@/components/sub2api/profit-tab"
import { ReviewDialog } from "@/components/sub2api/review-dialog"
import { errorText } from "@/components/sub2api/shared"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Panel } from "@/components/ui/panel"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { apiFetch } from "@/lib/api"
import type { Sub2APIOverview, Sub2APISite, Sub2APIVendor } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"

const TABS = ["models", "groups", "profit", "pending", "vendors", "history"] as const
type TabKey = (typeof TABS)[number]

export default function Sub2APIPage() {
  const [site, setSite] = useState<Sub2APISite | null | undefined>(undefined)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    apiFetch<Sub2APISite | null>("/sub2api/site").then(setSite).catch((e) => setError(errorText(e)))
  }, [])

  if (error) return <ErrorState title="页面没有读到" error={error} onRetry={() => window.location.reload()} />
  if (site === undefined) return <LoadingPanel />
  if (site === null) {
    return (
      <Panel className="mx-auto max-w-xl p-6">
        <h2 className="text-lg font-semibold">连接你的 sub2api</h2>
        <p className="mt-1.5 mb-5 text-sm leading-6 text-muted-foreground">
          连接后可以在这里上下架模型、改价格和倍率，网站的模型广场也从这里取数据。每次修改都要你确认后才写入 sub2api。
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
  const [draft, setDraft] = useState<Draft>(EMPTY_DRAFT)
  const [pricing, setPricing] = useState<PriceTarget | null>(null)
  const [reviewing, setReviewing] = useState(false)
  const edits = countEdits(draft)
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

  // 有没保存的修改时，离开页面先问一下；页内换标签不算离开
  const blocker = useBlocker(({ currentLocation, nextLocation }) => edits > 0 && currentLocation.pathname !== nextLocation.pathname)
  useEffect(() => {
    if (blocker.state !== "blocked") return
    void confirm({ title: "放弃没保存的修改？", description: `还有 ${edits} 处修改没有写入 sub2api。`, confirmLabel: "放弃", destructive: true })
      .then((ok) => (ok ? blocker.proceed() : blocker.reset()))
  }, [blocker.state])
  useEffect(() => {
    if (edits === 0) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [edits])

  const groups = useMemo(() => new Map(overview?.groups.map((g) => [g.id, g])), [overview])
  const issues = useMemo(() => (overview ? pendingIssues(overview) : null), [overview])
  const pendingCount = issues ? [...issues.unpriced, ...issues.unsupported].reduce((n, x) => n + x.models.length, 0) + issues.noAccount.length : 0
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
            <TabsTrigger value="profit">利润</TabsTrigger>
            <TabsTrigger value="pending">待处理{pendingCount > 0 ? <Badge variant="secondary" className="px-1.5 tabular-nums">{pendingCount}</Badge> : null}</TabsTrigger>
            <TabsTrigger value="vendors">厂商排序</TabsTrigger>
            <TabsTrigger value="history">修改记录</TabsTrigger>
          </TabsList>
          <TabsContent value="models"><ModelsTab overview={overview} draft={draft} onDraft={setDraft} onPrice={setPricing} /></TabsContent>
          <TabsContent value="groups"><GroupsTab groups={overview.groups} draft={draft} onDraft={setDraft} /></TabsContent>
          <TabsContent value="profit"><ProfitTab /></TabsContent>
          <TabsContent value="pending"><PendingTab overview={overview} issues={issues} draft={draft} onDraft={setDraft} onPrice={setPricing} /></TabsContent>
          <TabsContent value="vendors">
            <VendorsTab key={overview.vendors.map((v) => v.key + v.label).join()} vendors={overview.vendors} onSaved={() => void load(false)} />
          </TabsContent>
          <TabsContent value="history"><HistoryTab onReverted={() => void load(false)} /></TabsContent>
        </Tabs>
      ) : problem ? null : <LoadingPanel shape="table" label="正在读取 sub2api…" />}

      {edits > 0 ? (
        <div role="status" className="sticky bottom-4 z-30 mx-auto flex w-full max-w-xl flex-wrap items-center gap-3 rounded-xl border border-border bg-popover px-4 py-3 shadow-lg">
          <span className="text-sm font-medium tabular-nums">{edits} 处修改还没保存</span>
          <div className="ml-auto flex gap-2">
            <Button size="sm" variant="ghost" onClick={() => setDraft(EMPTY_DRAFT)}>放弃</Button>
            <Button size="sm" onClick={() => setReviewing(true)}>预览并保存</Button>
          </div>
        </div>
      ) : null}
      {pricing ? <PriceDialog target={pricing} groups={groups} draft={draft} onDraft={setDraft} onClose={() => setPricing(null)} /> : null}
      {reviewing ? (
        <ReviewDialog
          draft={draft}
          onClose={() => setReviewing(false)}
          onApplied={(complete) => {
            setReviewing(false)
            if (complete) setDraft(EMPTY_DRAFT) // 没写全的留着，可以再试
            void load(false)
          }}
        />
      ) : null}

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
