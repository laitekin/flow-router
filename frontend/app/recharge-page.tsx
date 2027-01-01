import { EmptyState, ErrorState } from "@/components/empty-state"
import { useEffect, useMemo, useRef, useState } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { ArrowUpRight, Check, Loader2, RefreshCw } from "lucide-react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { indexBalanceAlerts } from "@/components/monitor/balance-runway"
import { ChannelShopDialog } from "@/components/monitor/channel-shop-dialog"
import { ChannelAvatar, RunwayMeter, TypeLabel } from "@/components/monitor/channel-bits"
import { channelHost, filterAndSortChannels, type AlertIndex } from "@/components/monitor/channel-list-utils"
import { PaymentQR, openFormInNewTab } from "@/components/monitor/payment-launch"
import { PAYMENT_LABEL, rechargeBlocker, type RechargeProbe } from "@/components/monitor/recharge-utils"
import { rechargeURLOf } from "@/components/monitor/recharge-url"
import { useRechargeProbes } from "@/components/monitor/use-recharge-probes"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { useIsMobile } from "@/hooks/use-mobile"
import { apiFetch } from "@/lib/api"
import type { Channel, ChannelRechargeLaunch, ChannelShop, RechargePaymentMethod } from "@/lib/api-types"
import { dateTime, decimal, formatCompactNumber, money } from "@/lib/format"
import { useBalanceAlerts, useChannelRequests, useChannels } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

const PRESETS = [10, 20, 50, 100, 200, 500]
const METHODS: RechargePaymentMethod[] = ["alipay", "wxpay"]
const LAST_USED_KEY = "flow-router:recharge-last"

function readLastUsed(): { amount?: string; method?: RechargePaymentMethod } {
  try {
    const saved = JSON.parse(localStorage.getItem(LAST_USED_KEY) ?? "{}")
    return { amount: Number(saved.amount) > 0 ? String(saved.amount) : undefined, method: METHODS.find((m) => m === saved.method) }
  } catch {
    return {}
  }
}

interface Order {
  launch: ChannelRechargeLaunch
  balanceBefore: number | null
}

export default function RechargePage() {
  const channels = useChannels()
  const alerts = indexBalanceAlerts(useBalanceAlerts().data?.items)
  const requests = useChannelRequests()
  const list = useMemo(
    () => filterAndSortChannels(channels.data ?? [], {}, { query: "", status: "all", type: "all", sort: "usage_desc", requests }),
    [channels.data, requests],
  )
  if (!channels.data) {
    return channels.error ? <ErrorState title="渠道没有读到" error={channels.error} onRetry={channels.refetch} /> : <LoadingPanel label="渠道加载中…" />
  }
  if (list.length === 0) return <EmptyState title="还没有可以充值的渠道" action={<Button asChild size="sm"><Link to="/channels">去导入渠道</Link></Button>}>导入上游渠道后，在这里给它们充值。</EmptyState>
  return <RechargeDesk channels={list} alerts={alerts} requests={requests} />
}

