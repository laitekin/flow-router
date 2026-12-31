import { useState } from "react"
import { History, Trash2 } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Panel } from "@/components/ui/panel"
import { Switch } from "@/components/ui/switch"
import { errorText } from "@/components/sub2api/shared"
import { apiFetch } from "@/lib/api"
import type { GatewayPlugin, GatewayPluginUpstreamStats } from "@/lib/api-types"
import { relativeTime, shortTime } from "@/lib/format"
import { ConfigForm } from "./config-form"
import { RevisionsDialog } from "./revisions-dialog"
import { ScopePicker } from "./scope-picker"
import { ALL_KEY, HOOK_LABEL, canBindUpstream, missingField, sameKeys, scopeKey, toConfig, type Scope, type Values } from "./utils"

// 连续这么多次正常才提示可能已修好，免得偶尔几次正常就误导人
const LIKELY_FIXED = 50

export function PluginCard({ plugin, scopes: allScopes, onSaved }: {
  plugin: GatewayPlugin
  scopes: Scope[]
  onSaved: (data: { items: GatewayPlugin[] }) => void
}) {
  const { confirm, dialog } = useConfirm()
  const [draftScope, setDraftScope] = useState<string[] | null>(null)
  const [draftConfig, setDraftConfig] = useState<Values>({})
  const [busy, setBusy] = useState(false)
  const [showRevisions, setShowRevisions] = useState(false)

  const scopes = canBindUpstream(plugin.hooks) ? allScopes : allScopes.filter((s) => s.kind === "group")
  // 已删除的上游和网关组不再显示，下次保存时一并去掉
  const saved = plugin.bindings.map(scopeKey).filter((key) => key === ALL_KEY || scopes.some((s) => s.key === key))
  const selected = draftScope ?? saved
  const values: Values = { ...plugin.values, ...draftConfig }
  const dirty = !sameKeys(selected, saved) || Object.keys(draftConfig).length > 0
  const missing = missingField(plugin, values)
  const blocker = selected.length === 0 ? "请先选择用在哪里" : missing ? `请先填写「${missing}」` : null

  async function run(action: () => Promise<void>) {
    setBusy(true)
    try {
      await action()
    } catch (error) {
      toast.error(errorText(error))
    } finally {
      setBusy(false)
    }
  }

  const reset = () => {
    setDraftScope(null)
    setDraftConfig({})
  }
  const save = (enabled: boolean) => run(async () => {
    const bindings = selected.includes(ALL_KEY)
      ? [{ kind: "all" }]
      : scopes.filter((s) => selected.includes(s.key)).map(({ kind, id }) => ({ kind, id }))
    onSaved(await apiFetch(`/gateway/plugins/${plugin.id}`, {
      method: "PUT", body: JSON.stringify({ enabled, bindings, config: toConfig(plugin.config ?? [], values) }),
    }))
    reset()
    toast.success(enabled ? "已启用，新请求立即生效" : plugin.enabled ? "已停用" : "已保存")
  })

  async function remove() {
    if (!await confirm({ title: `删除插件「${plugin.name}」？`, description: "配置和全部历史版本会一起删除，不能恢复。", confirmLabel: "删除", destructive: true })) return
    await run(async () => {
      onSaved(await apiFetch(`/gateway/plugins/${plugin.id}`, { method: "DELETE" }))
      toast.success("已删除")
    })
  }

  return (
    <Panel
      title={plugin.name}
      hint={plugin.builtin ? "内置" : plugin.version}
      action={
        <>
          {plugin.builtin ? null : (
            <>
              <Button size="icon" variant="ghost" aria-label="历史版本" title="历史版本" disabled={busy} onClick={() => setShowRevisions(true)}><History /></Button>
              <Button size="icon" variant="ghost" aria-label="删除插件" title="删除插件" disabled={busy} onClick={() => void remove()}><Trash2 /></Button>
            </>
          )}
          <Switch className="ml-2" aria-label={`启用${plugin.name}`} checked={plugin.enabled}
            disabled={busy || (!plugin.enabled && blocker !== null)} onCheckedChange={(enabled) => void save(enabled)} />
        </>
      }
    >
      <div className="flex flex-col gap-5 p-5">
        <div className="flex flex-col gap-2">
          <p className="text-sm leading-6 text-muted-foreground">{plugin.description}</p>
          <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
            {plugin.hooks.map((hook) => <Badge key={hook} variant="secondary">{HOOK_LABEL[hook]}</Badge>)}
            {plugin.network?.length ? <span>会访问 {plugin.network.join("、")}</span> : null}
          </div>
          <Health plugin={plugin} />
        </div>
        <ConfigForm plugin={plugin} values={values} disabled={busy} onChange={(key, value) => setDraftConfig((prev) => ({ ...prev, [key]: value }))} />
        <ScopePicker scopes={scopes} selected={selected} saved={saved} disabled={busy} onChange={setDraftScope}
          renderExtra={(s) => plugin.enabled ? <UpstreamLine stats={plugin.upstreams.find((u) => scopeKey(u) === s.key)} /> : null} />
        {dirty ? (
          <div className="flex flex-wrap items-center justify-end gap-2">
            {plugin.enabled && blocker ? <p className="mr-auto text-sm text-muted-foreground">{blocker}；不需要时请直接关掉插件</p> : null}
            <Button variant="ghost" disabled={busy} onClick={reset}>取消</Button>
            <Button disabled={busy || (plugin.enabled && blocker !== null)} onClick={() => void save(plugin.enabled)}>保存</Button>
          </div>
        ) : !plugin.enabled && blocker ? <p className="text-right text-sm text-muted-foreground">{blocker}，再打开右上角的开关</p> : null}
        {plugin.logs.length > 0 ? (
          <details className="text-sm">
            <summary className="cursor-pointer text-muted-foreground">最近日志</summary>
            <ul className="mt-2 max-h-60 overflow-y-auto rounded-lg border border-border p-3 font-mono text-xs leading-5">
              {plugin.logs.slice().reverse().map((line, i) => (
                <li key={i} className="whitespace-pre-wrap break-words"><span className="text-muted-foreground">{shortTime(line.at)}</span> {line.text}</li>
              ))}
            </ul>
          </details>
        ) : null}
      </div>
      {showRevisions ? <RevisionsDialog plugin={plugin} onClose={() => setShowRevisions(false)} onChanged={onSaved} /> : null}
      {dialog}
    </Panel>
  )
}

