import { ErrorState } from "@/components/empty-state"
import { useState } from "react"
import { Copy, Upload } from "lucide-react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { channelHost } from "@/components/monitor/channel-list-utils"
import { InstallDialog } from "@/components/plugins/install-dialog"
import { PluginCard } from "@/components/plugins/plugin-card"
import { scopeKey, type Scope } from "@/components/plugins/utils"
import { errorText } from "@/components/sub2api/shared"
import { Button } from "@/components/ui/button"
import { apiFetch } from "@/lib/api"
import { copyText } from "@/lib/clipboard"
import { useChannels, useGatewayGroups, useGatewayPlugins, useGatewayProviderOptions } from "@/lib/queries"

export default function GatewayPluginsPage() {
  const plugins = useGatewayPlugins()
  const groups = useGatewayGroups()
  const channels = useChannels()
  const providers = useGatewayProviderOptions()
  const [installing, setInstalling] = useState(false)

  const error = plugins.error ?? groups.error ?? channels.error ?? providers.error
  if (!plugins.data || !groups.data || !channels.data || !providers.data) {
    return error ? <ErrorState title="插件没有读到" error={error} /> : <LoadingPanel />
  }
  const scopes: Scope[] = [
    ...(groups.data.items ?? []).map((g) => ({ kind: "group" as const, id: g.id, name: g.name, detail: "网关组" })),
    ...providers.data.items.map((p) => ({ kind: "provider" as const, id: p.id, name: p.name, detail: `直连渠道 · ${channelHost(p.base_url)}` })),
    ...channels.data.map((c) => ({ kind: "monitor" as const, id: c.id, name: c.name, detail: `同步渠道 · ${channelHost(c.site_url)}` })),
  ].map((s) => ({ ...s, key: scopeKey(s) }))

  async function copyGuide() {
    try {
      await copyText((await apiFetch<{ text: string }>("/gateway/plugins/guide")).text)
      toast.success("已复制，粘贴给 AI 并说明你要的功能")
    } catch (e) {
      toast.error(errorText(e))
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <p className="mr-auto text-sm text-muted-foreground">把开发说明发给 AI，让它写好插件，再上传到这里</p>
        <Button variant="outline" onClick={() => void copyGuide()}><Copy />复制开发说明</Button>
        <Button onClick={() => setInstalling(true)}><Upload />上传插件</Button>
      </div>
      {plugins.data.items.map((plugin) => (
        <PluginCard key={plugin.id} plugin={plugin} scopes={scopes} onSaved={plugins.setData} />
      ))}
      <InstallDialog open={installing} onOpenChange={setInstalling} onInstalled={plugins.setData} />
    </div>
  )
}
