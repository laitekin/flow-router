import { useState, type FocusEvent, type KeyboardEvent, type PointerEvent } from "react"
import { cn } from "@/lib/utils"
import { beijingTime, hourOf, LEVEL_LABEL, ms, type Cell, type Level } from "./utils"

const CELL: Record<Level, string> = {
  good: "bg-emerald-500/45 hover:bg-emerald-500/70", fair: "bg-amber-500/60 hover:bg-amber-500/85", poor: "bg-rose-500/75 hover:bg-rose-500", unknown: "bg-foreground/15 hover:bg-foreground/25",
}

interface Tip { x: number; y: number; row: number; col: number }

/** 一格一小时。指到就提示，点一格往下看那个小时。左右键在一行里移动。 */
export function Heat({ rows, dim, onOpen }: {
  rows: { name: string; cells: Cell[] }[]
  /** 只突出这一行 */
  dim?: string
  onOpen?: (row: string, at: number) => void
}) {
  const [tip, setTip] = useState<Tip | null>(null)
  function point(e: PointerEvent<HTMLElement> | FocusEvent<HTMLElement>) {
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-cell]")
    if (!el) return setTip(null)
    const [row, col] = el.dataset.cell!.split("-").map(Number)
    const box = el.getBoundingClientRect(), host = e.currentTarget.getBoundingClientRect()
    setTip({ row, col, x: Math.min(Math.max(box.left - host.left + box.width / 2, 84), host.width - 84), y: row === 0 ? box.bottom - host.top : box.top - host.top })
  }
  function step(e: KeyboardEvent<HTMLElement>) {
    const d = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-cell]")
    if (!d || !el) return
    e.preventDefault()
    let next = el
    do next = (d < 0 ? next.previousElementSibling : next.nextElementSibling) as HTMLElement
    while (next?.hasAttribute("disabled"))
    if (next?.hasAttribute("data-cell")) next.focus()
  }
  const at = tip ? rows[tip.row]?.cells[tip.col] : undefined
  return (
    <div className="min-w-[34rem]">
      <div className="relative space-y-1" onPointerOver={point} onPointerLeave={() => setTip(null)} onFocus={point} onBlur={() => setTip(null)} onKeyDown={step}>
        {rows.map((r, y) => {
          const last = r.cells.findLastIndex((c) => c.stat)
          return (
            <div key={r.name} role="group" aria-label={r.name} className={cn("grid grid-cols-[3.5rem_repeat(24,minmax(0,1fr))] items-center gap-0.5 transition-opacity duration-200", dim && dim !== r.name && "opacity-30")}>
              <span className="text-xs text-muted-foreground">{r.name}</span>
              {r.cells.map((c, x) => (
                <button key={c.at} type="button" data-cell={`${y}-${x}`} disabled={!c.stat} tabIndex={x === last ? 0 : -1} onClick={() => onOpen?.(r.name, c.at)}
                  aria-label={`${beijingTime(c.at)}，${c.stat ? `${c.stat.requests} 次请求，往返 ${ms(c.stat.p50)}，${LEVEL_LABEL[c.stat.level]}` : "没有请求"}`}
                  className={cn("flex h-7 items-center justify-center rounded-[5px] text-xs tabular-nums outline-none transition-[background-color,scale] duration-100 focus-visible:ring-2 focus-visible:ring-ring",
                    c.stat ? cn(CELL[c.stat.level], "hover:scale-110", onOpen ? "cursor-pointer" : "cursor-default") : "border border-dashed border-border")}>
                  {c.stat && c.stat.p50 > 0 ? <span className="hidden 2xl:inline">{c.stat.p50}</span> : null}
                </button>
              ))}
            </div>
          )
        })}
        <div aria-hidden className="grid grid-cols-[3.5rem_repeat(24,minmax(0,1fr))] gap-0.5">
          <span />
          {rows[0].cells.map((c) => <span key={c.at} className="text-center text-xs text-muted-foreground tabular-nums">{hourOf(c.at) % 3 === 0 ? hourOf(c.at) : ""}</span>)}
        </div>
        {/* 第一行的提示放下面：上面会被横向滚动的容器裁掉 */}
        {tip && at ? (
          <div aria-hidden style={{ left: tip.x, top: tip.y }} className={cn("pointer-events-none absolute z-10 rounded-lg border border-border bg-popover px-3 py-2 text-sm whitespace-nowrap shadow-lg", tip.row === 0 ? "-translate-x-1/2 translate-y-1.5" : "-translate-x-1/2 -translate-y-[calc(100%+6px)]")}>
            {at.stat ? <p className="font-medium tabular-nums">{at.stat.p50 > 0 ? ms(at.stat.p50) : "没有延迟数据"}<span className="ml-2 font-normal text-muted-foreground">{LEVEL_LABEL[at.stat.level]}</span></p> : <p>没有请求</p>}
            <p className="text-xs text-muted-foreground tabular-nums">{beijingTime(at.at)}{at.stat ? `，${at.stat.requests} 次，重传 ${at.stat.loss_pct}%` : ""}</p>
          </div>
        ) : null}
      </div>
      <p className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        {(Object.keys(CELL) as Level[]).map((l) => <span key={l} className="flex items-center gap-1.5"><span className={cn("size-3 rounded-[3px]", CELL[l].split(" ")[0])} />{LEVEL_LABEL[l]}</span>)}
        <span className="flex items-center gap-1.5"><span className="size-3 rounded-[3px] border border-dashed border-border" />没有请求</span>
      </p>
    </div>
  )
}