function Health({ plugin: { enabled, load_error, stats } }: { plugin: GatewayPlugin }) {
  if (load_error) return <p className="text-sm text-danger" role="alert">没有运行：{load_error}</p>
  if (!enabled) return null
  return (
    <div className="text-sm text-muted-foreground">
      <p>{stats.calls === 0 ? "启动以来还没有请求经过" : `处理 ${stats.calls} 次，改动 ${stats.changed} 次，最近一次${relativeTime(stats.last_used_at)}`}</p>
      {stats.failures > 0 ? <p className="break-words text-danger">出错 {stats.failures} 次，这些请求按没有插件继续。最近：{stats.last_error}</p> : null}
      {stats.paused_until ? <p className="text-warning">连续出错，暂停到 {shortTime(stats.paused_until)}</p> : null}
    </div>
  )
}

function UpstreamLine({ stats }: { stats?: GatewayPluginUpstreamStats }) {
  if (!stats?.checked) return null
  return (
    <span className="mt-0.5 block text-muted-foreground">
      检查 {stats.checked} 次，{stats.affected} 次有问题，处理 {stats.changed_events} 个事件
      {stats.last_affected_at ? `，最近一次${relativeTime(stats.last_affected_at)}` : ""}
      {stats.clean_streak > 0 ? <span className="block text-success">最近连续 {stats.clean_streak} 次正常{stats.clean_streak >= LIKELY_FIXED ? "，上游可能已修好，可以试着关掉" : ""}</span> : null}
    </span>
  )
}
