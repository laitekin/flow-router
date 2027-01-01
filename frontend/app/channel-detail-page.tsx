import { ErrorState } from "@/components/empty-state"
import { useCallback, useEffect, useState, type ReactNode } from "react"
import { Link, useBlocker, useNavigate, useParams, useSearchParams } from "react-router-dom"
import { ArrowUpRight, Check, ChevronsUpDown, CreditCard, Loader2, LogIn, RefreshCw, Store } from "lucide-react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { BalanceAlertActions, indexBalanceAlerts } from "@/components/monitor/balance-runway"
import { ChannelAPIKeysDialog, type ChannelAPIKeyInitialAction } from "@/components/monitor/channel-api-keys-dialog"
import { ChannelAvatar, ChannelMenu, ChannelStatusLabel, RunwayMeter, TypeLabel } from "@/components/monitor/channel-bits"
import { ChannelCatalogTab } from "@/components/monitor/channel-catalog-tab"
import { ChannelFormDialog } from "@/components/monitor/channel-form-dialog"
import { parseChannelDetailTab, type AlertIndex, type ChannelDetailTab } from "@/components/monitor/channel-list-utils"
import { ChannelOverviewTab } from "@/components/monitor/channel-overview-tab"
import { ChannelRechargeDialog } from "@/components/monitor/channel-recharge-dialog"
import { ChannelRedeemDialog } from "@/components/monitor/channel-redeem-dialog"
import { ChannelShopDialog } from "@/components/monitor/channel-shop-dialog"
import { useChannelShops } from "@/components/monitor/use-channel-shops"
import { SyncProgressStrip, redeemSummary, useChannelActions } from "@/components/monitor/use-channel-actions"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Panel } from "@/components/ui/panel"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import type { Channel } from "@/lib/api-types"
import { decimal, money, relativeTime } from "@/lib/format"
import { useBalanceAlerts, useChannelRouteRefs, useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

const TABS: { key: ChannelDetailTab; label: string }[] = [
  { key: "overview", label: "概览" },
  { key: "catalog", label: "分组与模型" },
  { key: "keys", label: "API 密钥" },
  { key: "billing", label: "充值与兑换" },
  { key: "config", label: "配置" },
]

const noop = () => {}

export default function ChannelDetailPage() {
  const id = Number(useParams().id)
  const channels = useChannels()
  const channel = channels.data?.find((item) => item.id === id)

  if (!channels.data) {
    return channels.error ? <ErrorState title="渠道没有读到" error={channels.error} onRetry={channels.refetch} /> : <LoadingPanel label="渠道加载中…" />
  }
  if (!channel) {
    return (
      <Panel className="px-5 py-24 text-center">
        <h2 className="text-lg font-semibold">找不到这个渠道</h2>
        <p className="mt-2 text-sm text-muted-foreground">它可能已被删除，或者链接有误。</p>
        <Button asChild className="mt-6"><Link to="/channels">返回上游渠道</Link></Button>
      </Panel>
    )
  }
  return <ChannelWorkspace key={channel.id} channel={channel} channels={channels.data} />
}

/** 只认识三种参数组合，其余一律忽略，避免拼出不完整的预填动作。 */
function parseKeyAction(params: URLSearchParams): ChannelAPIKeyInitialAction | undefined {
  const type = params.get("action")
  const name = params.get("group")
  if ((type !== "create" && type !== "migrate") || !name) return undefined
  const groupID = Number(params.get("group_id"))
  return { type, targetGroup: { id: Number.isInteger(groupID) && groupID > 0 ? groupID : null, name } }
}

function ChannelWorkspace({ channel, channels }: { channel: Channel; channels: Channel[] }) {
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const tab = parseChannelDetailTab(params.get("tab"))
  const alertsQuery = useBalanceAlerts()
  const alerts = indexBalanceAlerts(alertsQuery.data?.items)
  const alert = alerts[`channel:${channel.id}`]
  const { refs, error: refsError } = useChannelRouteRefs()
  const channelRefs = refs ? (refs.get(channel.id) ?? []) : null
  const actions = useChannelActions()
  const { shops, state: shopsState, search: searchShops } = useChannelShops(channel)
  const [buying, setBuying] = useState(false)
  const { confirm, dialog: leaveDialog } = useConfirm()
  const sync = actions.syncState[channel.id]
  const enabledRefs = channelRefs?.filter((ref) => ref.route.enabled !== false).length ?? 0

  // 配置未保存时，切标签、点侧边栏、关页面都要先确认
  const [dirty, setDirty] = useState(false)
  const blocker = useBlocker(({ currentLocation, nextLocation }) =>
    dirty && currentLocation.pathname + currentLocation.search !== nextLocation.pathname + nextLocation.search)
  useEffect(() => {
    if (blocker.state !== "blocked") return
    void confirm({
      title: "放弃未保存的修改？",
      description: "渠道配置还没有保存，离开后修改会丢失。",
      confirmLabel: "放弃修改",
      cancelLabel: "继续编辑",
      destructive: true,
    }).then((ok) => (ok ? blocker.proceed() : blocker.reset()))
  }, [blocker, confirm])
  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [dirty])

  const clearKeyAction = useCallback(() => setParams({ tab: "keys" }, { replace: true }), [setParams])

  return (
    <div className="space-y-6">
      {actions.dialog}
      {leaveDialog}
      {buying ? <ChannelShopDialog channel={channel} shops={shops} onClose={() => setBuying(false)} /> : null}

      <Panel>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-3 px-5 py-4">
          <ChannelAvatar channel={channel} className="size-11 rounded-xl text-base" />
          <h1 className="min-w-0"><ChannelSwitcher channel={channel} channels={channels} alerts={alerts} tab={tab} /></h1>
          <TypeLabel type={channel.type} />
          <ChannelStatusLabel channel={channel} alert={alert} />
          <div className="flex w-full flex-wrap items-center gap-2 sm:ml-auto sm:w-auto">
            <Button asChild variant="ghost" size="sm" className="text-muted-foreground">
              <a href={channel.site_url} target="_blank" rel="noopener noreferrer" aria-label="打开站点"><span className="max-sm:hidden">打开站点</span><ArrowUpRight className="size-4" /></a>
            </Button>
            <Button asChild variant="outline" size="sm"><Link to="?tab=billing"><CreditCard className="size-4" />充值</Link></Button>
            {shops.length > 0 ? <Button variant="outline" size="sm" onClick={() => setBuying(true)}><Store className="size-4" />买卡</Button> : null}
            <Button variant="outline" size="sm" disabled={actions.syncing} onClick={() => void actions.startStream(channel, "test-login")}>
              <LogIn className="size-4" />测试登录
            </Button>
            <Button size="sm" disabled={actions.syncing} onClick={() => void actions.startStream(channel, "sync")}>
              <RefreshCw className={cn("size-4", sync?.running && "animate-spin")} />同步
            </Button>
            <ChannelMenu channel={channel} actions={actions} compact onDeleted={() => navigate("/channels", { replace: true })} />
          </div>
        </div>

        {sync ? (
          <div className="px-5 pb-4"><SyncProgressStrip state={sync} /></div>
        ) : channel.last_error ? (
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-danger/20 bg-danger/5 px-5 py-3 text-sm">
            <p className="min-w-0 flex-1 break-words text-danger">{channel.last_error}</p>
            {tab === "config" ? null : <Button asChild variant="outline" size="sm" className="h-7 text-xs"><Link to="?tab=config">检查凭据</Link></Button>}
          </div>
        ) : null}

        <dl className="grid grid-cols-2 gap-px border-t border-border bg-border lg:grid-cols-4">
          <Fact label="当前余额" note={channel.last_balance_at ? `${relativeTime(channel.last_balance_at)}采集` : "尚未采集"}>
            <span title={multiplierNote(channel)}><Amount value={channel.last_balance} /></span>
          </Fact>
          <Fact label="可用时长" note={channel.balance_threshold > 0 ? `低于 ${money(channel.balance_threshold)} 时提醒` : "未设余额阈值"}
            action={<BalanceAlertActions kind="channel" id={channel.id} status={alert} onChanged={alertsQuery.refetch} />}
          >
            <RunwayMeter alert={alert} className="[&>span:last-child]:text-base [&>span:last-child]:font-medium" />
          </Fact>
          <Fact label="今日消费" note={`累计 ${money(channel.total_cost)}`}><Amount value={channel.today_cost} /></Fact>
          <Fact label="网关路由" note={channelRefs ? `共 ${channelRefs.length} 条引用` : "加载中…"}>
            {channelRefs ? <span className="tabular-nums">{enabledRefs}<span className="ml-1 text-sm font-normal text-muted-foreground">条启用</span></span> : "—"}
          </Fact>
        </dl>
      </Panel>

      <div>
        <nav className="-mx-4 flex gap-6 overflow-x-auto border-b border-border px-4 sm:mx-0 sm:px-1" aria-label="渠道详情">
          {TABS.map((item) => (
            <Link
              key={item.key}
              to={`?tab=${item.key}`}
              replace
              preventScrollReset
              aria-current={tab === item.key ? "page" : undefined}
              className={cn(
                "-mb-px border-b-2 pt-1 pb-3 text-sm whitespace-nowrap outline-none transition-colors focus-visible:text-brand",
                tab === item.key ? "border-brand font-medium text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
              )}
            >
              {item.label}
            </Link>
          ))}
        </nav>

        <div className="pt-6">
          {tab === "overview" ? <ChannelOverviewTab channel={channel} refs={channelRefs} refsError={refsError} /> : null}

          {tab === "catalog" ? (
            <ChannelCatalogTab
              channelID={channel.id}
              onCreateKey={(group) => {
                const next = new URLSearchParams({ tab: "keys", action: "create", group: group.name })
                if (group.id != null) next.set("group_id", String(group.id))
                setParams(next)
              }}
            />
          ) : null}

          {tab === "keys" ? (
            <Panel className="p-5">
              <ChannelAPIKeysDialog embedded open onOpenChange={clearKeyAction} channel={channel} initialAction={parseKeyAction(params)} />
            </Panel>
          ) : null}

          {tab === "billing" ? (
            <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)]">
              <Panel title={channel.type === "sub2api" && channel.subscription_enabled ? "充值与订阅" : "在线充值"} hint={multiplierNote(channel)}>
                <div className="p-5"><ChannelRechargeDialog embedded open onOpenChange={noop} channel={channel} /></div>
              </Panel>
              <Panel title="买卡与兑换">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-4 text-sm">
                  {shops.length > 0 ? (
                    <>
                      <p className="text-muted-foreground">买到卡密后直接在弹窗里兑换</p>
                      <Button size="sm" onClick={() => setBuying(true)}><Store className="size-4" />买卡</Button>
                    </>
                  ) : shopsState === "loading" ? (
                    <p className="flex items-center gap-2 text-muted-foreground"><Loader2 className="size-4 animate-spin" />正在找这个渠道的卡网…</p>
                  ) : shopsState === "error" ? (
                    <>
                      <p className="text-muted-foreground">没能读取卡网信息</p>
                      <Button variant="outline" size="sm" onClick={searchShops}>重试</Button>
                    </>
                  ) : (
                    <>
                      <p className="min-w-0 flex-1 text-muted-foreground">没找到这个渠道的卡网。知道地址的话，填到配置里的「充值链接」就会出现买卡按钮。</p>
                      <div className="flex gap-2">
                        <Button variant="ghost" size="sm" onClick={searchShops}>重新查找</Button>
                        <Button asChild variant="outline" size="sm"><Link to="?tab=config">去填写</Link></Button>
                      </div>
                    </>
                  )}
                </div>
                <div className="p-5"><ChannelRedeemDialog embedded open onOpenChange={noop} channel={channel} onSuccess={(result) => toast.success(redeemSummary(result))} /></div>
              </Panel>
            </div>
          ) : null}

          {tab === "config" ? (
            <div className="rounded-2xl border border-border bg-card shadow-card">
              <ChannelFormDialog embedded open onOpenChange={noop} channel={channel} onDirtyChange={setDirty} />
            </div>
          ) : null}
        </div>
      </div>
    </div>
  )
}

