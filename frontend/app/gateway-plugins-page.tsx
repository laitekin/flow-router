import { useState } from "react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { channelHost } from "@/components/monitor/channel-list-utils"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Switch } from "@/components/ui/switch"
import { apiFetch } from "@/lib/api"
import type { GatewayPlugin, GatewayPluginStats, GatewayPluginTarget } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { useChannels, useGatewayPlugins, useGatewayProviderOptions } from "@/lib/queries"

interface Upstream extends GatewayPluginTarget {
  key: string
  name: string
  host: string
}

// 连续这么多次正常才提示可能已修好，免得偶尔几次正常就误导人
const LIKELY_FIXED = 50

const keyOf = (target: GatewayPluginTarget) => `${target.source_kind}:${target.source_id}`

export default function GatewayPluginsPage() {
  const plugins = useGatewayPlugins()
  const channels = useChannels()
  const providers = useGatewayProviderOptions()

  const error = plugins.error ?? channels.error ?? providers.error
  if (!plugins.data || !channels.data || !providers.data) {
    return error ? <p className="py-20 text-center text-sm text-danger" role="alert">加载失败：{error}</p> : <LoadingPanel />
  }
  const upstreams: Upstream[] = [
    ...providers.data.items.map((p) => ({ source_kind: "provider" as const, source_id: p.id, name: p.name, host: channelHost(p.base_url) })),
    ...channels.data.map((c) => ({ source_kind: "monitor" as const, source_id: c.id, name: c.name, host: channelHost(c.site_url) })),
  ].map((u) => ({ ...u, key: keyOf(u) }))

  return (
    <div className="flex flex-col gap-4">
      {plugins.data.items.map((plugin) => (
        <PluginPanel key={plugin.id} plugin={plugin} upstreams={upstreams} onSaved={plugins.setData} />
      ))}
    </div>
  )
}

function PluginPanel({ plugin, upstreams, onSaved }: {
  plugin: GatewayPlugin
  upstreams: Upstream[]
  onSaved: (data: { items: GatewayPlugin[] }) => void
}) {
  // 已删除的上游不再显示，下次保存时一并去掉
  const saved = upstreams.filter((u) => plugin.targets.some((t) => keyOf(t) === u.key)).map((u) => u.key)
  const [draft, setDraft] = useState<string[] | null>(null)
  const [query, setQuery] = useState("")
  const [busy, setBusy] = useState(false)
  const selected = draft ?? saved
  const dirty = selected.length !== saved.length || selected.some((key) => !saved.includes(key))
  const needle = query.trim().toLowerCase()
  const visible = upstreams
    .filter((u) => !needle || `${u.name} ${u.host}`.toLowerCase().includes(needle))
    .sort((a, b) => Number(saved.includes(b.key)) - Number(saved.includes(a.key)))

  async function save(enabled: boolean) {
    setBusy(true)
    try {
      const targets = upstreams.filter((u) => selected.includes(u.key)).map(({ source_kind, source_id }) => ({ source_kind, source_id }))
      onSaved(await apiFetch(`/gateway/plugins/${plugin.id}`, { method: "PUT", body: JSON.stringify({ enabled, targets }) }))
      setDraft(null)
      toast.success(enabled ? "已启用，新请求立即生效" : "已停用")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "保存失败")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Panel
      title={plugin.name}
      action={
        <>
          <Badge variant={plugin.enabled ? "default" : "secondary"}>{plugin.enabled ? "已启用" : "已停用"}</Badge>
          <Switch
            className="ml-2"
            aria-label={`启用${plugin.name}`}
            checked={plugin.enabled}
            disabled={busy || (!plugin.enabled && selected.length === 0)}
            onCheckedChange={(enabled) => void save(enabled)}
          />
        </>
      }
    >
      <div className="flex flex-col gap-4 p-5">
        <p className="text-sm leading-6 text-muted-foreground">{plugin.description}</p>
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm font-medium">用在哪些上游<span className="ml-2 font-normal text-muted-foreground">已选 {selected.length} 个</span></p>
          <Input className="ml-auto w-full sm:w-56" placeholder="搜索名称或域名" aria-label="搜索上游" value={query} onChange={(e) => setQuery(e.target.value)} />
        </div>
        <ul className="max-h-96 divide-y divide-border overflow-y-auto rounded-lg border border-border">
          {visible.map((u) => {
            const checked = selected.includes(u.key)
            return (
              <li key={u.key}>
                <label className="flex cursor-pointer items-start gap-3 px-3 py-2.5 hover:bg-accent/50">
                  <Checkbox
                    className="mt-0.5"
                    checked={checked}
                    disabled={busy}
                    onCheckedChange={() => setDraft(checked ? selected.filter((key) => key !== u.key) : [...selected, u.key])}
                  />
                  <span className="min-w-0 flex-1 text-sm">
                    <span className="font-medium">{u.name}</span>
                    <span className="ml-2 text-muted-foreground">{u.source_kind === "provider" ? "直连" : "同步渠道"} · {u.host}</span>
                    {plugin.enabled && saved.includes(u.key) ? <StatsLine stats={plugin.stats.find((s) => keyOf(s) === u.key)} /> : null}
                  </span>
                </label>
              </li>
            )
          })}
          {visible.length === 0 ? <li className="px-3 py-6 text-center text-sm text-muted-foreground">没有匹配的上游</li> : null}
        </ul>
        {plugin.enabled && dirty ? (
          <div className="flex items-center justify-end gap-2">
            {selected.length === 0 ? <p className="mr-auto text-sm text-muted-foreground">至少留一个上游；都不需要时请直接关掉插件</p> : null}
            <Button variant="ghost" disabled={busy} onClick={() => setDraft(null)}>取消</Button>
            <Button disabled={busy || selected.length === 0} onClick={() => void save(true)}>保存</Button>
          </div>
        ) : null}
      </div>
    </Panel>
  )
}

function StatsLine({ stats }: { stats?: GatewayPluginStats }) {
  if (!stats) return <span className="mt-0.5 block text-muted-foreground">启动以来还没有流式请求</span>
  return (
    <span className="mt-0.5 block text-muted-foreground">
      检查 {stats.checked} 次请求，{stats.affected} 次有问题，去掉 {stats.dropped_events} 个重复事件
      {stats.last_affected_at ? `，最近一次${relativeTime(stats.last_affected_at)}` : ""}
      {stats.clean_streak > 0 ? <span className="block text-success">最近连续 {stats.clean_streak} 次正常{stats.clean_streak >= LIKELY_FIXED ? "，上游可能已修好，可以试着关掉" : ""}</span> : null}
      {stats.last_error ? <span className="block text-danger">插件出过错，那次请求已原样放行：{stats.last_error}</span> : null}
    </span>
  )
}
