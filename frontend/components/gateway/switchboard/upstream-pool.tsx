import { useState, type DragEvent } from "react"
import { ChevronRight, GripVertical } from "lucide-react"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import { balanceLow, rateText, stateOf, type Board, type Draft, type LineInfo } from "./board"

interface UpstreamPoolProps {
  board: Board
  draft: Draft
  lines: Map<string, LineInfo>
  /** 当前筛选下要显示的线路 */
  visible: (line: LineInfo) => boolean
  spot: string | null
  onSpot: (upstream: string | null) => void
  picked: string | null
  onPick: (line: string | null) => void
  onDragStart: (event: DragEvent, line: string) => void
  onDragEnd: () => void
  /** 正在拖一条已经接在组里的线路 */
  removing: boolean
  removeOver: boolean
  onRemoveOver: () => void
  onRemoveDrop: () => void
}

export function UpstreamPool(props: UpstreamPoolProps) {
  const { board, draft, lines, visible, spot, onSpot, picked, onPick, removing, removeOver } = props
  const [open, setOpen] = useState<Record<string, boolean>>({})

  // 直连渠道每条就是一个上游，但在这里归成一栏
  const usage = new Map<string, { used: number; total: number; ok: number }>()
  for (const g of board.groups) {
    for (const r of stateOf(g, draft).routes) {
      const u = usage.get(r.line) ?? { used: 0, total: 0, ok: 0 }
      const stat = r.id ? board.stats[r.id] : undefined
      usage.set(r.line, { used: u.used + 1, total: u.total + (stat?.total ?? 0), ok: u.ok + (stat?.ok ?? 0) })
    }
  }
  const pool = board.upstreams
    .map((up) => {
      const rows = up.lines.map((l) => lines.get(l.key)!).filter(visible)
      const sum = up.lines.reduce((a, l) => {
        const u = usage.get(l.key)
        return u ? { used: a.used + u.used, total: a.total + u.total, ok: a.ok + u.ok } : a
      }, { used: 0, total: 0, ok: 0 })
      // 正在用的排前面，找起来快
      rows.sort((a, b) => Number(!!usage.get(b.key)) - Number(!!usage.get(a.key)) || (a.rate ?? 0) - (b.rate ?? 0))
      return { ...up, rows, ...sum }
    })
    .filter((up) => up.rows.length > 0)
    .sort((a, b) => b.used - a.used)

  return (
    <aside
      aria-label="上游"
      data-testid="upstream-pool"
      onDragOver={(e) => { if (removing) { e.preventDefault(); props.onRemoveOver() } }}
      onDrop={(e) => { if (removing) { e.preventDefault(); props.onRemoveDrop() } }}
      className={cn(
        "relative overflow-hidden rounded-xl border bg-card lg:sticky lg:top-20 lg:max-h-[calc(100dvh-7rem)] lg:overflow-y-auto",
        removeOver && "border-destructive",
      )}
    >
      {removing ? (
        <div className={cn("sticky top-0 z-10 border-b px-4 py-8 text-center text-sm font-medium", removeOver ? "bg-destructive text-white" : "bg-muted")}>
          拖到这里，从这个分组撤下
        </div>
      ) : null}
      <div className="flex items-baseline justify-between px-4 pt-3.5 pb-2.5">
        <h2 className="text-[15px] font-semibold">上游</h2>
        <span className="flex gap-3.5 text-xs text-muted-foreground"><span>余额</span><span>用在</span></span>
      </div>
      {pool.map((up) => {
        const expanded = open[up.name] ?? false
        const low = balanceLow(up)
        const rate = up.total > 0 ? (up.ok / up.total) * 100 : null
        const spotted = spot === up.name
        const label = up.used > 0 ? `标出 ${up.name} 用在哪（${up.used} 处）` : `${up.name} 还没有用到`
        return (
          <div key={up.name} className={cn("border-t", expanded && "bg-muted/40")}>
            <div className="flex items-center gap-1 pr-2">
              <button
                type="button"
                aria-expanded={expanded}
                onClick={() => setOpen((o) => ({ ...o, [up.name]: !expanded }))}
                className="flex min-h-12 min-w-0 flex-1 items-center gap-2 py-1.5 pr-1 pl-3.5 text-left"
              >
                <ChevronRight className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform", expanded && "rotate-90")} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{up.name}</span>
                  <span title="近 24 小时" className={cn("block text-xs", low ? SOFT.rose.text : rateTone(rate))}>
                    {low ? "余额不足" : rate === null ? "没有请求" : `成功率 ${Math.floor(rate)}%`}
                  </span>
                </span>
                <span className={cn("font-mono text-[13px] tabular-nums", low && SOFT.rose.text)}>{up.balance == null ? "—" : up.balance.toFixed(2)}</span>
              </button>
              <button
                type="button"
                aria-pressed={spotted}
                aria-label={label}
                title={label}
                disabled={up.used === 0}
                onClick={() => onSpot(spotted ? null : up.name)}
                className={cn("size-9 shrink-0 rounded-lg font-mono text-[13px]", spotted ? "bg-foreground text-background" : up.used > 0 ? "bg-muted hover:bg-accent" : "text-muted-foreground")}
              >
                {up.used}
              </button>
            </div>
            {expanded ? (
              <ul className="space-y-1.5 px-3 pb-3">
                {up.rows.map((line) => (
                  <li key={line.key}>
                    <button
                      type="button"
                      draggable={!line.gone}
                      disabled={line.gone}
                      aria-pressed={picked === line.key}
                      data-line={line.key}
                      title="拖到右边的分组里，或点一下再选分组"
                      onClick={() => onPick(picked === line.key ? null : line.key)}
                      onDragStart={(e) => props.onDragStart(e, line.key)}
                      onDragEnd={props.onDragEnd}
                      className={cn(
                        "flex min-h-9 w-full items-center gap-2 rounded-lg border bg-card px-2 py-1.5 text-left",
                        line.gone ? "opacity-50" : "cursor-grab active:cursor-grabbing",
                        picked === line.key && "border-foreground",
                      )}
                    >
                      <GripVertical className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1 text-[13px] leading-snug break-words">{line.name}{line.gone ? "（已下架）" : ""}</span>
                      <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{rateText(line.rate)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        )
      })}
      {pool.length === 0 ? <p className="border-t px-4 py-6 text-center text-sm text-muted-foreground">没有这一类的上游</p> : null}
    </aside>
  )
}

export function rateTone(rate: number | null): string {
  if (rate === null) return "text-muted-foreground"
  return rate >= 95 ? SOFT.emerald.text : rate >= 80 ? SOFT.amber.text : SOFT.rose.text
}
