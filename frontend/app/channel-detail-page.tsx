import { useCallback, useEffect, useState, type ReactNode } from "react"
import { Link, useBlocker, useNavigate, useParams, useSearchParams } from "react-router-dom"
import { ArrowUpRight, Check, ChevronsUpDown, CreditCard, LogIn, RefreshCw } from "lucide-react"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { BalanceAlertActions, indexBalanceAlerts } from "@/components/monitor/balance-runway"
import { ChannelAPIKeysDialog, type ChannelAPIKeyInitialAction } from "@/components/monitor/channel-api-keys-dialog"
import { ChannelAvatar, ChannelMenu, ChannelStatusLabel, RunwayMeter, TypeLabel } from "@/components/monitor/channel-bits"
import { ChannelCatalogTab } from "@/components/monitor/channel-catalog-tab"
import { ChannelFormDialog } from "@/components/monitor/channel-form-dialog"
import { channelStatusOf, parseChannelDetailTab, type AlertIndex, type ChannelDetailTab } from "@/components/monitor/channel-list-utils"
import { ChannelOverviewTab } from "@/components/monitor/channel-overview-tab"
import { ChannelRechargeDialog } from "@/components/monitor/channel-recharge-dialog"
import { ChannelRedeemDialog } from "@/components/monitor/channel-redeem-dialog"
import { rechargeURLOf } from "@/components/monitor/recharge-url"
import { SyncProgressStrip, redeemSummary, useChannelActions } from "@/components/monitor/use-channel-actions"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Panel } from "@/components/ui/panel"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import type { Channel } from "@/lib/api-types"
import { channelHostLabel } from "@/lib/channel-avatar"
import { decimal, money, relativeTime } from "@/lib/format"
import { useBalanceAlerts, useChannelRates, useChannelRouteRefs, useChannels } from "@/lib/queries"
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
    return channels.error ? <p className="py-20 text-center text-sm text-danger" role="alert">渠道加载失败：{channels.error}</p> : <LoadingPanel label="渠道加载中…" />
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
  const status = channelStatusOf(channel, alert?.level)
  const { refs, error: refsError } = useChannelRouteRefs()
  const ratesCount = useChannelRates(channel.id, channel.only_created_key_groups_enabled, false).data?.length
  const channelRefs = refs ? (refs.get(channel.id) ?? []) : null
  const actions = useChannelActions()
  const { confirm, dialog: leaveDialog } = useConfirm()
  const sync = actions.syncState[channel.id]
  const enabledRefs = channelRefs?.filter((ref) => ref.route.enabled !== false).length ?? 0
  const host = channelHostLabel(channel.site_url)
  const heroWash =
    status === "failed" || alert?.level === "exhausted" || alert?.level === "critical"
      ? "from-danger/10 via-danger/[0.03] to-transparent"
      : status === "low"
        ? "from-warning/10 via-warning/[0.03] to-transparent"
        : "from-brand/10 via-brand/[0.03] to-transparent"
  const balanceTone =
    status === "failed" || alert?.level === "exhausted" || alert?.level === "critical"
      ? "text-danger"
      : status === "low"
        ? "text-warning"
        : "text-foreground"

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

  const tabCount = (key: ChannelDetailTab): number | undefined => {
    if (key === "catalog" && ratesCount) return ratesCount
    if (key === "overview" && channelRefs && channelRefs.length > 0) return channelRefs.length
    return undefined
  }

  return (
    <div className="space-y-6">
      {actions.dialog}
      {leaveDialog}

      <Panel className="relative">
        <div aria-hidden className={cn("pointer-events-none absolute inset-x-0 top-0 h-28 bg-linear-to-b", heroWash)} />
        <div className="relative flex flex-wrap items-center gap-4 px-5 py-5 lg:px-6">
          <ChannelAvatar name={channel.name} size="lg" dimmed={!channel.monitor_enabled} />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="min-w-0"><ChannelSwitcher channel={channel} channels={channels} alerts={alerts} tab={tab} /></h1>
              <TypeLabel type={channel.type} />
              <ChannelStatusLabel channel={channel} alert={alert} />
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 font-mono text-xs text-muted-foreground">
              {host ? <span>{host}</span> : null}
              {channel.username ? (
                <>
                  <span className="opacity-40">·</span>
                  <span>{channel.username}</span>
                </>
              ) : null}
              <span className="opacity-40">·</span>
              <span>{channel.last_balance_at ? `${relativeTime(channel.last_balance_at)}采集` : "尚未采集"}</span>
            </div>
          </div>

          <div className="flex w-full flex-wrap items-center gap-2 sm:ml-auto sm:w-auto">
            <Button asChild variant="ghost" size="sm" className="text-muted-foreground hover:text-foreground">
              <a href={channel.site_url} target="_blank" rel="noopener noreferrer" aria-label="打开站点">
                <span className="max-sm:hidden">打开站点</span>
                <ArrowUpRight className="size-4" />
              </a>
            </Button>
            <Button variant="outline" size="sm" disabled={actions.syncing} onClick={() => void actions.startStream(channel, "test-login")}>
              <LogIn className="size-4" />测试登录
            </Button>
            <Button variant="outline" size="sm" disabled={actions.syncing} onClick={() => void actions.startStream(channel, "sync")}>
              <RefreshCw className={cn("size-4", sync?.running && "animate-spin")} />同步
            </Button>
            {tab === "billing" ? null : (
              <Button asChild size="sm">
                <Link to="?tab=billing" replace preventScrollReset>
                  <CreditCard className="size-4" />充值
                </Link>
              </Button>
            )}
            <ChannelMenu channel={channel} actions={actions} compact onDeleted={() => navigate("/channels", { replace: true })} />
          </div>
        </div>

        {sync ? (
          <div className="px-5 pb-4 lg:px-6"><SyncProgressStrip state={sync} /></div>
        ) : channel.last_error ? (
          <div className="mx-5 mb-4 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border border-danger/25 bg-danger/5 px-4 py-3 text-sm lg:mx-6">
            <p className="min-w-0 flex-1 break-words text-danger">{channel.last_error}</p>
            {tab === "config" ? null : (
              <Button asChild variant="outline" size="sm" className="h-7 text-xs">
                <Link to="?tab=config">检查凭据</Link>
              </Button>
            )}
          </div>
        ) : null}

        <dl className="grid grid-cols-2 gap-3 px-5 pb-5 lg:grid-cols-4 lg:px-6">
          <Fact label="当前余额" note={multiplierNote(channel)}>
            <span className={cn("font-mono", balanceTone)}>
              <Amount value={channel.last_balance} />
            </span>
          </Fact>
          <Fact
            label="预计可用"
            note={channel.balance_threshold > 0 ? `低于 ${money(channel.balance_threshold)} 时提醒` : "未设余额阈值"}
            action={<BalanceAlertActions kind="channel" id={channel.id} status={alert} rechargeURL={rechargeURLOf(channel)} onChanged={alertsQuery.refetch} />}
          >
            <RunwayMeter alert={alert} className="[&>span:last-child]:text-base [&>span:last-child]:font-semibold" />
          </Fact>
          <Fact label="今日消费" note={`累计 ${money(channel.total_cost)}`}>
            <span className="font-mono text-money">
              <Amount value={channel.today_cost} />
            </span>
          </Fact>
          <Fact label="关联网关路由" note={channelRefs ? `共 ${channelRefs.length} 条引用` : "加载中…"}>
            {channelRefs ? (
              <span className="font-mono tabular-nums">
                {enabledRefs}
                <span className="ml-1.5 font-sans text-xs font-medium text-success">条启用</span>
              </span>
            ) : "—"}
          </Fact>
        </dl>

        <nav className="flex gap-1 overflow-x-auto border-t border-border/70 px-4 lg:px-5" aria-label="渠道详情">
          {TABS.map((item) => {
            const count = tabCount(item.key)
            const active = tab === item.key
            return (
              <Link
                key={item.key}
                to={`?tab=${item.key}`}
                replace
                preventScrollReset
                aria-current={active ? "page" : undefined}
                className={cn(
                  "relative flex items-center gap-1.5 px-3 py-3 text-[13.5px] whitespace-nowrap outline-none transition-colors focus-visible:text-brand",
                  active ? "font-medium text-brand" : "text-muted-foreground hover:text-foreground",
                )}
              >
                <span>{item.label}</span>
                {count != null ? (
                  <span
                    className={cn(
                      "rounded-full px-1.5 py-0.5 font-mono text-[10.5px] leading-none tabular-nums",
                      active ? "bg-brand/12 text-brand" : "bg-muted text-muted-foreground",
                    )}
                  >
                    {count}
                  </span>
                ) : null}
                {active ? <span className="absolute inset-x-2 bottom-0 h-[2.5px] rounded-t-full bg-brand" /> : null}
              </Link>
            )
          })}
        </nav>
      </Panel>

      <div>
        <div className="pt-0">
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
              <Panel title="兑换码">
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
    <div className="flex min-w-0 flex-col rounded-xl border border-border/75 bg-muted/35 px-4 py-3.5 transition-colors hover:border-border">
      <dt className="flex min-h-5 flex-wrap items-center justify-between gap-1 text-xs font-medium text-muted-foreground">{label}{action}</dt>
      <dd className="mt-1.5 flex h-8 items-center text-2xl font-semibold tracking-tight">{children}</dd>
      <dd className="mt-1 truncate text-[11px] text-muted-foreground tabular-nums">{note}</dd>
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
          className="-ml-1.5 flex items-center gap-1.5 rounded-lg px-1.5 py-0.5 text-xl font-semibold tracking-tight outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
        >
          <span className="max-w-64 truncate">{channel.name}</span>
          <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 rounded-xl p-0">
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
                  <Check className={cn("size-4 shrink-0 text-brand", item.id !== channel.id && "opacity-0")} />
                  <ChannelAvatar name={item.name} size="sm" />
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
