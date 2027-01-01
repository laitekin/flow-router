import type { DragEvent } from "react"
import { Plus, SlidersHorizontal } from "lucide-react"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import { tierLabel } from "../route-tiers"
import {
  demandShare, lineOf, percentText, PROTO_LABEL, rateText, successRate,
  type Board, type BoardGroup, type BoardRoute, type GroupHealth, type GroupState, type LineInfo,
} from "./board"
import { rateTone } from "./upstream-pool"
import type { Sub2APIGroup } from "./use-switchboard"

interface GroupLaneProps {
  group: BoardGroup
  state: GroupState
  board: Board
  lines: Map<string, LineInfo>
  health: GroupHealth
  shops: Sub2APIGroup[]
  changed: boolean
  /** 正在拖的线路和这个组不像同一类：变淡提醒，但不拦 */
  dim: boolean
  spot: string | null
  selected: string | null
  settingsOpen: boolean
  dragging: boolean
  dragged: string | null
  /** 刚放进来的那条，落位时缩一下 */
  landed: string | null
  overIndex: number | null
  picking: boolean
  onSelect: (line: string | null) => void
  onSettings: () => void
  onOver: (index: number) => void
  onDrop: (index: number) => void
  onDragStart: (event: DragEvent, route: BoardRoute) => void
  onDragEnd: () => void
  onAdd: () => void
}

function shopText(shops: Sub2APIGroup[]): string {
  const active = shops.filter((s) => s.active)
  if (active.length === 0) return ""
  const [first] = active
  return `售价 ${rateText(first.rate_multiplier)}${active.length > 1 ? `，供给 ${active.length} 个站点分组` : ""}`
}

