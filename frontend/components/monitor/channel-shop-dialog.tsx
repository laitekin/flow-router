import { useEffect, useRef, useState, type FormEvent } from "react"
import { ArrowUpRight, ClipboardPaste, Loader2 } from "lucide-react"
import { toast } from "sonner"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { apiFetch } from "@/lib/api"
import type { Channel, ChannelRedeemResult, ChannelShop } from "@/lib/api-types"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"
import { canEmbed, redeemText } from "./shop-utils"

/** 左边是上游的卡网，右边直接把买到的兑换码充进这个渠道。没有卡网时只剩兑换。 */
export function ChannelShopDialog({ channel, shops, onClose }: { channel: Channel; shops: ChannelShop[]; onClose: () => void }) {
  const [current, setCurrent] = useState(0)
  const [loaded, setLoaded] = useState(false)
  const [hinting, setHinting] = useState(true)
  const shop = shops[current]
  const embed = shop && canEmbed(shop, window.location.origin)

  useEffect(() => { setLoaded(false); setHinting(true) }, [shop?.url])
  // 卡网外壳加载完后商品还要等几秒才出来，而跨站页面里有没有内容又看不到，所以提示多留一会儿
  useEffect(() => {
    if (!loaded) return
    const timer = window.setTimeout(() => setHinting(false), 4000)
    return () => window.clearTimeout(timer)
  }, [loaded])

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        // 付款时要切到手机或别的窗口，点到外面不能把没付完的页面关掉
        onInteractOutside={(event) => event.preventDefault()}
        className={cn(
          "gap-0 overflow-hidden p-0 sm:p-0",
          shop && "h-[calc(100dvh-1rem)] grid-rows-[minmax(0,1fr)_auto] sm:h-[min(56rem,calc(100dvh-2rem))] sm:max-w-[min(96rem,calc(100vw-3rem))] md:grid-cols-[minmax(0,1fr)_18rem] md:grid-rows-1",
        )}
      >
        {shop ? (
          <div className="flex min-h-0 min-w-0 flex-col border-b md:border-r md:border-b-0">
            <div className="flex items-center gap-1.5 border-b px-3 py-2 pr-12 md:pr-3">
              <div className="flex min-w-0 flex-1 gap-1 overflow-x-auto">
                {shops.map((item, index) => (
                  <button
                    key={item.url}
                    type="button"
                    aria-pressed={index === current}
                    onClick={() => setCurrent(index)}
                    className={cn(
                      "h-8 shrink-0 cursor-pointer rounded-md px-2.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring",
                      index === current ? "font-medium" : "text-muted-foreground hover:bg-accent",
                      index === current && shops.length > 1 && "bg-accent",
                    )}
                  >
                    {item.title}
                  </button>
                ))}
              </div>
              <Button asChild size="sm" variant="ghost" className="h-8 shrink-0">
                <a href={shop.url} target="_blank" rel="noopener noreferrer">新标签页打开<ArrowUpRight className="size-4" /></a>
              </Button>
            </div>
            <div className="relative min-h-0 flex-1 bg-white">
              {embed ? (
                <>
                  {hinting ? (
                    <p role="status" className="pointer-events-none absolute inset-x-0 bottom-4 z-10 mx-auto flex w-fit items-center gap-2 rounded-full bg-neutral-900/85 px-3 py-1.5 text-xs text-white">
                      <Loader2 className="size-3.5 animate-spin" />正在打开卡网，可能要等几秒
                    </p>
                  ) : null}
                  <ShopFrame key={shop.url} url={shop.url} title={`${channel.name} 的卡网`} onLoad={() => setLoaded(true)} />
                </>
              ) : (
                <div className="flex h-full flex-col items-center justify-center gap-3 bg-popover p-6 text-center">
                  <p className="text-sm text-muted-foreground">这个网站不允许嵌进别的页面，只能新开标签页买。买完回到这里兑换。</p>
                  <Button asChild><a href={shop.url} target="_blank" rel="noopener noreferrer">打开卡网<ArrowUpRight className="size-4" /></a></Button>
                </div>
              )}
            </div>
          </div>
        ) : null}
        <Redeem channel={channel} hasShop={!!shop} />
      </DialogContent>
    </Dialog>
  )
}

