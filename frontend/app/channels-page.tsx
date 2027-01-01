import { SplitDetail } from "@/components/split-detail"
import { ChannelPeek } from "@/components/monitor/channel-peek"
import { ChannelStatusLabel } from "@/components/monitor/channel-bits"
import { ErrorState, NoMatches } from "@/components/empty-state"
import { useMemo, useState } from "react"
import { useSearchParams } from "react-router-dom"
import { ChevronLeft, ChevronRight, LayoutGrid, Pause, Play, Plus, RefreshCw, Rows3, Search, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { LoadingPanel } from "@/components/load-boundary"
import { indexBalanceAlerts } from "@/components/monitor/balance-runway"
import { ChannelCards } from "@/components/monitor/channel-cards"
import {
  CHANNELS_VIEW_STORAGE_KEY, countByStatus, filterAndSortChannels, type ChannelSort, type StatusFilter,
} from "@/components/monitor/channel-list-utils"
import { ChannelTable } from "@/components/monitor/channel-table"
import { useChannelActions } from "@/components/monitor/use-channel-actions"
import { useIsMobile } from "@/hooks/use-mobile"
import { useAddChannel } from "@/lib/add-channel-context"
import type { Channel } from "@/lib/api-types"
import { useBalanceAlerts, useChannelRequests, useChannelRouteRefs, useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

type View = "table" | "card"

const STATUS_TABS: { key: StatusFilter; label: string }[] = [
  { key: "all", label: "全部" },
  { key: "attention", label: "需处理" },
  { key: "healthy", label: "健康" },
  { key: "paused", label: "已暂停" },
]

const SORTS: { key: ChannelSort; label: string }[] = [
  { key: "usage_desc", label: "常用优先" },
  { key: "default", label: "手动排序" },
  { key: "runway_asc", label: "可用时长最短" },
  { key: "balance_asc", label: "余额最低" },
  { key: "today_cost_desc", label: "今日消费最高" },
  { key: "name_asc", label: "按名称" },
]

const PAGE_SIZE: Record<View, number> = { table: 30, card: 12 }

export default function ChannelsPage() {
  const [params, setParams] = useSearchParams()
  const channelsQuery = useChannels()
  const alertsQuery = useBalanceAlerts()
  const { refs } = useChannelRouteRefs()
  const requests = useChannelRequests()
  const actions = useChannelActions()
  const { openAdd } = useAddChannel()
  const isMobile = useIsMobile()
  const [preferredView, setView] = useState<View>(() => (localStorage.getItem(CHANNELS_VIEW_STORAGE_KEY) === "card" ? "card" : "table"))
  // 窄屏放不下十列表格，固定用卡片；用户在桌面端的偏好保持不变
  const view: View = isMobile ? "card" : preferredView
  const [page, setPage] = useState(1)
  const [selected, setSelected] = useState<Set<number>>(new Set())

  const channels = useMemo(() => channelsQuery.data ?? [], [channelsQuery.data])
  const alerts = useMemo(() => indexBalanceAlerts(alertsQuery.data?.items), [alertsQuery.data])
  const query = params.get("q") ?? ""
  const status = STATUS_TABS.find((tab) => tab.key === params.get("status"))?.key ?? "all"
  const sort = SORTS.find((item) => item.key === params.get("sort"))?.key ?? "usage_desc"
  const rawType = params.get("type")
  const type: "all" | Channel["type"] = rawType === "sub2api" || rawType === "newapi" ? rawType : "all"

  const counts = useMemo(() => countByStatus(channels, alerts), [channels, alerts])
  const filtered = useMemo(
    () => filterAndSortChannels(channels, alerts, { query, status, type, sort, requests }),
    [channels, alerts, query, status, type, sort, requests],
  )
  const pages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE[view]))
  const current = Math.min(page, pages)
  const visible = filtered.slice((current - 1) * PAGE_SIZE[view], current * PAGE_SIZE[view])
  // 只对当前筛选结果里的选中项操作，避免误伤已经看不见的渠道
  const selectedChannels = view === "table" ? filtered.filter((channel) => selected.has(channel.id)) : []

  function setFilter(key: string, value: string, fallback: string) {
    setPage(1)
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev)
        if (value === fallback) next.delete(key)
        else next.set(key, value)
        return next
      },
      { replace: true },
    )
  }

  const peeked = channels.find((channel) => channel.id === Number(params.get("open")))
  /** 打开是新的一步，能后退；换一个和关掉不算 */
  function peek(id: number | null) {
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      if (id === null || id === peeked?.id) next.delete("open")
      else next.set("open", String(id))
      return next
    }, { replace: !!peeked })
  }
  function movePeek(step: 1 | -1) {
    const next = visible[visible.findIndex((channel) => channel.id === peeked?.id) + step]
    if (peeked && next) peek(next.id)
  }

  function changeView(next: View) {
    setView(next)
    setPage(1)
    localStorage.setItem(CHANNELS_VIEW_STORAGE_KEY, next)
  }

  if (!channelsQuery.data) {
    return channelsQuery.error ? (
      <ErrorState title="渠道列表没有读到" error={channelsQuery.error} onRetry={channelsQuery.refetch} />
    ) : (
      <LoadingPanel shape="table" label="渠道加载中…" />
    )
  }

  if (channels.length === 0) {
    return (
      <Panel className="px-5 py-24 text-center">
        <h2 className="text-lg font-semibold">导入第一个渠道</h2>
        <p className="mx-auto mt-2 max-w-md text-sm text-muted-foreground">填写 Sub2API 或 NewAPI 站点地址，系统会自动识别类型，并开始采集余额与分组倍率。</p>
        <Button className="mt-6" onClick={openAdd}><Plus className="size-4" />导入渠道</Button>
      </Panel>
    )
  }

  const empty = <NoMatches title="没有符合条件的渠道" onClear={() => setParams({}, { replace: true })} />

  return (
    <div className="space-y-4">
      {actions.dialog}

      <div className="flex flex-wrap items-center gap-x-3 gap-y-3">
        <div className="relative w-full sm:w-64">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" strokeWidth={1.75} />
          <Input
            value={query}
            onChange={(event) => setFilter("q", event.target.value, "")}
            placeholder="搜索名称、地址、账号或错误"
            aria-label="搜索渠道"
            className="bg-card pl-9"
          />
        </div>

        <div className="-mx-4 flex max-w-[100vw] gap-1 overflow-x-auto px-4 sm:mx-0 sm:px-0" role="group" aria-label="按状态筛选">
          {STATUS_TABS.map((tab) => (
            <button
              key={tab.key}
              type="button"
              aria-pressed={status === tab.key}
              onClick={() => setFilter("status", tab.key, "all")}
              className={cn(
                "flex h-9 items-center gap-1.5 rounded-xl px-3 text-sm font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
                status === tab.key ? "bg-primary/8 text-brand dark:bg-primary/12" : "text-muted-foreground hover:text-foreground",
              )}
            >
              {tab.label}
              <span className={cn("text-xs tabular-nums", tab.key === "attention" && counts.attention > 0 ? "font-medium text-danger" : "opacity-60")}>
                {counts[tab.key]}
              </span>
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
          <Select value={type} onValueChange={(value) => setFilter("type", value, "all")}>
            <SelectTrigger className="bg-card" aria-label="渠道类型"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="all">全部类型</SelectItem>
              <SelectItem value="sub2api">Sub2API</SelectItem>
              <SelectItem value="newapi">NewAPI</SelectItem>
            </SelectContent>
          </Select>
          <Select value={sort} onValueChange={(value) => setFilter("sort", value, "usage_desc")}>
            <SelectTrigger className="bg-card" aria-label="排序方式"><SelectValue /></SelectTrigger>
            <SelectContent>
              {SORTS.map((item) => <SelectItem key={item.key} value={item.key}>{item.label}</SelectItem>)}
            </SelectContent>
          </Select>
          <div className="hidden rounded-lg border border-input md:flex bg-card p-0.5" role="group" aria-label="视图">
            {([["table", "表格", Rows3], ["card", "卡片", LayoutGrid]] as const).map(([key, label, Icon]) => (
              <button
                key={key}
                type="button"
                aria-pressed={view === key}
                aria-label={`${label}视图`}
                title={`${label}视图`}
                onClick={() => changeView(key)}
                className={cn(
                  "flex size-7.5 items-center justify-center rounded-md outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
                  view === key ? "bg-accent text-foreground" : "text-muted-foreground hover:text-foreground",
                )}
              >
                <Icon className="size-4" strokeWidth={1.75} />
              </button>
            ))}
          </div>
          <Button variant="outline" disabled={actions.syncing} aria-label="全部同步" title="全部同步" onClick={() => void actions.startBulkSync(channels)}>
            <RefreshCw className={cn("size-4", actions.bulkSync.running && "animate-spin")} strokeWidth={1.75} />
            {actions.bulkSync.running ? `同步中 ${actions.bulkSync.completed}/${actions.bulkSync.total}` : <span className="md:max-xl:hidden">全部同步</span>}
          </Button>
        </div>
      </div>

      {selectedChannels.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1 rounded-xl border border-brand/25 bg-brand/5 py-1.5 pr-2 pl-5" role="toolbar" aria-label="批量操作">
          <span className="mr-auto text-sm font-medium tabular-nums">已选 {selectedChannels.length} 个渠道</span>
          <Button variant="ghost" size="sm" disabled={actions.syncing} onClick={() => void actions.syncMany(selectedChannels)}><RefreshCw className="size-4" />同步</Button>
          <Button variant="ghost" size="sm" disabled={actions.busy} onClick={() => actions.setMonitor(selectedChannels, false)}><Pause className="size-4" />暂停监控</Button>
          <Button variant="ghost" size="sm" disabled={actions.busy} onClick={() => actions.setMonitor(selectedChannels, true)}><Play className="size-4" />恢复监控</Button>
          <Button variant="ghost" size="icon-sm" aria-label="清空选择" onClick={() => setSelected(new Set())}><X className="size-4" /></Button>
        </div>
      ) : null}

      <SplitDetail open={!!peeked} title={peeked?.name ?? ""} badge={peeked ? <ChannelStatusLabel channel={peeked} alert={alerts[`channel:${peeked.id}`]} /> : null} onClose={() => peek(null)} onMove={visible.length > 1 ? movePeek : undefined}
        detail={peeked ? <ChannelPeek key={peeked.id} channel={peeked} alert={alerts[`channel:${peeked.id}`]} refs={refs ? refs.get(peeked.id) ?? [] : null} requests={requests[peeked.id] ?? 0} actions={actions} /> : null}>
      {view === "table" ? (
        <Panel>{visible.length === 0 ? empty : <ChannelTable channels={visible} alerts={alerts} refs={refs} requests={requests} actions={actions} selected={selected} onSelectedChange={setSelected} peeking={peeked?.id ?? null} onPeek={peek} />}</Panel>
      ) : visible.length === 0 ? (
        <Panel>{empty}</Panel>
      ) : (
        <ChannelCards channels={visible} alerts={alerts} refs={refs} requests={requests} actions={actions} peeking={peeked?.id ?? null} onPeek={peek} />
      )}

      {pages > 1 ? (
        <nav className="flex items-center justify-end gap-2 text-sm text-muted-foreground" aria-label="分页">
          <span className="mr-auto tabular-nums">共 {filtered.length} 个渠道</span>
          <Button variant="outline" size="icon-sm" aria-label="上一页" disabled={current <= 1} onClick={() => setPage(current - 1)}><ChevronLeft className="size-4" /></Button>
          <span className="tabular-nums">{current} / {pages}</span>
          <Button variant="outline" size="icon-sm" aria-label="下一页" disabled={current >= pages} onClick={() => setPage(current + 1)}><ChevronRight className="size-4" /></Button>
        </nav>
      ) : null}
      </SplitDetail>
    </div>
  )
}