function RechargeDesk({ channels, alerts, requests }: { channels: Channel[]; alerts: AlertIndex; requests: Record<number, number> }) {
  const [params, setParams] = useSearchParams()
  const [lastUsed] = useState(readLastUsed)
  const [amountText, setAmountText] = useState(lastUsed.amount ?? "50")
  const [method, setMethod] = useState<RechargePaymentMethod>(lastUsed.method ?? "alipay")
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [order, setOrder] = useState<Order | null>(null)
  const isMobile = useIsMobile()
  const checkoutRef = useRef<HTMLDivElement>(null)
  const { probes, retry } = useRechargeProbes(channels.map((channel) => channel.id))

  const [shops, setShops] = useState<Record<number, ChannelShop[]>>({})
  const [buying, setBuying] = useState<Channel | null>(null)
  // 找不到卡网不影响充值和兑换，失败时不打扰
  const loadShops = (refresh = false) => {
    apiFetch<Record<number, ChannelShop[]>>(`/channels/shops${refresh ? "?refresh=1" : ""}`).then(setShops).catch(() => {})
  }
  useEffect(() => loadShops(), [])

  const amount = Number(amountText)
  const selected = channels.find((channel) => channel.id === Number(params.get("channel")))
  const selectedProbe = selected ? probes[selected.id] : undefined
  const info = selectedProbe?.state === "ready" ? selectedProbe.info : null
  const blocker = info ? rechargeBlocker(info, amount, method) : null
  const usable = channels.filter((channel) => !isUnavailable(probes[channel.id]))
  const unavailable = channels.filter((channel) => isUnavailable(probes[channel.id]))
  const checking = channels.filter((channel) => (probes[channel.id]?.state ?? "loading") === "loading").length

  /** 金额、方式或渠道一变，之前那张付款码就不再对应，必须收起来。 */
  function resetOrder() {
    setOrder(null)
    setError(null)
  }

  function select(channel: Channel) {
    resetOrder()
    setParams({ channel: String(channel.id) }, { replace: true })
  }

  async function submit() {
    if (!selected || !info || blocker) return
    setSubmitting(true)
    setError(null)
    try {
      const launch = await apiFetch<ChannelRechargeLaunch>(`/channels/${selected.id}/recharge`, {
        method: "POST",
        body: JSON.stringify({
          amount,
          payment_method: method,
          is_mobile: info.alipay_force_qrcode && method === "alipay" ? false : isMobile,
        }),
      })
      if (!(launch.qr_code || launch.pay_url || (launch.form_action && launch.form_fields))) throw new Error("上游没有返回付款码或支付链接")
      localStorage.setItem(LAST_USED_KEY, JSON.stringify({ amount, method }))
      setOrder({ launch, balanceBefore: selected.last_balance ?? null })
      if (launch.mode !== "qrcode") openPayment(launch)
    } catch (e) {
      setError(e instanceof Error ? e.message : "下单失败")
    } finally {
      setSubmitting(false)
    }
  }

  useEffect(() => {
    if (order && isMobile) checkoutRef.current?.scrollIntoView({ block: "center", behavior: "smooth" })
  }, [order, isMobile])

  return (
    <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_19rem] xl:grid-cols-[minmax(0,1fr)_22rem]">
      <div className="min-w-0 space-y-6">
        <Panel className="space-y-5 p-5">
          <fieldset>
            <legend className="mb-2.5 text-sm font-semibold">充多少</legend>
            <div className="flex flex-wrap gap-2">
              {PRESETS.map((value) => (
                <Choice key={value} active={amount === value} onClick={() => { setAmountText(String(value)); resetOrder() }} className="min-w-16 tabular-nums">
                  {value}
                </Choice>
              ))}
              <Input
                value={amountText}
                onChange={(event) => { setAmountText(event.target.value); resetOrder() }}
                inputMode="decimal"
                aria-label="自定义充值金额"
                placeholder="其他金额"
                className={cn("h-10 w-28 tabular-nums", !PRESETS.includes(amount) && amount > 0 && "border-foreground")}
              />
            </div>
          </fieldset>
          <fieldset>
            <legend className="mb-2.5 text-sm font-semibold">怎么付</legend>
            <div className="flex gap-2">
              {METHODS.map((value) => (
                <Choice key={value} active={method === value} onClick={() => { setMethod(value); resetOrder() }} className="min-w-24">
                  {PAYMENT_LABEL[value]}
                </Choice>
              ))}
            </div>
          </fieldset>
        </Panel>

        <Panel
          title="充到哪个渠道"
          hint={<span className="max-sm:hidden">{checking > 0 ? `正在检查 ${checking} 个渠道是否支持…` : "常用的排在前面"}</span>}
          action={
            <Button variant="ghost" size="sm" disabled={checking > 0} onClick={() => { retry(channels.map((channel) => channel.id)); loadShops(true) }}>
              <RefreshCw className={cn("size-4", checking > 0 && "animate-spin")} />重新检查
            </Button>
          }
        >
          <ul className="divide-y divide-border">
            {usable.map((channel) => {
              const probe = probes[channel.id]
              const reason = probe?.state === "ready" ? rechargeBlocker(probe.info, amount, method) : null
              return (
                <li key={channel.id} className="flex items-center">
                  <button
                    type="button"
                    disabled={reason != null}
                    aria-pressed={selected?.id === channel.id}
                    onClick={() => select(channel)}
                    className={cn(
                      "flex min-w-0 flex-1 items-center gap-3 py-3 pr-3 pl-5 text-left outline-none transition-colors focus-visible:bg-muted",
                      reason ? "cursor-not-allowed opacity-45" : "hover:bg-muted/50",
                      selected?.id === channel.id && !reason && "bg-muted",
                    )}
                  >
                    <ChannelSummary channel={channel} note={requests[channel.id] ? `近 7 天 ${formatCompactNumber(requests[channel.id])} 次请求` : channelHost(channel.site_url)} />
                    <span className="hidden w-34 sm:block"><RunwayMeter alert={alerts[`channel:${channel.id}`]} /></span>
                    <span className="w-20 text-right text-[15px] font-semibold"><Amount value={channel.last_balance} /></span>
                    <span className="flex w-14 justify-end text-xs sm:w-18 text-muted-foreground">
                      {probe?.state !== "ready" ? <Loader2 className="size-4 animate-spin" aria-label="检查中" /> : reason ?? <Radio checked={selected?.id === channel.id} />}
                    </span>
                  </button>
                  <ShopButton shops={shops[channel.id]} onClick={() => setBuying(channel)} />
                </li>
              )
            })}
          </ul>
          {unavailable.length > 0 ? (
            <>
              <p className="border-y border-border bg-muted/60 px-5 py-2 text-xs text-muted-foreground">这些渠道不能扫码充值，可以买卡或用兑换码</p>
              <ul className="divide-y divide-border">
                {unavailable.map((channel) => {
                  const probe = probes[channel.id]
                  const message = probe?.state === "error" ? probe.message : undefined
                  return (
                    <li key={channel.id} className="flex items-center gap-1 py-3 pl-5">
                      <span className="flex min-w-0 flex-1 items-center gap-3 opacity-55" aria-disabled title={message}>
                        <ChannelSummary channel={channel} note={message ? `读取失败：${message}` : "上游没有开通支付宝或微信"} />
                      </span>
                      {message ? (
                        <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => retry([channel.id])}>重试</Button>
                      ) : null}
                      <Button asChild variant="ghost" size="sm" className="h-7 px-2 text-xs">
                        <a href={rechargeURLOf(channel)} target="_blank" rel="noopener noreferrer">去站点<ArrowUpRight className="size-3.5" /></a>
                      </Button>
                      <ShopButton shops={shops[channel.id]} onClick={() => setBuying(channel)} />
                    </li>
                  )
                })}
              </ul>
            </>
          ) : null}
        </Panel>
      </div>

      <div ref={checkoutRef} className={cn("lg:sticky lg:top-22", !order && "max-lg:sticky max-lg:bottom-3 max-lg:z-10")}>
        <Panel className={cn("p-5", !order && "max-lg:shadow-xl")}>
          {order && selected ? (
            <Payment order={order} channel={selected} amount={amount} method={method} onBack={resetOrder} />
          ) : (
            <>
              <p className="text-sm text-muted-foreground">
                {selected ? <>充到 <span className="font-medium text-foreground">{selected.name}</span></> : "先从列表里选一个渠道"}
              </p>
              <p className="mt-1 text-3xl font-semibold tracking-tight tabular-nums">{amount > 0 ? decimal(amount) : "—"}</p>
              <p className="mt-1 text-xs text-muted-foreground">
                {info?.amount_label === "充值数量" ? "这是充值数量，实付金额以支付页为准" : `用${PAYMENT_LABEL[method]}付款`}
              </p>
              {selected && isUnavailable(selectedProbe) ? (
                <p className="mt-3 text-sm text-warning">{selected.name} 不能扫码充值，请换一个渠道，或在列表里买卡、用兑换码。</p>
              ) : blocker ? (
                <p className="mt-3 text-sm text-warning">{blocker}</p>
              ) : null}
              {info?.help_text ? <p className="mt-3 max-h-28 overflow-y-auto rounded-lg bg-muted px-3 py-2 text-xs whitespace-pre-wrap text-muted-foreground">{info.help_text}</p> : null}
              {error ? <p className="mt-3 text-sm break-words text-danger" role="alert">{error}</p> : null}
              <Button className="mt-4 w-full" size="lg" disabled={!selected || !info || blocker != null || submitting} onClick={() => void submit()}>
                {submitting || (selected && selectedProbe?.state === "loading") ? <Loader2 className="size-4 animate-spin" /> : null}
                {submitting ? "正在下单…" : "生成付款码"}
              </Button>
            </>
          )}
        </Panel>
      </div>
      {buying ? <ChannelShopDialog key={buying.id} channel={buying} shops={shops[buying.id] ?? []} onClose={() => setBuying(null)} /> : null}
    </div>
  )
}

