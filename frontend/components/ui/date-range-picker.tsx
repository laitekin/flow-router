import { useState } from "react"
import { CalendarDays } from "lucide-react"
import { zhCN } from "react-day-picker/locale"
import { Button } from "@/components/ui/button"
import { Calendar } from "@/components/ui/calendar"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { addDays, fromDay, rangeText, toDay, type DateRange } from "@/lib/date-range"
import { cn } from "@/lib/utils"

/** 日历选日期范围：点开始那天，再点结束那天；同一天点两次就是只看那天。 */
export function DateRangePicker({ value, onChange, maxDays, active, className }: {
  /** 没有选日期时按钮显示「选日期」 */
  value: DateRange | null
  onChange: (range: DateRange) => void
  maxDays?: number
  active?: boolean
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const [start, setStart] = useState<Date | null>(null)
  const today = new Date()
  const selected = start ? { from: start, to: start } : value ? { from: fromDay(value.from), to: fromDay(value.to) } : undefined
  const outOfReach = start && maxDays ? [{ before: addDays(start, 1 - maxDays) }, { after: addDays(start, maxDays - 1) }] : []

  function pick(day: Date) {
    if (!start) {
      setStart(day)
      return
    }
    const [from, to] = start <= day ? [start, day] : [day, start]
    setStart(null)
    setOpen(false)
    onChange({ from: toDay(from), to: toDay(to) })
  }

  return (
    <Popover open={open} onOpenChange={(next) => { setOpen(next); setStart(null) }}>
      <PopoverTrigger asChild>
        <Button type="button" size="sm" variant="outline" className={cn("h-8 font-normal tabular-nums", active && "border-foreground", className)}>
          <CalendarDays className="size-4" />
          {value ? rangeText(value) : "选日期"}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-auto p-0">
        <Calendar
          mode="range"
          locale={zhCN}
          numberOfMonths={2}
          defaultMonth={addDays(value ? fromDay(value.to) : today, -31)}
          endMonth={today}
          selected={selected}
          onSelect={(_, day) => pick(day)}
          disabled={[{ after: today }, ...outOfReach]}
        />
        <p className="border-t px-3 py-2 text-xs text-muted-foreground" aria-live="polite">
          {start ? `从 ${rangeText({ from: toDay(start), to: toDay(start) })} 开始，再点结束那天；只看这一天就再点一次` : `先点开始那天${maxDays ? `，最多 ${maxDays} 天` : ""}`}
        </p>
      </PopoverContent>
    </Popover>
  )
}
