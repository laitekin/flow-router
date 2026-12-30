/** 按自然日的日期范围，YYYY-MM-DD，含首尾两天，本地时区。 */
export interface DateRange {
  from: string
  to: string
}

export const DATE_PRESETS = [
  { id: "today", label: "今天" },
  { id: "yesterday", label: "昨天" },
  { id: "before-yesterday", label: "前天" },
  { id: "7d", label: "近 7 天" },
  { id: "30d", label: "近 30 天" },
  { id: "week", label: "本周" },
  { id: "last-week", label: "上周" },
  { id: "month", label: "本月" },
  { id: "last-month", label: "上月" },
] as const

export type DatePreset = (typeof DATE_PRESETS)[number]["id"]

export function toDay(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0")
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

export function fromDay(day: string): Date {
  const [y, m, d] = day.split("-").map(Number)
  return new Date(y, m - 1, d)
}

export const addDays = (d: Date, days: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + days)

/** 一周从周一开始。 */
export function presetRange(id: DatePreset, now = new Date()): DateRange {
  const range = (from: Date, to: Date = now) => ({ from: toDay(from), to: toDay(to) })
  const y = now.getFullYear()
  const m = now.getMonth()
  const monday = addDays(now, -((now.getDay() + 6) % 7))
  switch (id) {
    case "today": return range(now)
    case "yesterday": return range(addDays(now, -1), addDays(now, -1))
    case "before-yesterday": return range(addDays(now, -2), addDays(now, -2))
    case "7d": return range(addDays(now, -6))
    case "30d": return range(addDays(now, -29))
    case "week": return range(monday)
    case "last-week": return range(addDays(monday, -7), addDays(monday, -1))
    case "month": return range(new Date(y, m, 1))
    case "last-month": return range(new Date(y, m - 1, 1), new Date(y, m, 0))
  }
}

export function rangeText({ from, to }: DateRange): string {
  const short = (day: string) => day.replaceAll("-", "/")
  return from === to ? short(from) : `${short(from)} – ${short(to)}`
}
