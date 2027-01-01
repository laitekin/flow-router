import { useSearchParams } from "react-router-dom"
import { ChecksTab } from "@/components/netq/checks-tab"
import { EventsTab } from "@/components/netq/events-tab"
import { OverviewTab } from "@/components/netq/overview-tab"
import { ProbesTab } from "@/components/netq/probes-tab"
import { TimelineTab } from "@/components/netq/timeline-tab"
import { UsersTab } from "@/components/netq/users-tab"
import { Pick } from "@/components/site-users/parts"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"

const VIEWS = [["overview", "总览"], ["timeline", "分时"], ["users", "用户"], ["probes", "拨测"], ["checks", "测速"], ["events", "事件"]] as const
type View = (typeof VIEWS)[number][0]
const RANGES = [["24", "近 24 小时"], ["168", "近 7 天"], ["720", "近 30 天"]] as const

/** 标签、筛选和打开的详情都在网址里，刷新、后退和分享都还在。 */
export default function LineQualityPage() {
  const [params, setParams] = useSearchParams()
  const view: View = VIEWS.find(([id]) => id === params.get("view"))?.[0] ?? "overview"
  const range = RANGES.find(([id]) => id === params.get("range"))?.[0] ?? "24"
  const get = (key: string) => params.get(key) ?? ""
  /** 空字符串就从网址里去掉 */
  const set = (changes: Record<string, string>, replace = true) => {
    setParams((old) => {
      const next = new URLSearchParams(old)
      for (const [key, value] of Object.entries(changes)) {
        if (value) next.set(key, value)
        else next.delete(key)
      }
      return next
    }, { replace })
  }
  const detail = params.get("detail")
  const onDetail = (key: string | null) => set({ detail: key ?? "" }, detail !== null || key === null)
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <Tabs value={view} onValueChange={(v) => set({ view: v === "overview" ? "" : v, detail: "", check: "" })}>
          <TabsList>{VIEWS.map(([id, label]) => <TabsTrigger key={id} value={id}>{label}</TabsTrigger>)}</TabsList>
        </Tabs>
        {view === "overview" || view === "users" ? <Pick label="时间范围" className="ml-auto w-36" value={range} onChange={(v) => set({ range: v === "24" ? "" : v })} options={RANGES} /> : null}
      </div>
      {view === "overview" ? <OverviewTab hours={range} isp={get("isp")} onIsp={(isp) => set({ isp, detail: "" })} detail={detail} onDetail={onDetail} />
        : view === "timeline" ? <TimelineTab filter={{ isp: get("isp"), province: get("province"), route: get("route"), days: get("days") || "7" }} onFilter={(f) => set({ ...f, days: f.days === "7" ? "" : f.days, detail: "" })} detail={detail} onDetail={onDetail} />
          : view === "users" ? <UsersTab hours={range} search={get("q")} onSearch={(q) => set({ q })} detail={detail} onDetail={onDetail} />
            : view === "probes" ? <ProbesTab target={get("target")} onTarget={(target) => set({ target }, get("target") !== "" || target === "")} />
              : view === "checks" ? <ChecksTab open={get("check")} onOpen={(check) => set({ check }, get("check") !== "" || check === "")} /> : <EventsTab />}
    </div>
  )
}
