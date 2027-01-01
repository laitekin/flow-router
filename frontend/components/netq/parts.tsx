import { EmptyState } from "@/components/empty-state"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import { beijingTime, hopRows, LEVEL_LABEL, ms, type Level, type RouteCompare, type RouteHop, type Segments } from "./utils"

const BADGE: Record<Level, string> = { good: SOFT.emerald.badge, fair: SOFT.amber.badge, poor: SOFT.rose.badge, unknown: SOFT.slate.badge }

export function LevelBadge({ level, children }: { level: Level; children?: string }) {
  return <span className={cn("inline-block rounded-md border px-1.5 text-xs leading-5 font-medium whitespace-nowrap", BADGE[level])}>{children ?? LEVEL_LABEL[level]}</span>
}

export function Problem({ error }: { error: string }) {
  return <p role="alert" className="rounded-lg border border-amber-300 px-3 py-2 text-sm dark:border-amber-800">读取失败：{error}</p>
}

function HopCells({ hop, bad }: { hop?: RouteHop; bad?: boolean }) {
  if (!hop) return <><td className="py-1.5 pr-3" /><td className="py-1.5 pr-3" /></>
  if (!hop.ip) return <><td className="py-1.5 pr-3 text-muted-foreground">不回应</td><td className="py-1.5 pr-3" /></>
  const lost = hop.sent - hop.recv
  return (
    <>
      <td className="py-1.5 pr-3"><span className="block font-medium">{hop.net || "其他网络"}</span><span className="block text-xs text-muted-foreground tabular-nums">{hop.ip}</span></td>
      <td className={cn("py-1.5 pr-3 text-right align-top tabular-nums", bad && cn("font-medium", SOFT.rose.text))}>
        {ms(hop.rtt ?? 0)}{lost > 0 ? <span className="block text-xs">丢 {lost}/{hop.sent}</span> : null}
      </td>
    </>
  )
}

/** 平时和变差时的路由，一跳一跳并排。 */
export function RouteTable({ route }: { route: RouteCompare | null }) {
  if (!route || (!route.normal && !route.degraded)) return <EmptyState compact title="还没有路由记录">每个目标每两小时记一次。</EmptyState>
  return (
    <div>
      <p className="text-sm text-muted-foreground">
        从服务器到{route.target.name}（{route.target.addr}）。
        {route.bad_from > 0 ? <span className={cn("font-medium", SOFT.rose.text)}>从第 {route.bad_from} 跳开始变差。</span> : route.degraded ? "看不出是从哪一跳开始变差的。" : "最近没有变差过。"}
        中间的路由器不回应或丢包很常见，只要后面正常就不要紧。
      </p>
      <div className="mt-3 overflow-x-auto">
        <table className={cn("w-full text-sm", route.degraded && "min-w-[30rem]")}>
          <thead>
            <tr className="border-b text-left text-xs text-muted-foreground">
              <th className="w-10 py-2 font-normal">跳</th>
              <th className="py-2 font-normal" colSpan={2}>平时{route.normal ? `（${beijingTime(route.normal.at)}）` : ""}</th>
              {route.degraded ? <th className="py-2 font-normal" colSpan={2}>变差时（{beijingTime(route.degraded.at)}）</th> : null}
            </tr>
          </thead>
          <tbody>
            {hopRows(route).map((r) => (
              <tr key={r.ttl} data-hop={r.ttl} className="border-b last:border-0">
                <td className="py-1.5 align-top text-muted-foreground tabular-nums">{r.ttl}</td>
                <HopCells hop={r.normal} />
                {route.degraded ? <HopCells hop={r.degraded} bad={r.bad} /> : null}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

/** 各段的中位数。compact 放在详情里，窄一些。 */
export function SegmentBar({ segments: s, compact }: { segments: Segments; compact?: boolean }) {
  const parts = [
    { name: "用户到入口", note: "Cloudflare 提供", value: s.edge, net: true },
    { name: "入口到服务器", note: "直连时是用户到服务器", value: s.origin, net: true },
    { name: "站内处理", note: "sub2api 和网关", value: s.site, net: false },
    { name: "等上游第一个字", note: "和网络无关", value: s.upstream, net: false },
  ]
  const most = Math.max(...parts.map((p) => p.value), 1)
  return (
    <ul className={compact ? "space-y-2.5 px-5 pt-3 pb-4" : "space-y-3.5 px-5 pt-1 pb-5"}>
      {parts.map((p) => (
        <li key={p.name} className={cn("grid items-center gap-3 text-sm", compact ? "grid-cols-[7rem_minmax(0,1fr)_5rem]" : "grid-cols-[8.5rem_minmax(0,1fr)_5rem]")}>
          <span><span className="block font-medium">{p.name}</span>{compact ? null : <span className="block text-xs text-muted-foreground">{p.note}</span>}</span>
          <span className={cn("overflow-hidden rounded bg-muted", compact ? "h-2.5" : "h-4")}><span className={cn("block h-full rounded transition-[width] duration-400", p.net ? "bg-foreground" : "bg-foreground/35")} style={{ width: p.value > 0 ? `${Math.max(1, (p.value / most) * 100)}%` : 0 }} /></span>
          <span className="text-right tabular-nums">{p.value > 0 ? ms(p.value) : "没有数据"}</span>
        </li>
      ))}
    </ul>
  )
}
