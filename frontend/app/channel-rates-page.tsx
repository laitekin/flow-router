import { LoadingPanel } from "@/components/load-boundary"
import { ErrorState } from "@/components/empty-state"
import { useNavigate } from "react-router-dom"
import { ChannelGroupsDialog } from "@/components/monitor/channel-groups-dialog"
import { useChannels } from "@/lib/queries"

const noop = () => {}

export default function ChannelRatesPage() {
  const navigate = useNavigate()
  const channels = useChannels()
  if (!channels.data) {
    return channels.error ? <ErrorState title="渠道没有读到" error={channels.error} onRetry={channels.refetch} /> : <LoadingPanel shape="table" label="渠道加载中…" />
  }
  return (
    <ChannelGroupsDialog
      embedded
      open
      onOpenChange={noop}
      channels={channels.data}
      onOpenCatalog={(channel) => navigate(`/channels/${channel.id}?tab=catalog`)}
      onAPIKeyAction={(channel, rate, type) => {
        const params = new URLSearchParams({ tab: "keys", action: type, group: rate.model_name })
        if (rate.remote_group_id != null) params.set("group_id", String(rate.remote_group_id))
        navigate(`/channels/${channel.id}?${params}`)
      }}
    />
  )
}
