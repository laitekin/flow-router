import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

/** 页面里的标准内容块：精致圆角 + 暗色内光泽描边 + 可选图标标题栏。 */
export function Panel({
  title, hint, icon, action, interactive = false, className, children,
}: {
  title?: ReactNode
  hint?: ReactNode
  icon?: ReactNode
  action?: ReactNode
  interactive?: boolean
  className?: string
  children: ReactNode
}) {
  return (
    <section
      className={cn(
        "min-w-0 overflow-hidden rounded-2xl border border-border bg-card shadow-card transition-[border-color,box-shadow,transform] duration-200",
        interactive && "hover:-translate-y-0.5 hover:border-brand/30 hover:shadow-card-hover",
        className,
      )}
    >
      {title ? (
        <header className="flex min-h-13 items-center gap-2.5 border-b border-border/70 px-5 py-3">
          {icon ? <span className="shrink-0">{icon}</span> : null}
          <h2 className="text-sm font-semibold tracking-tight">{title}</h2>
          {hint ? <p className="truncate text-xs text-muted-foreground">{hint}</p> : null}
          {action ? <div className="ml-auto flex shrink-0 items-center gap-1.5">{action}</div> : null}
        </header>
      ) : null}
      {children}
    </section>
  )
}