/** 有卡网的渠道可以买了再兑换；没有的只能填兑换码。 */
function ShopButton({ shops, onClick }: { shops?: ChannelShop[]; onClick: () => void }) {
  return (
    <Button variant={shops?.length ? "outline" : "ghost"} size="sm" className="mr-4 h-8 w-16 shrink-0 px-0 text-xs" onClick={onClick}>
      {shops?.length ? "买卡" : "兑换码"}
    </Button>
  )
}

function isUnavailable(probe: RechargeProbe | undefined) {
  return probe?.state === "unsupported" || probe?.state === "error"
}

function openPayment(launch: ChannelRechargeLaunch) {
  if (launch.form_action && launch.form_fields) openFormInNewTab(launch.form_action, launch.form_fields)
  else if (launch.pay_url && /^https?:\/\//i.test(launch.pay_url)) window.open(launch.pay_url, "_blank", "noopener,noreferrer")
}

/** 下单成功后：扫码或去支付页，付完可以直接核对余额。 */
function Payment({ order, channel, amount, method, onBack }: { order: Order; channel: Channel; amount: number; method: RechargePaymentMethod; onBack: () => void }) {
  const [checking, setChecking] = useState(false)
  const refresh = useTriggerRefresh()
  const { launch, balanceBefore } = order
  const isQR = launch.mode === "qrcode" && !!launch.qr_code

  async function checkBalance() {
    setChecking(true)
    try {
      const result = await apiFetch<{ ok: boolean; error?: string }>(`/channels/${channel.id}/refresh-balance`, { method: "POST" })
      if (!result.ok) throw new Error(result.error || "刷新余额失败")
      const latest = (await apiFetch<Channel>(`/channels/${channel.id}`)).last_balance ?? null
      refresh()
      if (latest != null && latest > (balanceBefore ?? 0)) toast.success(`已到账，${channel.name} 余额 ${money(latest)}`)
      else toast.info(`余额还是 ${money(latest)}，上游到账可能要等一两分钟`)
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "刷新余额失败")
    } finally {
      setChecking(false)
    }
  }

  return (
    <div className="text-center">
      <p className="text-sm text-muted-foreground">
        充到 <Link to={`/channels/${channel.id}`} className="font-medium text-foreground hover:underline">{channel.name}</Link>
      </p>
      <p className="mt-1 text-3xl font-semibold tracking-tight tabular-nums">{decimal(amount)}</p>
      {isQR ? (
        <div className="mt-4 flex flex-col items-center gap-3">
          <PaymentQR code={launch.qr_code!} />
          <p className="text-sm">用{PAYMENT_LABEL[method]}扫码付款</p>
        </div>
      ) : (
        <div className="mt-4 space-y-3">
          <p className="text-sm text-muted-foreground">支付页已在新标签页打开。没看到的话，可能被浏览器拦截了。</p>
          <Button variant="outline" className="w-full" onClick={() => openPayment(launch)}>打开支付页<ArrowUpRight className="size-4" /></Button>
        </div>
      )}
      {launch.expires_at ? <p className="mt-2 text-xs text-muted-foreground">{dateTime(launch.expires_at)} 前有效</p> : null}
      <Button className="mt-5 w-full" disabled={checking} onClick={() => void checkBalance()}>
        {checking ? <Loader2 className="size-4 animate-spin" /> : null}我已付款，核对余额
      </Button>
      <Button variant="ghost" size="sm" className="mt-2 text-muted-foreground" onClick={onBack}>返回修改</Button>
    </div>
  )
}

function ChannelSummary({ channel, note }: { channel: Channel; note: string }) {
  return (
    <>
      <ChannelAvatar channel={channel} />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-2"><span className="truncate text-sm font-semibold">{channel.name}</span><span className="max-sm:hidden"><TypeLabel type={channel.type} /></span></span>
        <span className="block truncate text-xs text-muted-foreground tabular-nums">{note}</span>
      </span>
    </>
  )
}

function Radio({ checked }: { checked: boolean }) {
  return (
    <span className={cn("flex size-5 items-center justify-center rounded-full border", checked ? "border-primary bg-primary text-primary-foreground" : "border-input")} aria-hidden>
      {checked ? <Check className="size-3.5" strokeWidth={3} /> : null}
    </span>
  )
}

function Choice({ active, onClick, className, children }: { active: boolean; onClick: () => void; className?: string; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        "h-10 rounded-lg border px-4 text-sm font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
        active ? "border-primary bg-primary text-primary-foreground" : "border-input hover:bg-muted",
        className,
      )}
    >
      {children}
    </button>
  )
}