export function GroupLane(props: GroupLaneProps) {
  const { group, state, board, lines, health, dragging, overIndex, spot, picking } = props
  const demand = demandShare(group).slice(0, 2).map((d) => `${PROTO_LABEL[d.wire]} ${percentText(d.percent)}`).join("，")
  const used = Object.values(group.demand).some(Boolean)
  const shops = shopText(props.shops)
  const last = state.routes.length

  return (
    <section
      aria-label={group.name}
      data-group={group.id}
      className={cn("@container rounded-xl border bg-card transition-[opacity,border-color,box-shadow] duration-200", props.dim && "opacity-45", dragging && !props.dim && "border-ring/70", overIndex !== null && "border-foreground shadow-md")}
    >
      <div className="flex flex-col @xl:flex-row">
      <div className="flex w-full shrink-0 flex-col gap-0.5 px-4 pt-3 pb-1 @xl:w-48 @xl:pb-3">
        <div className="flex items-start justify-between gap-1.5">
          <h2 className="min-w-0 pt-0.5 text-[15px] leading-snug font-semibold break-words">
            {group.name}
            {props.changed ? <span className="ml-1.5 inline-block size-1.5 rounded-full bg-amber-500 align-middle" title="有改动未应用" /> : null}
          </h2>
          <button
            type="button"
            aria-pressed={props.settingsOpen}
            aria-label={`${group.name} 容错设置`}
            onClick={props.onSettings}
            className={cn("flex h-7 shrink-0 items-center gap-1 rounded-md px-2 text-xs font-medium", props.settingsOpen ? "bg-foreground text-background" : "bg-muted hover:bg-accent")}
          >
            <SlidersHorizontal className="size-3" />容错
          </button>
        </div>
        {shops ? <span className="text-xs text-muted-foreground" title={props.shops.map((s) => `${s.name} ${rateText(s.rate_multiplier)}`).join("\n")}>{shops}</span> : null}
        <span className="text-xs text-muted-foreground">{group.requests > 0 ? `近 24 小时 ${group.requests} 次请求` : "近 24 小时没有请求"}</span>
        {used ? <span className="text-xs text-muted-foreground">用户用 {demand}</span> : null}
        {health.warnings.map((w) => <span key={w} className={cn("text-xs font-medium", SOFT.amber.text)}>{w}</span>)}
      </div>

      <div className="flex min-w-0 flex-1 items-stretch overflow-x-auto p-2.5 [scrollbar-width:thin] @xl:pl-0">
        {state.routes.map((route, i) => {
          const line = lineOf(lines, route.line)
          const stat = route.id ? board.stats[route.id] : undefined
          const rate = successRate(stat)
          const gap = overIndex === i
          const chosen = props.selected === route.line
          return (
            <div
              key={route.line}
              className="flex max-w-56 min-w-36 flex-1 items-stretch"
              onDragOver={(e) => {
                if (!dragging) return
                e.preventDefault()
                const box = e.currentTarget.getBoundingClientRect()
                props.onOver(e.clientX < box.left + box.width / 2 ? i : i + 1)
              }}
              onDrop={(e) => { if (dragging) { e.preventDefault(); props.onDrop(overIndex ?? i) } }}
            >
              <div aria-hidden className={cn("mx-1 shrink-0 rounded-lg transition-[width,background-color] duration-150", gap ? "w-9 bg-foreground" : dragging && !props.dim ? "w-1.5 bg-foreground/15" : "w-1")} />
              <button
                type="button"
                draggable
                data-line={route.line}
                aria-pressed={chosen}
                onDragStart={(e) => props.onDragStart(e, route)}
                onDragEnd={props.onDragEnd}
                onClick={() => props.onSelect(chosen ? null : route.line)}
                className={cn(
                  "flex min-w-0 flex-1 cursor-grab flex-col gap-1 rounded-[10px] border px-2.5 py-2 text-left transition-[opacity,border-color,box-shadow,translate,scale] duration-150 hover:-translate-y-px hover:shadow-md active:scale-[1.02] active:cursor-grabbing active:shadow-lg",
                  i === 0 && "bg-muted/50",
                  (chosen || spot === line.pool) && "border-foreground",
                  spot && spot !== line.pool && "opacity-35",
                  props.dragged === route.line && "scale-[0.97] border-dashed opacity-35 shadow-none",
                  props.landed === route.line && "animate-in zoom-in-[1.04] duration-[250ms]",
                )}
              >
                <span className="flex items-center justify-between gap-1.5">
                  <span className={cn("rounded-md px-2 py-px text-xs font-medium", i === 0 ? "bg-foreground text-background" : "bg-muted text-foreground/80")}>{tierLabel(i)}</span>
                  <span className={cn("text-xs font-medium", rateTone(rate))}>
                    {rate === null ? "未用到" : stat!.total < 20 ? `${stat!.ok}/${stat!.total} 成功` : `${Math.floor(rate)}%`}
                  </span>
                </span>
                <span className="min-w-0">
                  <span className="block truncate text-sm font-semibold">{line.upstream}</span>
                  {line.name !== line.upstream ? <span className="block truncate text-xs text-muted-foreground" title={line.name}>{line.name}</span> : null}
                </span>
                <span className="mt-auto flex justify-between gap-2 text-xs text-muted-foreground">
                  <span className="font-mono tabular-nums">{rateText(line.rate)}</span><span>{PROTO_LABEL[route.protocol]}</span>
                </span>
                {health.risks[i] ? <span className={cn("border-t pt-1 text-xs font-medium", SOFT.rose.text)}>{health.risks[i]}</span> : null}
              </button>
            </div>
          )
        })}
        <div
          className="flex min-w-11 flex-1 items-stretch"
          onDragOver={(e) => { if (dragging) { e.preventDefault(); props.onOver(last) } }}
          onDrop={(e) => { if (dragging) { e.preventDefault(); props.onDrop(last) } }}
        >
          {picking ? (
            <button type="button" onClick={props.onAdd} className="mx-1 flex min-h-16 flex-1 items-center justify-center gap-1 rounded-[10px] border border-dashed border-foreground text-xs font-medium hover:bg-accent">
              <Plus className="size-3.5" />放到这里
            </button>
          ) : (
            <div className={cn(
              "mx-1 flex min-h-16 flex-1 items-center justify-center rounded-[10px] border border-dashed text-center text-xs text-muted-foreground",
              overIndex === last ? "border-foreground bg-muted" : dragging ? "border-muted-foreground/50" : last > 0 && "border-transparent",
            )}>
              {dragging ? "放到最后" : last === 0 ? "拖一条上游过来" : ""}
            </div>
          )}
        </div>
      </div>
      </div>
    </section>
  )
}
