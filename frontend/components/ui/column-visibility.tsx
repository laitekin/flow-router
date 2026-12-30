import { useCallback, useState, type ReactNode } from "react"
import { EyeOff, Plus } from "lucide-react"
import { toast } from "sonner"
import { TableHead } from "@/components/ui/table"
import { defaultVisibility, parseVisibility, withColumn, type ColumnDef, type ColumnVisibility } from "@/lib/column-visibility"
import { cn } from "@/lib/utils"

export function useColumnVisibility<Id extends string>(storageKey: string, columns: readonly ColumnDef<Id>[]) {
  const [visible, setVisible] = useState<ColumnVisibility<Id>>(() => {
    try {
      return parseVisibility(window.localStorage.getItem(storageKey), columns)
    } catch {
      return defaultVisibility(columns)
    }
  })
  const save = useCallback((next: ColumnVisibility<Id>) => {
    setVisible(next)
    try {
      window.localStorage.setItem(storageKey, JSON.stringify(next))
    } catch {
      /* 隐私模式或空间不足：只在本次生效 */
    }
  }, [storageKey])
  const toggle = (id: Id, show: boolean) => {
    const next = withColumn(visible, id, show)
    if (next === visible) toast.message("至少保留一列")
    else save(next)
  }
  return {
    visible,
    show: (id: Id) => toggle(id, true),
    hide: (id: Id) => toggle(id, false),
    showAll: () => save(Object.fromEntries(columns.map((c) => [c.id, true])) as ColumnVisibility<Id>),
    reset: () => save(defaultVisibility(columns)),
  }
}

/** 点一下就隐藏这一列的表头。 */
export function HideableHead({ label, onHide, className, children }: { label: string; onHide: () => void; className?: string; children?: ReactNode }) {
  return (
    <TableHead className={className}>
      <button
        type="button"
        onClick={onHide}
        title={`点击隐藏「${label}」列`}
        aria-label={`隐藏「${label}」列`}
        className="group/hide -mx-1.5 inline-flex h-8 cursor-pointer items-center gap-1 rounded-md px-1.5 outline-none transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
      >
        {children ?? label}
        <EyeOff className="size-3 opacity-35 transition-opacity group-hover/hide:opacity-100" aria-hidden />
      </button>
    </TableHead>
  )
}

/** 收起的列排在表格上方，点一下加回来。 */
export function HiddenColumns<Id extends string>({ columns, state, className }: {
  columns: readonly ColumnDef<Id>[]
  state: ReturnType<typeof useColumnVisibility<Id>>
  className?: string
}) {
  const hidden = columns.filter((c) => !state.visible[c.id])
  const link = "h-7 cursor-pointer rounded-md px-1.5 text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
  return (
    <div className={cn("flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground", className)}>
      {hidden.length === 0 ? <span>点表头可以隐藏那一列</span> : <span>已隐藏，点一下显示：</span>}
      {hidden.map((c) => (
        <button
          key={c.id}
          type="button"
          onClick={() => state.show(c.id)}
          aria-label={`显示「${c.label}」列`}
          className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-dashed border-border px-2 outline-none transition-colors hover:border-solid hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        >
          <Plus className="size-3" aria-hidden />
          {c.label}
        </button>
      ))}
      {hidden.length > 1 ? <button type="button" onClick={state.showAll} className={link}>全部显示</button> : null}
      {columns.some((c) => state.visible[c.id] === !!c.hidden) ? <button type="button" onClick={state.reset} className={link}>恢复默认</button> : null}
    </div>
  )
}
