import { Fragment } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight, RefreshCw } from "lucide-react"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { Channel } from "@/lib/api-types"
import { channelHostLabel } from "@/lib/channel-avatar"
import { money, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { ChannelAvatar, ChannelMenu, ChannelStatusLabel, RateSummary, RouteRefsSummary, RunwayMeter, TypeLabel } from "./channel-bits"
import { channelStatusOf, type AlertIndex, type ChannelRouteRef } from "./channel-list-utils"
import { SyncProgressStrip, type ChannelActions } from "./use-channel-actions"

export interface ChannelListProps {
  channels: Channel[]
  alerts: AlertIndex
  refs: Map<number, ChannelRouteRef[]> | null
  actions: ChannelActions
}

export function ChannelTable({
  channels, alerts, refs, actions, selected, onSelectedChange,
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
    <Table className="min-w-[72rem]">
      <TableHeader>
        <TableRow className="bg-muted/45 hover:bg-muted/45">
          <TableHead className="w-10 pl-5">
            <Checkbox
              aria-label="选择本页全部渠道"
              checked={checked === 0 ? false : checked === channels.length ? true : "indeterminate"}
              onCheckedChange={(value) => toggle(channels.map((c) => c.id), value === true)}
            />
          </TableHead>
          <TableHead>上游渠道</TableHead>
          <TableHead>状态</TableHead>
          <TableHead className="text-right">当前余额</TableHead>
          <TableHead className="pl-6">预计可用</TableHead>
          <TableHead className="text-right">今日消费</TableHead>
          <TableHead className="pl-6">最低倍率</TableHead>
          <TableHead>关联网关</TableHead>
          <TableHead>采集</TableHead>
          <TableHead className="w-28 pr-4"><span className="sr-only">操作</span></TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {channels.map((channel) => {
          const alert = alerts[`channel:${channel.id}`]
          const status = channelStatusOf(channel, alert?.level)
          const sync = actions.syncState[channel.id]
          const showSync = !!sync && (sync.running || sync.latest != null)
          const host = channelHostLabel(channel.site_url)
          const balanceTone =
            status === "failed" || alert?.level === "exhausted" || alert?.level === "critical"
              ? "text-danger"
              : status === "low"
                ? "text-warning"
                : "text-foreground"
          return (
            <Fragment key={channel.id}>
              <TableRow
                data-state={selected.has(channel.id) ? "selected" : undefined}
                className={cn("group h-16 transition-colors hover:bg-muted/40", showSync && "border-b-0")}
              >
                <TableCell className="pl-5">
                  <Checkbox
                    aria-label={`选择 ${channel.name}`}
                    checked={selected.has(channel.id)}
                    onCheckedChange={(value) => toggle([channel.id], value === true)}
                  />
                </TableCell>
                <TableCell className={cn("max-w-76", !channel.monitor_enabled && "opacity-65")}>
                  <div className="flex items-center gap-3">
                    <ChannelAvatar name={channel.name} size="md" dimmed={!channel.monitor_enabled} />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <Link to={`/channels/${channel.id}`} className="truncate font-semibold outline-none transition-colors hover:text-brand focus-visible:underline">
                          {channel.name}
                        </Link>
                        <TypeLabel type={channel.type} />
                        <a
                          href={channel.site_url}
                          target="_blank"
                          rel="noopener noreferrer"
                          aria-label={`新窗口打开 ${channel.name} 站点`}
                          className="text-muted-foreground opacity-0 transition-opacity hover:text-brand focus-visible:opacity-100 group-hover:opacity-100"
                        >
                          <ArrowUpRight className="size-3.5" />
                        </a>
                      </div>
                      {channel.last_error ? (
                        <p className="mt-0.5 truncate text-xs text-danger" title={channel.last_error}>{channel.last_error}</p>
                      ) : host ? (
                        <p className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{host}</p>
                      ) : null}
                    </div>
                  </div>
                </TableCell>
                <TableCell><ChannelStatusLabel channel={channel} alert={alert} /></TableCell>
                <TableCell className={cn("text-right font-mono text-[15px] font-semibold", balanceTone)}>
                  <Amount value={channel.last_balance} />
                </TableCell>
                <TableCell className="pl-6"><RunwayMeter alert={alert} /></TableCell>
                <TableCell className="text-right font-mono text-sm font-medium text-money" title={`累计 ${money(channel.total_cost)}`}>
                  <Amount value={channel.today_cost} />
                </TableCell>
                <TableCell className="pl-6"><RateSummary channel={channel} /></TableCell>
                <TableCell><RouteRefsSummary channel={channel} refs={refs} /></TableCell>
                <TableCell className="font-mono text-xs text-muted-foreground">{relativeTime(channel.last_balance_at)}</TableCell>
                <TableCell className="pr-4">
                  <div className="flex items-center justify-end gap-0.5">
                    <Link
                      to={`/channels/${channel.id}`}
                      className="rounded-lg px-2 py-1 text-xs font-medium text-muted-foreground transition-colors hover:bg-brand/10 hover:text-brand"
                    >
                      详情
                    </Link>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-muted-foreground hover:text-foreground"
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
                  <TableCell colSpan={9} className="pt-0 pr-5 pb-3 whitespace-normal"><SyncProgressStrip state={sync} /></TableCell>
                </TableRow>
              ) : null}
            </Fragment>
          )
        })}
      </TableBody>
    </Table>
  )
}
