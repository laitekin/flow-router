import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

/** 页面里的标准内容块：标题 + 内容，靠留白分开，不画横线。内边距由内容自己决定。 */
export function Panel({
  title, hint, action, className, children,
}: {
  title?: ReactNode
  hint?: ReactNode
  action?: ReactNode
  className?: string
  children: ReactNode
}) {
  return (
    <section className={cn("min-w-0 overflow-hidden rounded-2xl border border-border bg-card shadow-card", className)}>
      {title ? (
        <header className="flex min-h-14 flex-wrap items-center gap-x-3 gap-y-1 px-5 pt-4 pb-3">
          <h2 className="text-[15px] font-semibold">{title}</h2>
          {hint ? <p className="truncate text-sm text-muted-foreground">{hint}</p> : null}
          {action ? <div className="ml-auto flex shrink-0 items-center gap-1">{action}</div> : null}
        </header>
      ) : null}
      {children}
    </section>
  )
}
