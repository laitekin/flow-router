import { Fragment } from "react"
import { DETAIL_TRIGGER } from "@/components/split-detail"
import { ArrowUpRight, RefreshCw } from "lucide-react"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { Channel } from "@/lib/api-types"
import { channelTypeLabel, formatCompactNumber, money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { ChannelAvatar, ChannelMenu, ChannelStatusLabel, RateSummary, RouteRefsSummary, RunwayMeter } from "./channel-bits"
import { channelHost, type AlertIndex, type ChannelRouteRef } from "./channel-list-utils"
import { SyncProgressStrip, type ChannelActions } from "./use-channel-actions"

export interface ChannelListProps {
  channels: Channel[]
  alerts: AlertIndex
  refs: Map<number, ChannelRouteRef[]> | null
  /** 近 7 天请求数 */
  requests: Record<number, number>
  actions: ChannelActions
  /** 详情正开着的那个 */
  peeking: number | null
  onPeek: (id: number) => void
}

export function ChannelTable({
  channels, alerts, refs, requests, actions, selected, onSelectedChange, peeking, onPeek,
}: ChannelListProps & { selected: Set<number>; onSelectedChange: (next: Set<number>) => void }) {
  const checked = channels.filter((channel) => selected.has(channel.id)).length

  function toggle(ids: number[], on: boolean) {
    const next = new Set(selected)
    for (const id of ids) {
      if (on) next.add(id)
      else next.delete(id)
    }
    onSelectedChange(next)
  }

  return (
    <Table className="min-w-[58rem]">
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          <TableHead className="w-10 pl-5">
            <Checkbox
              aria-label="选择本页全部渠道"
              checked={checked === 0 ? false : checked === channels.length ? true : "indeterminate"}
              onCheckedChange={(value) => toggle(channels.map((c) => c.id), value === true)}
            />
          </TableHead>
          <TableHead>渠道</TableHead>
          <TableHead>状态</TableHead>
          <TableHead className="text-right">余额</TableHead>
          <TableHead className="pl-6">可用时长</TableHead>
          <TableHead className="text-right">今日消费</TableHead>
          <TableHead className="text-right">7 天请求</TableHead>
          <TableHead className="pl-6">最低倍率</TableHead>
          <TableHead>网关引用</TableHead>
          <TableHead className="hidden 2xl:table-cell">采集</TableHead>
          <TableHead className="w-20 pr-3 pl-0"><span className="sr-only">操作</span></TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {channels.map((channel) => {
          const alert = alerts[`channel:${channel.id}`]
          const sync = actions.syncState[channel.id]
          const showSync = !!sync && (sync.running || sync.latest != null)
          return (
            <Fragment key={channel.id}>
              <TableRow data-state={selected.has(channel.id) ? "selected" : undefined} className={cn("group h-16 cursor-pointer", showSync && "border-b-0", peeking === channel.id && "bg-muted hover:bg-muted")}
                onClick={(e) => { if (!(e.target as HTMLElement).closest("button, a, input, [role=checkbox], [role=menuitem], [role=dialog]") && !window.getSelection()?.toString()) onPeek(channel.id) }}>
                <TableCell className="pl-5">
                  <Checkbox
                    aria-label={`选择 ${channel.name}`}
                    checked={selected.has(channel.id)}
                    onCheckedChange={(value) => toggle([channel.id], value === true)}
                  />
                </TableCell>
                <TableCell className={cn("max-w-54", !channel.monitor_enabled && "opacity-60")}>
                  <div className="flex items-center gap-3">
                  <ChannelAvatar channel={channel} />
                  <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <button type="button" {...DETAIL_TRIGGER} aria-expanded={peeking === channel.id} onClick={() => onPeek(channel.id)} className="cursor-pointer truncate rounded font-semibold outline-none focus-visible:ring-2 focus-visible:ring-ring">
                      {channel.name}
                    </button>
                    <a
                      href={channel.site_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      aria-label={`新窗口打开 ${channel.name} 站点`}
                      className="self-center text-muted-foreground opacity-0 transition-opacity hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100"
                    >
                      <ArrowUpRight className="size-3.5" />
                    </a>
                  </div>
                  {channel.last_error ? (
                    <p className="mt-0.5 truncate text-xs text-danger" title={channel.last_error}>{channel.last_error}</p>
                  ) : (
                    <p className="mt-0.5 truncate text-xs text-muted-foreground">{channelTypeLabel(channel.type)} · {channelHost(channel.site_url)}</p>
                  )}
                  </div>
                  </div>
                </TableCell>
                <TableCell><ChannelStatusLabel channel={channel} alert={alert} /></TableCell>
                <TableCell className="text-right text-[15px] font-semibold" title={`${relativeTime(channel.last_balance_at)}采集`}><Amount value={channel.last_balance} /></TableCell>
                <TableCell className="pl-6"><RunwayMeter alert={alert} /></TableCell>
                <TableCell className="text-right" title={`累计 ${money(channel.total_cost)}`}><Amount value={channel.today_cost} /></TableCell>
                <TableCell className="text-right tabular-nums">{requests[channel.id] ? formatCompactNumber(requests[channel.id]) : <span className="text-muted-foreground">0</span>}</TableCell>
                <TableCell className="pl-6"><RateSummary channel={channel} /></TableCell>
                <TableCell><RouteRefsSummary channel={channel} refs={refs} /></TableCell>
                <TableCell className="hidden text-sm text-muted-foreground 2xl:table-cell">{relativeTime(channel.last_balance_at)}</TableCell>
                <TableCell className="pr-3 pl-0">
                  <div className="flex justify-end">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-muted-foreground"
                      aria-label={`同步 ${channel.name}`}
                      title="同步"
                      disabled={actions.syncing}
                      onClick={() => void actions.startStream(channel, "sync")}
                    >
                      <RefreshCw className={cn("size-4", sync?.running && "animate-spin")} strokeWidth={1.75} />
                    </Button>
                    <ChannelMenu channel={channel} actions={actions} />
                  </div>
                </TableCell>
              </TableRow>
              {showSync ? (
                <TableRow className="hover:bg-transparent">
                  <TableCell />
                  <TableCell colSpan={10} className="pt-0 pr-5 pb-3 whitespace-normal"><SyncProgressStrip state={sync} /></TableCell>
                </TableRow>
              ) : null}
            </Fragment>
          )
        })}
      </TableBody>
    </Table>
  )
}