/** 卡网的电脑版页面是固定宽度，窄了会被切掉一截。 */
const DESKTOP_WIDTH = 1240

function ShopFrame({ url, title, onLoad }: { url: string; title: string; onLoad: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const [scale, setScale] = useState(1)

  useEffect(() => {
    // 手机和平板拿到的是手机版页面，不用缩
    if (!box.current || !window.matchMedia("(hover: hover) and (pointer: fine)").matches) return
    const observer = new ResizeObserver(([entry]) => setScale(Math.min(1, Math.max(0.5, entry.contentRect.width / DESKTOP_WIDTH))))
    observer.observe(box.current)
    return () => observer.disconnect()
  }, [])

  return (
    <div ref={box} className="absolute inset-0 overflow-hidden">
      <iframe
        src={url}
        title={title}
        onLoad={onLoad}
        // 不给 allow-top-navigation：店铺不能把整个后台页面跳走
        sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox"
        allow="clipboard-write"
        referrerPolicy="no-referrer"
        className="origin-top-left border-0"
        style={{ width: `${100 / scale}%`, height: `${100 / scale}%`, transform: scale < 1 ? `scale(${scale})` : undefined }}
      />
    </div>
  )
}

function Redeem({ channel, hasShop }: { channel: Channel; hasShop: boolean }) {
  const [code, setCode] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [balance, setBalance] = useState(channel.last_balance)
  const [done, setDone] = useState<string[]>([])
  const refresh = useTriggerRefresh()

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy || !code.trim()) return
    setBusy(true)
    setError(null)
    try {
      const result = await apiFetch<ChannelRedeemResult>(`/channels/${channel.id}/redeem`, { method: "POST", body: JSON.stringify({ code: code.trim() }) })
      setDone((list) => [redeemText(result), ...list])
      if (result.new_balance != null) setBalance(result.new_balance)
      setCode("")
      refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : "兑换失败")
    } finally {
      setBusy(false)
    }
  }

  async function paste() {
    try {
      setCode((await navigator.clipboard.readText()).trim())
    } catch {
      toast.message("浏览器没有允许读取剪贴板，请手动粘贴")
    }
  }

  return (
    <form onSubmit={submit} className="min-w-0 space-y-3 overflow-y-auto p-4 md:p-5">
      <div className="pr-8">
        <DialogTitle className="text-base">兑换到 {channel.name}</DialogTitle>
        <DialogDescription className="mt-1 text-sm">
          当前余额 <span className="font-medium text-foreground tabular-nums"><Amount value={balance} /></span>
        </DialogDescription>
      </div>
      <div className="flex gap-2">
        <Input value={code} onChange={(e) => setCode(e.target.value)} disabled={busy} aria-label="兑换码" placeholder="兑换码" autoComplete="off" className="min-w-0 font-mono" />
        <Button type="button" variant="outline" size="icon" onClick={() => void paste()} disabled={busy} aria-label="从剪贴板粘贴" title="从剪贴板粘贴"><ClipboardPaste className="size-4" /></Button>
      </div>
      {error ? <p role="alert" className="text-sm break-words text-danger">{error}</p> : null}
      <Button type="submit" className="w-full" disabled={busy || !code.trim()}>
        {busy ? <Loader2 className="size-4 animate-spin" /> : null}{busy ? "正在兑换…" : "兑换"}
      </Button>
      {done.length > 0 ? (
        <ul aria-live="polite" className="space-y-1 text-sm text-success">{done.map((text, index) => <li key={done.length - index}>{text}</li>)}</ul>
      ) : hasShop ? (
        <p className="text-xs leading-5 text-muted-foreground max-md:hidden">付款后复制卡密，粘贴到上面兑换。付款页打不开时，用「新标签页打开」。</p>
      ) : null}
    </form>
  )
}
