"use client"

import { Area, AreaChart, Bar, BarChart, CartesianGrid, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"
import { money } from "@/lib/format"

export interface TrendPoint {
  /** 横轴标签 */
  label: string
  value: number | null
}

const AXIS = { fill: "var(--muted-foreground)", fontSize: 11 }

function compactUSD(value: number) {
  if (Math.abs(value) >= 1000) return `$${(value / 1000).toFixed(Math.abs(value) >= 10000 ? 0 : 1)}k`
  return `$${value.toFixed(Math.abs(value) >= 10 || value === 0 ? 0 : 2)}`
}

function ChartTooltip({ active, payload, label, name }: { active?: boolean; payload?: { value?: number }[]; label?: string; name: string }) {
  const value = payload?.[0]?.value
  if (!active || value == null) return null
  return (
    <div className="rounded-xl border border-border bg-popover/95 px-3 py-2 text-sm shadow-lg backdrop-blur-sm">
      <p className="font-mono text-[11px] text-muted-foreground">{label}</p>
      <p className="mt-0.5 flex items-center gap-2 font-mono tabular-nums">
        <span className="size-2 rounded-full bg-brand" />
        <span className="text-xs text-muted-foreground">{name}</span>
        <span className="font-semibold text-foreground">{money(value)}</span>
      </p>
    </div>
  )
}

/** 余额面积图。gradientID 需在同页唯一；threshold > 0 时叠加预警线。 */
export function BalanceArea({
  data,
  gradientID,
  fromZero = false,
  threshold,
}: {
  data: TrendPoint[]
  gradientID: string
  fromZero?: boolean
  threshold?: number
}) {
  return (
    <ResponsiveContainer width="100%" height="100%">
      <AreaChart data={data} margin={{ top: 10, right: 0, left: 0, bottom: 0 }}>
        <defs>
          <linearGradient id={gradientID} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--brand)" stopOpacity={0.28} />
            <stop offset="100%" stopColor="var(--brand)" stopOpacity={0} />
          </linearGradient>
        </defs>
        <CartesianGrid stroke="var(--border)" strokeDasharray="3 4" strokeOpacity={0.75} vertical={false} />
        <XAxis dataKey="label" tickLine={false} axisLine={false} tick={AXIS} dy={6} minTickGap={48} padding={{ left: 16, right: 16 }} />
        <YAxis
          orientation="right"
          tickLine={false}
          axisLine={false}
          width={52}
          tick={AXIS}
          tickCount={4}
          tickFormatter={compactUSD}
          domain={fromZero ? [0, "auto"] : ["auto", "auto"]}
        />
        <Tooltip content={<ChartTooltip name="余额" />} cursor={{ stroke: "var(--brand)", strokeDasharray: "3 3", strokeOpacity: 0.45 }} />
        {threshold != null && threshold > 0 ? (
          <ReferenceLine
            y={threshold}
            stroke="var(--warning)"
            strokeDasharray="4 4"
            strokeOpacity={0.75}
            label={{ value: `预警 ${compactUSD(threshold)}`, position: "insideTopLeft", fill: "var(--warning)", fontSize: 11 }}
          />
        ) : null}
        <Area
          type="monotone"
          dataKey="value"
          stroke="var(--brand)"
          strokeWidth={2.25}
          fill={`url(#${gradientID})`}
          dot={false}
          activeDot={{ r: 4.5, fill: "var(--brand)", stroke: "var(--card)", strokeWidth: 2 }}
          isAnimationActive={false}
        />
      </AreaChart>
    </ResponsiveContainer>
  )
}

export function CostBars({ data }: { data: TrendPoint[] }) {
  return (
    <ResponsiveContainer width="100%" height="100%">
      <BarChart data={data} margin={{ top: 4, right: 0, left: 0, bottom: 0 }}>
        <XAxis dataKey="label" tickLine={false} axisLine={false} tick={AXIS} dy={6} minTickGap={24} />
        <YAxis orientation="right" tickLine={false} axisLine={false} width={52} tick={AXIS} tickCount={2} tickFormatter={compactUSD} />
        <Tooltip content={<ChartTooltip name="消费" />} cursor={{ fill: "var(--muted)" }} />
        <Bar dataKey="value" fill="var(--token-cache)" fillOpacity={0.45} radius={[4, 4, 0, 0]} maxBarSize={36} isAnimationActive={false} />
      </BarChart>
    </ResponsiveContainer>
  )
}
