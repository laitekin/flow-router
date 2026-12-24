import { Link } from "react-router-dom"
import { RefreshCw } from "lucide-react"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { formatCompactNumber, relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { ChannelAvatar, ChannelMenu, ChannelStatusLabel, RateSummary, RouteRefsSummary, RunwayMeter, TypeLabel } from "./channel-bits"
import type { ChannelListProps } from "./channel-table"
import { ChannelSubscriptionUsageSummary } from "./channel-subscription-usage-dialog"
import { SyncProgressStrip } from "./use-channel-actions"

export function ChannelCards({ channels, alerts, refs, requests, actions }: ChannelListProps) {
  return (
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
      {channels.map((channel) => {
        const alert = alerts[`channel:${channel.id}`]
        const sync = actions.syncState[channel.id]
        return (
          <article key={channel.id} className="flex min-w-0 flex-col rounded-2xl border border-border bg-card p-5 shadow-card transition-[border-color] hover:border-input">
            <div className="flex items-start gap-3">
              <ChannelAvatar name={channel.name} className="size-10" />
              <div className={cn("min-w-0 flex-1", !channel.monitor_enabled && "opacity-60")}>
                <div className="flex items-center gap-2">
                  <Link to={`/channels/${channel.id}`} className="truncate font-semibold hover:text-brand">{channel.name}</Link>
                  <TypeLabel type={channel.type} />
                </div>
                <ChannelStatusLabel channel={channel} alert={alert} className="mt-1" />
              </div>
              <div className="-mt-1 -mr-2 flex">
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
            </div>

            <p className="mt-5 text-3xl font-semibold tracking-tight"><Amount value={channel.last_balance} /></p>
            <RunwayMeter alert={alert} className="mt-2" />

            {channel.last_error ? (
              <p className="mt-3 line-clamp-2 text-xs text-danger" title={channel.last_error}>{channel.last_error}</p>
            ) : null}
            <ChannelSubscriptionUsageSummary channel={channel} />
            {sync ? <div className="mt-4"><SyncProgressStrip state={sync} /></div> : null}

            <dl className="mt-auto grid grid-cols-2 gap-x-4 gap-y-3 pt-5 text-sm [&_dt]:text-xs [&_dt]:text-muted-foreground">
              <div><dt>今日消费</dt><dd><Amount value={channel.today_cost} /></dd></div>
              <div><dt>7 天请求</dt><dd className="tabular-nums">{formatCompactNumber(requests[channel.id] ?? 0)}</dd></div>
              <div><dt>最低倍率</dt><dd><RateSummary channel={channel} /></dd></div>
              <div><dt>网关引用</dt><dd><RouteRefsSummary channel={channel} refs={refs} /></dd></div>
              <div><dt>采集</dt><dd>{relativeTime(channel.last_balance_at)}</dd></div>
            </dl>
          </article>
        )
      })}
    </div>
  )
}
