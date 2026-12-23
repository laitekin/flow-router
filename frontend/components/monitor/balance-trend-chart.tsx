"use client"

import { Area, AreaChart, Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"
import { money } from "@/lib/format"

export interface TrendPoint {
  /** 横轴标签 */
  label: string
  value: number | null
}

const AXIS = { fill: "var(--muted-foreground)", fontSize: 12 }

function compactUSD(value: number) {
  if (Math.abs(value) >= 1000) return `$${(value / 1000).toFixed(Math.abs(value) >= 10000 ? 0 : 1)}k`
  return `$${value.toFixed(Math.abs(value) >= 10 || value === 0 ? 0 : 2)}`
}

function ChartTooltip({ active, payload, label, name }: { active?: boolean; payload?: { value?: number }[]; label?: string; name: string }) {
  const value = payload?.[0]?.value
  if (!active || value == null) return null
  return (
    <div className="rounded-lg border border-border bg-popover px-3 py-2 text-sm shadow-lg">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="mt-0.5 tabular-nums"><span className="text-muted-foreground">{name}</span> <span className="font-medium">{money(value)}</span></p>
    </div>
  )
}

/** 余额面积图。gradientID 需在同页唯一。 */
export function BalanceArea({ data, gradientID, fromZero = false }: { data: TrendPoint[]; gradientID: string; fromZero?: boolean }) {
  return (
    <ResponsiveContainer width="100%" height="100%">
      <AreaChart data={data} margin={{ top: 8, right: 0, left: 0, bottom: 0 }}>
        <defs>
          <linearGradient id={gradientID} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--brand)" stopOpacity={0.12} />
            <stop offset="100%" stopColor="var(--brand)" stopOpacity={0} />
          </linearGradient>
        </defs>
        <CartesianGrid stroke="var(--border)" vertical={false} />
        <XAxis dataKey="label" tickLine={false} axisLine={false} tick={AXIS} dy={6} minTickGap={48} padding={{ left: 18, right: 18 }} />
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
        <Tooltip content={<ChartTooltip name="余额" />} cursor={{ stroke: "var(--input)" }} />
        <Area
          type="monotone"
          dataKey="value"
          stroke="var(--brand)"
          strokeWidth={2}
          fill={`url(#${gradientID})`}
          dot={false}
          activeDot={{ r: 4, fill: "var(--brand)", stroke: "var(--card)", strokeWidth: 2 }}
          isAnimationActive={false}
        />
      </AreaChart>
    </ResponsiveContainer>
  )
}

export function CostBars({ data }: { data: TrendPoint[] }) {
  return (
    <ResponsiveContainer width="100%" height="100%">
      <BarChart data={data} margin={{ top: 8, right: 0, left: 0, bottom: 0 }}>
        <CartesianGrid stroke="var(--border)" vertical={false} />
        <XAxis dataKey="label" tickLine={false} axisLine={false} tick={AXIS} dy={6} minTickGap={24} />
        <YAxis orientation="right" tickLine={false} axisLine={false} width={52} tick={AXIS} tickCount={5} tickFormatter={compactUSD} />
        <Tooltip content={<ChartTooltip name="消费" />} cursor={{ fill: "var(--muted)" }} />
        <Bar dataKey="value" fill="var(--brand)" fillOpacity={0.75} radius={[6, 6, 0, 0]} maxBarSize={28} isAnimationActive={false} />
      </BarChart>
    </ResponsiveContainer>
  )
}
