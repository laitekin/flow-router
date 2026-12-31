import { useRef, useState } from "react"
import { Loader2, Upload } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Textarea } from "@/components/ui/textarea"
import { errorText } from "@/components/sub2api/shared"
import { apiFetch } from "@/lib/api"
import type { GatewayPlugin, GatewayPluginCheck } from "@/lib/api-types"
import { HOOK_LABEL } from "./utils"

/** 粘贴或选择代码 → 检查并预览 → 安装。 */
export function InstallDialog({ open, onOpenChange, onInstalled }: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onInstalled: (data: { items: GatewayPlugin[] }) => void
}) {
  const [source, setSource] = useState("")
  const [check, setCheck] = useState<GatewayPluginCheck | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const fileRef = useRef<HTMLInputElement>(null)

  function edit(next: string) {
    setSource(next)
    setCheck(null)
    setError(null)
  }

  function close(next: boolean) {
    if (busy) return
    if (!next) edit("")
    onOpenChange(next)
  }

  async function run(action: () => Promise<void>) {
    setBusy(true)
    setError(null)
    try {
      await action()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }

  const post = <T,>(path: string) => apiFetch<T>(`/gateway/plugins${path}`, { method: "POST", body: JSON.stringify({ source }) })
  const install = (current: GatewayPluginCheck) => run(async () => {
    onInstalled(await post("") as { items: GatewayPlugin[] })
    toast.success(current.enabled ? `已更新到 ${current.version}，立即生效` : current.current_version ? `已更新到 ${current.version}` : "已安装，选好用在哪里后启用")
    edit("")
    onOpenChange(false)
  })

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>上传插件</DialogTitle>
          <DialogDescription>选择或粘贴一个 .js 文件。插件能看到请求内容，请只装自己信任的代码。</DialogDescription>
        </DialogHeader>
        <input ref={fileRef} type="file" accept=".js,.mjs,.txt,text/javascript" className="hidden" onChange={async (e) => {
          const file = e.target.files?.[0]
          e.target.value = ""
          if (file) edit(await file.text())
        }} />
        <Button variant="outline" className="w-fit" disabled={busy} onClick={() => fileRef.current?.click()}><Upload />选择文件</Button>
        <Textarea className="h-64 resize-none font-mono text-xs" spellCheck={false} aria-label="插件代码" placeholder="module.exports = { … }" value={source} disabled={busy} onChange={(e) => edit(e.target.value)} />
        {error ? <p className="whitespace-pre-wrap break-words text-sm text-danger" role="alert">{error}</p> : null}
        {check ? <Preview check={check} /> : null}
        <DialogFooter>
          <Button variant="ghost" disabled={busy} onClick={() => close(false)}>取消</Button>
          {check ? (
            <Button disabled={busy} onClick={() => void install(check)}>{busy ? <Loader2 className="animate-spin" /> : null}{check.current_version ? "更新" : "安装"}</Button>
          ) : (
            <Button disabled={busy || !source.trim()} onClick={() => void run(async () => setCheck(await post<GatewayPluginCheck>("/check")))}>
              {busy ? <Loader2 className="animate-spin" /> : null}检查
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function Preview({ check }: { check: GatewayPluginCheck }) {
  return (
    <div className="flex flex-col gap-2 rounded-lg border border-border p-3 text-sm" aria-label="检查结果">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{check.name}</span>
        <span className="text-muted-foreground">{check.current_version ? `${check.current_version} → ${check.version}` : check.version}</span>
        {check.hooks.map((hook) => <Badge key={hook} variant="secondary">{HOOK_LABEL[hook]}</Badge>)}
      </div>
      {check.description ? <p className="text-muted-foreground">{check.description}</p> : null}
      <p className="text-muted-foreground">{check.tests > 0 ? `自带的 ${check.tests} 个测试全部通过` : "没有自带测试，建议让 AI 补上"}</p>
      {check.network?.length ? <p>会访问：{check.network.map((host) => check.current_version && check.new_network.includes(host) ? `${host}（新增）` : host).join("、")}</p> : null}
      {check.enabled ? <p className="text-warning">这个插件正在使用，更新后新请求立即用新代码</p> : null}
    </div>
  )
}
