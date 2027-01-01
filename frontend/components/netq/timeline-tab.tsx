import { useState } from "react"
import { Fresh, LoadingPanel } from "@/components/load-boundary"
import { Pick } from "@/components/site-users/parts"
import { SplitDetail } from "@/components/split-detail"
import { Panel } from "@/components/ui/panel"
import { useNetq } from "@/lib/queries"
import { DetailPanel } from "./detail-panel"
import { Heat } from "./heat"
import type { DetailState } from "./overview-tab"
import { Problem } from "./parts"
import { beijingTime, byDay, ms, neighbour, parsePick, pickKey, type Timeline } from "./utils"

interface Filter { isp: string; province: string; route: string; days: string }

export function TimelineTab({ filter, onFilter, detail, onDetail }: { filter: Filter; onFilter: (f: Filter) => void } & DetailState) {
  const { data, error, stale } = useNetq<Timeline>(`timeline?${new URLSearchParams({ ...filter })}`)
  const set = (key: keyof Filter) => (value: string) => onFilter({ ...filter, [key]: value })
  // 服务器时间和浏览器差几秒不影响按天分行
  const [now] = useState(() => Date.now())
  const [from, setFrom] = useState<string | null>(null)
  if (!data) return error ? <Problem error={error} /> : <LoadingPanel />
  const plain = (list: string[]) => list.map((x) => [x, x] as const)
  const pick = parsePick(detail)
  const hour = (at: number) => pickKey({ kind: "hour", isp: filter.isp, at, route: filter.route })
  const siblings = pick?.kind === "hour" ? data.hours.map((h) => hour(h.at)) : []
  const move = (step: 1 | -1) => { const next = neighbour(siblings, detail ?? "", step); if (next) onDetail(next) }
  const title = pick?.kind === "hour" ? [filter.isp || "全部运营商", filter.route ? `走${data.route_names[filter.route] ?? filter.route}` : "", `${beijingTime(pick.at).split(":")[0]} 点`].filter(Boolean).join("，") : "这个用户"
  return (
    <>
      {error ? <Problem error={error} /> : null}
      <div className="grid grid-cols-2 gap-2 sm:flex">
        <Pick label="运营商" className="sm:w-36" value={filter.isp} onChange={set("isp")} empty="全部运营商" options={plain(data.options.isp)} />
        <Pick label="省份" className="sm:w-36" value={filter.province} onChange={set("province")} empty="全部省份" options={plain(data.options.province)} />
        <Pick label="入口" className="sm:w-36" value={filter.route} onChange={set("route")} empty="全部入口" options={data.options.route.map((r) => [r, data.route_names[r] ?? r] as const)} />
        <Pick label="天数" className="sm:w-36" value={filter.days} onChange={set("days")} options={[["7", "近 7 天"], ["30", "近 30 天"]]} />
      </div>
      <SplitDetail open={pick !== null} title={title} onClose={() => onDetail(null)} onMove={siblings.length > 1 ? move : undefined} onBack={pick?.kind === "user" && from ? () => onDetail(from) : undefined}
        detail={pick ? <DetailPanel pick={pick} hours={String(Number(filter.days) * 24)} now={now} named={false} onPick={(p) => { setFrom(detail); onDetail(pickKey(p)) }} /> : null}>
        <Fresh stale={stale} className="space-y-4">
          <Panel className="p-6 shadow-md">
            <p className="text-[17px] leading-snug font-semibold text-pretty">
              {data.peak === 0 ? "样本还不够，看不出晚高峰有没有变慢。"
                : data.peak >= 1.2 ? `晚高峰明显变慢：20 到 24 点往返 ${ms(data.evening.p50)}，是清晨的 ${data.peak} 倍。`
                  : `晚高峰没有明显变慢：20 到 24 点往返 ${ms(data.evening.p50)}，清晨 ${ms(data.dawn.p50)}。`}
            </p>
            <p className="mt-2 text-xs text-muted-foreground">清晨指 4 到 9 点。两个时段各要 20 次以上有延迟数据的请求才下结论，现在是 {data.evening.samples} 和 {data.dawn.samples} 次。</p>
          </Panel>
          <Panel title="每天每小时" hint={filter.province ? "往返，北京时间" : "往返，北京时间。点一格看那个小时的请求"}>
            <div className="overflow-x-auto px-5 pt-1 pb-5">
              <Heat rows={byDay(data.hours, Number(filter.days), now).map((d) => ({ name: d.day, cells: d.cells }))} onOpen={filter.province ? undefined : (_, at) => onDetail(hour(at))} />
            </div>
          </Panel>
        </Fresh>
      </SplitDetail>
    </>
  )
}
