import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"
import { useCalm } from "@/lib/use-media"
import { beijingTime, hourOf, ms, type HourRow } from "./utils"

/** 黑白灰里分清几家：深浅加虚实。顺序固定，筛选时不换。 */
export const STROKES: Record<string, { stroke: string; dash?: string }> = {
  电信: { stroke: "var(--foreground)" },
  移动: { stroke: "var(--muted-foreground)", dash: "5 3" },
  联通: { stroke: "color-mix(in srgb, var(--muted-foreground) 65%, transparent)" },
}
const OTHER = { stroke: "var(--muted-foreground)", dash: "1.5 3" }
export const strokeOf = (isp: string) => STROKES[isp] ?? OTHER

export function LineKey({ isp }: { isp: string }) {
  const s = strokeOf(isp)
  return <svg aria-hidden viewBox="0 0 16 4" className="h-1 w-4 shrink-0"><path d="M0 2h16" stroke={s.stroke} strokeWidth="2.5" strokeDasharray={s.dash} /></svg>
}

function Tip({ active, payload, isps }: { active?: boolean; payload?: { payload: HourRow }[]; isps: string[] }) {
  const row = payload?.[0]?.payload
  if (!active || !row) return null
  return (
    <div className="min-w-40 rounded-lg border border-border bg-popover px-3 py-2 text-sm shadow-lg">
      <p className="text-xs text-muted-foreground tabular-nums">{beijingTime(row.at)}</p>
      {isps.map((isp) => (
        <p key={isp} className="mt-1 flex items-center gap-2"><LineKey isp={isp} />{isp}<span className="ml-auto pl-4 font-medium tabular-nums">{row[isp] == null ? "—" : ms(row[isp])}</span></p>
      ))}
    </div>
  )
}

/** 每小时往返延迟的中位数。请求太少的小时用线连过去。 */
export function LatencyChart({ rows, isps, selected }: { rows: HourRow[]; isps: string[]; selected?: string }) {
  const calm = useCalm()
  const axis = { fill: "var(--muted-foreground)", fontSize: 13 }
  const day = rows.length <= 26
  return (
    <ResponsiveContainer width="100%" height="100%">
      <LineChart data={rows} margin={{ top: 8, right: 0, left: 8, bottom: 0 }}>
        <CartesianGrid stroke="var(--border)" vertical={false} />
        <XAxis dataKey="at" tickLine={false} axisLine={false} tick={axis} dy={6} minTickGap={48} tickFormatter={(at: number) => (day ? `${hourOf(at)} 点` : beijingTime(at).split(" ")[0])} />
        <YAxis orientation="right" width={44} tickLine={false} axisLine={false} tick={axis} tickCount={4} domain={[0, "auto"]} />
        <Tooltip content={<Tip isps={isps} />} cursor={{ stroke: "var(--ring)" }} />
        {isps.map((isp) => {
          const s = strokeOf(isp), faded = selected !== undefined && selected !== isp
          return (
            <Line key={isp} dataKey={isp} connectNulls stroke={s.stroke} strokeDasharray={s.dash} strokeWidth={selected === isp ? 2.5 : 1.75} strokeOpacity={faded ? 0.2 : 1}
              dot={false} activeDot={{ r: 4, fill: "var(--foreground)", stroke: "var(--card)", strokeWidth: 2 }}
              isAnimationActive={!calm} animationDuration={400} animationEasing="ease-out" />
          )
        })}
      </LineChart>
    </ResponsiveContainer>
  )
}
