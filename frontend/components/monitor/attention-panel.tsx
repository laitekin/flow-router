import { Link } from "react-router-dom"
import { CircleCheck } from "lucide-react"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { useBalanceAlerts, useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"
import { BalanceAlertActions, indexBalanceAlerts } from "./balance-runway"
import { ChannelAvatar, ChannelStatusLabel, RunwayMeter } from "./channel-bits"
import { channelStatusOf, filterAndSortChannels } from "./channel-list-utils"
import { rechargeURLOf } from "./recharge-url"

const LIMIT = 6

/** 需要处理的渠道，最急的排最前：登录失败 → 可用时长从短到长。 */
export function AttentionPanel() {
  const channels = useChannels()
  const alertsQuery = useBalanceAlerts()
  const alerts = indexBalanceAlerts(alertsQuery.data?.items)
  const list = filterAndSortChannels(channels.data ?? [], alerts, { query: "", status: "attention", type: "all", sort: "runway_asc" }).sort(
    (a, b) => Number(channelStatusOf(b) === "failed") - Number(channelStatusOf(a) === "failed"),
  )

  return (
    <Panel
      title="需要处理"
      icon={
        <span className={cn("inline-block size-2 rounded-full", list.length > 0 ? "bg-danger" : "bg-success")} />
      }
      hint={list.length > 0 ? `${list.length} 个渠道` : undefined}
      action={list.length > 0 ? (
        <Button asChild size="sm" variant="ghost" className="-mr-2 h-7 px-2 text-xs text-brand hover:text-brand">
          <Link to="/channels?status=attention">{list.length > LIMIT ? "查看全部 →" : "去渠道列表 →"}</Link>
        </Button>
      ) : undefined}
    >
      {list.length === 0 ? (
        <div className="flex flex-col items-center gap-2 px-5 py-14 text-center text-sm text-muted-foreground">
          {channels.data ? (
            <>
              <span className="flex size-9 items-center justify-center rounded-full bg-success/10 text-success">
                <CircleCheck className="size-5" strokeWidth={1.8} />
              </span>
              <span>所有渠道余额充足、登录正常</span>
            </>
          ) : (
            "加载中…"
          )}
        </div>
      ) : (
        <ul className="divide-y divide-border/70">
          {list.slice(0, LIMIT).map((channel) => {
            const alert = alerts[`channel:${channel.id}`]
            const failed = !!channel.last_error
            const urgent = failed || alert?.level === "exhausted" || alert?.level === "critical"
            return (
              <li
                key={channel.id}
                className="grid min-h-15 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1.5 px-5 py-3 transition-colors hover:bg-muted/45 sm:grid-cols-[minmax(0,1fr)_8.5rem_5.5rem_7rem]"
              >
                <div className="flex min-w-0 items-center gap-3">
                  <ChannelAvatar name={channel.name} size="md" />
                  <div className="min-w-0 flex-1">
                    <Link to={`/channels/${channel.id}${failed ? "?tab=config" : ""}`} className="block truncate text-sm font-semibold hover:text-brand">
                      {channel.name}
                    </Link>
                    {failed ? (
                      <p className="truncate text-xs text-danger/90" title={channel.last_error}>{channel.last_error}</p>
                    ) : (
                      <p className="truncate font-mono text-[11px] text-muted-foreground">
                        {channel.balance_threshold > 0 ? `预警阈值 $${channel.balance_threshold}` : "余额偏低"}
                      </p>
                    )}
                  </div>
                </div>
                {failed ? <ChannelStatusLabel channel={channel} alert={alert} /> : <RunwayMeter alert={alert} />}
                <span className={cn("text-right font-mono text-sm font-semibold max-sm:col-start-2 max-sm:row-start-1", urgent ? "text-danger" : "text-warning")}>
                  <Amount value={channel.last_balance} />
                </span>
                <div className="flex justify-end">
                  {failed ? (
                    <Button asChild size="sm" variant="outline" className="h-7 text-xs">
                      <Link to={`/channels/${channel.id}?tab=config`}>检查凭据</Link>
                    </Button>
                  ) : (
                    <BalanceAlertActions kind="channel" id={channel.id} status={alert} rechargeURL={rechargeURLOf(channel)} onChanged={alertsQuery.refetch} />
                  )}
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </Panel>
  )
}
