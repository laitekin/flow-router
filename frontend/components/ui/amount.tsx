import { money } from "@/lib/format"
import { cn } from "@/lib/utils"

/** 金额：整数部分为主，小数部分压暗，扫读时先看到量级。 */
export function Amount({ value, className }: { value: number | null | undefined; className?: string }) {
  const text = money(value)
  const dot = text.lastIndexOf(".")
  if (dot < 0) return <span className={cn("tabular-nums text-muted-foreground", className)}>{text}</span>
  return (
    <span className={cn("tabular-nums", className)}>
      {text.slice(0, dot)}
      <span className="opacity-45">{text.slice(dot)}</span>
    </span>
  )
}
