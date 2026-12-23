import { Link } from "react-router-dom"
import { CircleCheck } from "lucide-react"
import { Amount } from "@/components/ui/amount"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { useBalanceAlerts, useChannels } from "@/lib/queries"
import { BalanceAlertActions, indexBalanceAlerts } from "./balance-runway"
import { ChannelStatusLabel, RunwayMeter } from "./channel-bits"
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
      hint={list.length > 0 ? `${list.length} 个渠道` : undefined}
      action={list.length > LIMIT ? (
        <Button asChild size="sm" variant="ghost" className="-mr-2 h-7 px-2 text-xs text-muted-foreground"><Link to="/channels?status=attention">查看全部</Link></Button>
      ) : undefined}
    >
      {list.length === 0 ? (
        <div className="flex flex-col items-center gap-2 px-5 py-14 text-center text-sm text-muted-foreground">
          {channels.data ? <><CircleCheck className="size-5 text-success" strokeWidth={1.75} />所有渠道余额充足、登录正常</> : "加载中…"}
        </div>
      ) : (
        <ul className="divide-y divide-border">
          {list.slice(0, LIMIT).map((channel) => {
            const alert = alerts[`channel:${channel.id}`]
            const failed = !!channel.last_error
            return (
              <li key={channel.id} className="grid min-h-16 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 px-5 py-2.5 sm:grid-cols-[minmax(0,1fr)_8rem_5rem_7rem]">
                <div className="min-w-0">
                  <Link to={`/channels/${channel.id}${failed ? "?tab=config" : ""}`} className="block truncate text-sm font-semibold hover:text-brand">{channel.name}</Link>
                  {failed ? <p className="truncate text-xs text-muted-foreground" title={channel.last_error}>{channel.last_error}</p> : null}
                </div>
                {failed ? <ChannelStatusLabel channel={channel} alert={alert} /> : <RunwayMeter alert={alert} />}
                <span className="text-right max-sm:row-start-1 max-sm:col-start-2 text-sm font-semibold"><Amount value={channel.last_balance} /></span>
                <div className="flex justify-end">
                  {failed ? (
                    <Button asChild size="sm" variant="outline" className="h-7 text-xs"><Link to={`/channels/${channel.id}?tab=config`}>检查凭据</Link></Button>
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
