import type { ReactNode } from "react"
import { Inbox, SearchX, TriangleAlert, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { TableCell, TableRow } from "@/components/ui/table"
import { cn } from "@/lib/utils"

/**
 * 没有内容时：是什么情况、为什么、下一步能做什么。
 * 标题不带标点；说明只写标题没说到的；有事可做就给按钮。
 */
export function EmptyState({ icon: Icon = Inbox, title, children, action, compact, className }: {
  icon?: LucideIcon
  title: string
  children?: ReactNode
  action?: ReactNode
  /** 放在小卡片里 */
  compact?: boolean
  className?: string
}) {
  return (
    <div className={cn("flex flex-col items-center px-5 text-center", compact ? "py-10" : "py-16", className)}>
      <span className="flex size-10 items-center justify-center rounded-xl bg-muted text-muted-foreground"><Icon className="size-5" strokeWidth={1.75} /></span>
      <p className="mt-3 text-sm font-medium">{title}</p>
      {children ? <p className="mt-1 max-w-sm text-sm leading-6 text-pretty text-muted-foreground">{children}</p> : null}
      {action ? <div className="mt-4">{action}</div> : null}
    </div>
  )
}

/** 放在表格里占一整行。表格比屏幕宽时停在看得见的地方，不跟着滚出去。 */
export function EmptyRow({ colSpan, children }: { colSpan: number; children: ReactNode }) {
  return (
    <TableRow className="hover:bg-transparent">
      <TableCell colSpan={colSpan} className="p-0 whitespace-normal"><div className="sticky left-0 w-full max-w-[calc(100vw-4rem)] lg:max-w-none">{children}</div></TableCell>
    </TableRow>
  )
}

/** 筛选后一条都没有。 */
export function NoMatches({ title = "没有符合条件的", onClear, compact }: { title?: string; onClear?: () => void; compact?: boolean }) {
  return <EmptyState icon={SearchX} title={title} compact={compact} action={onClear ? <Button variant="outline" size="sm" onClick={onClear}>清除筛选</Button> : undefined} />
}

/** 整块内容没读到。 */
export function ErrorState({ title, error, onRetry, action }: { title: string; error: string; onRetry?: () => void; action?: ReactNode }) {
  return (
    <section role="alert" className="mx-auto max-w-xl rounded-2xl border border-border bg-card shadow-card">
      <EmptyState icon={TriangleAlert} title={title} action={onRetry || action ? <div className="flex flex-wrap justify-center gap-2">{onRetry ? <Button size="sm" onClick={onRetry}>重试</Button> : null}{action}</div> : undefined}>
        <span className="break-words">{error}</span>
      </EmptyState>
    </section>
  )
}
