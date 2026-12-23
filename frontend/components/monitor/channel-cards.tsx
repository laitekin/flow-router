import { Link } from "react-router-dom"
import { RefreshCw } from "lucide-react"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { channelHostLabel } from "@/lib/channel-avatar"
import { relativeTime } from "@/lib/format"
import { cn } from "@/lib/utils"
import { ChannelAvatar, ChannelMenu, ChannelStatusLabel, RateSummary, RouteRefsSummary, RunwayMeter, TypeLabel } from "./channel-bits"
import { channelStatusOf } from "./channel-list-utils"
import type { ChannelListProps } from "./channel-table"
import { ChannelSubscriptionUsageSummary } from "./channel-subscription-usage-dialog"
import { SyncProgressStrip } from "./use-channel-actions"

export function ChannelCards({ channels, alerts, refs, actions }: ChannelListProps) {
  return (
    <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
      {channels.map((channel) => {
        const alert = alerts[`channel:${channel.id}`]
        const status = channelStatusOf(channel, alert?.level)
        const sync = actions.syncState[channel.id]
        const host = channelHostLabel(channel.site_url)
        const balanceTone =
          status === "failed" || alert?.level === "exhausted" || alert?.level === "critical"
            ? "text-danger"
            : status === "low"
              ? "text-warning"
              : "text-foreground"
        return (
          <article
            key={channel.id}
            className="flex min-w-0 flex-col rounded-2xl border border-border bg-card p-5 shadow-card transition-[border-color,box-shadow,transform] duration-200 hover:-translate-y-0.5 hover:border-brand/35 hover:shadow-card-hover"
          >
            <div className="flex items-start gap-3">
              <ChannelAvatar name={channel.name} size="md" dimmed={!channel.monitor_enabled} className="mt-0.5" />
              <div className={cn("min-w-0 flex-1", !channel.monitor_enabled && "opacity-65")}>
                <div className="flex items-center gap-2">
                  <Link to={`/channels/${channel.id}`} className="truncate font-semibold transition-colors hover:text-brand">
                    {channel.name}
                  </Link>
                  <TypeLabel type={channel.type} />
                </div>
                {host ? <p className="mt-0.5 truncate font-mono text-[11px] text-muted-foreground">{host}</p> : null}
              </div>
              <div className="-mt-1 -mr-2 flex shrink-0">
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
            </div>

            <div className="mt-4 flex items-baseline justify-between gap-2">
              <p className={cn("font-mono text-[28px] leading-none font-semibold tracking-tight", balanceTone)}>
                <Amount value={channel.last_balance} />
              </p>
              <ChannelStatusLabel channel={channel} alert={alert} />
            </div>
            <RunwayMeter alert={alert} className="mt-2.5" />

            {channel.last_error ? (
              <p className="mt-3 line-clamp-2 rounded-lg border border-danger/20 bg-danger/5 px-2.5 py-1.5 text-xs text-danger" title={channel.last_error}>
                {channel.last_error}
              </p>
            ) : null}
            <ChannelSubscriptionUsageSummary channel={channel} />
            {sync ? <div className="mt-4"><SyncProgressStrip state={sync} /></div> : null}

            <dl className="mt-auto grid grid-cols-2 gap-x-4 gap-y-2.5 rounded-xl border border-border/60 bg-muted/35 p-3 text-sm [&_dt]:text-[11px] [&_dt]:text-muted-foreground" style={{ marginTop: "1rem" }}>
              <div><dt>今日消费</dt><dd className="mt-0.5 font-mono font-medium text-money"><Amount value={channel.today_cost} /></dd></div>
              <div><dt>最低倍率</dt><dd className="mt-0.5"><RateSummary channel={channel} /></dd></div>
              <div><dt>关联网关</dt><dd className="mt-0.5"><RouteRefsSummary channel={channel} refs={refs} /></dd></div>
              <div><dt>采集</dt><dd className="mt-0.5 font-mono text-xs text-muted-foreground">{relativeTime(channel.last_balance_at)}</dd></div>
            </dl>
          </article>
        )
      })}
    </div>
  )
}