function multiplierNote(channel: Channel) {
  const rule = channel.recharge_multiplier_mode === "multiply" ? "余额 × 倍率" : "余额 / 倍率"
  const value = channel.recharge_multiplier
  return value != null && value > 0 ? `充值倍率 ${decimal(value, 4)}（${rule}）` : `充值倍率跟随上游（${rule}）`
}

function Fact({ label, note, action, children }: { label: string; note: ReactNode; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col bg-card px-5 py-4">
      <dt className="flex min-h-6 flex-wrap items-center justify-between gap-1 text-sm text-muted-foreground">{label}{action}</dt>
      <dd className="mt-1.5 flex h-8 items-center text-2xl font-semibold tracking-tight">{children}</dd>
      <dd className="mt-1 text-xs text-muted-foreground tabular-nums">{note}</dd>
    </div>
  )
}

function ChannelSwitcher({ channel, channels, alerts, tab }: { channel: Channel; channels: Channel[]; alerts: AlertIndex; tab: ChannelDetailTab }) {
  const [open, setOpen] = useState(false)
  const navigate = useNavigate()
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`当前渠道 ${channel.name}，点击切换`}
          className="-ml-2 flex items-center gap-1.5 rounded-lg px-2 py-1 text-xl font-semibold tracking-tight outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
        >
          <span className="max-w-64 truncate">{channel.name}</span>
          <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-0">
        <Command>
          <CommandInput placeholder="切换到其他渠道…" />
          <CommandList>
            <CommandEmpty>没有匹配的渠道</CommandEmpty>
            <CommandGroup>
              {channels.map((item) => (
                <CommandItem
                  key={item.id}
                  value={`${item.name} ${item.id}`}
                  onSelect={() => {
                    setOpen(false)
                    if (item.id !== channel.id) navigate(`/channels/${item.id}?tab=${tab}`)
                  }}
                >
                  <Check className={cn("size-4", item.id !== channel.id && "opacity-0")} />
                  <span className="min-w-0 flex-1 truncate">{item.name}</span>
                  <ChannelStatusLabel channel={item} alert={alerts[`channel:${item.id}`]} className="text-xs" />
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
