import { AttentionPanel } from "@/components/monitor/attention-panel"
import { BottomPanels } from "@/components/monitor/bottom-panels"
import { MultiplierChanges } from "@/components/monitor/multiplier-changes"
import { OverviewPanel } from "@/components/monitor/overview-panel"

export default function DashboardPage() {
  return (
    <>
      <OverviewPanel />
      <div className="grid items-start gap-6 xl:grid-cols-2">
        <AttentionPanel />
        <MultiplierChanges />
      </div>
      <BottomPanels />
    </>
  )
}
