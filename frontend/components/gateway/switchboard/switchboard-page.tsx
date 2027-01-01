import { CircleCheck } from "lucide-react"
import { EmptyState, ErrorState } from "@/components/empty-state"
import { useEffect, useRef, useState, type DragEvent } from "react"
import { useBlocker } from "react-router-dom"
import { toast } from "sonner"
import { LoadingPanel } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { cn } from "@/lib/utils"
import {
  bestProto, checkTargets, diffGroup, edit, groupHealth, groupKind, KIND_LABEL, lineLabel, lineOf, place, rewind, stateOf, targetKey,
  type BoardGroup, type BoardRoute, type CheckTarget, type Kind, type LineInfo,
} from "./board"
import { GroupLane } from "./group-lane"
import { ChangesPanel, HistoryPanel, LinePanel, SettingsPanel } from "./side-panels"
import { UpstreamPool } from "./upstream-pool"
import { useSwitchboard } from "./use-switchboard"

interface Drag { line: string; from?: number }
type Over = { group: number; index: number } | "tray"
type Focus = { group: number; line?: string }

const KINDS: Kind[] = ["gpt", "claude", "gemini", "cn", "image", "other"]

export function SwitchboardPage() {
  const s = useSwitchboard()
  const { board, draft, lines } = s
  const { confirm, dialog } = useConfirm()
  const [kind, setKind] = useState<Kind | "all">("all")
  const [onlyBad, setOnlyBad] = useState(false)
  const [showIdle, setShowIdle] = useState(false)
  const [spot, setSpot] = useState<string | null>(null)
  const [picked, setPicked] = useState<string | null>(null)
  const [focus, setFocus] = useState<Focus | null>(null)
  const [drag, setDrag] = useState<Drag | null>(null)
  const [landed, setLanded] = useState<{ group: number; line: string } | null>(null)
  const [over, setOver] = useState<Over | null>(null)

  const panels = useRef<HTMLElement>(null)
  /** 窄屏上详情和改动排在最下面，要带过去才看得见。 */
  const showPanels = (always: boolean) => {
    if (always || !window.matchMedia("(min-width: 1024px)").matches) {
      requestAnimationFrame(() => panels.current?.scrollIntoView({ behavior: "smooth", block: "start" }))
    }
  }
  const openFocus = (next: Focus | null) => { setFocus(next); if (next) showPanels(false) }

  const dirty = Object.keys(draft).length
  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty > 0 && currentLocation.pathname !== nextLocation.pathname)
  useEffect(() => {
    if (blocker.state !== "blocked") return
    void confirm({ title: "放弃没应用的改动？", description: `还有 ${dirty} 个分组的改动没有应用。`, confirmLabel: "放弃", destructive: true })
      .then((ok) => (ok ? blocker.proceed() : blocker.reset()))
  }, [blocker.state])
  useEffect(() => {
    if (dirty === 0) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [dirty])

  if (!board) {
    return s.error ? (
      <ErrorState title="接线台没有读到" error={s.error} onRetry={() => void s.load()} />
    ) : <LoadingPanel />
  }

  const kindMatches = (k: Kind) => kind === "all" || k === kind
  const lanes = board.groups
    .filter((g) => kindMatches(groupKind(g)))
    .map((g) => ({ group: g, state: stateOf(g, draft), health: groupHealth(g, stateOf(g, draft), board, lines) }))
    .sort((a, b) => b.group.requests - a.group.requests)
  const active = (g: BoardGroup) => g.requests > 0 || !!draft[g.id]
  const idleCount = lanes.filter((l) => !active(l.group)).length
  const awake = showIdle ? lanes : lanes.filter((l) => active(l.group))
  const bad = awake.filter((l) => l.health.warnings.length > 0 || l.health.risks.some(Boolean))
  const shown = onlyBad ? bad : awake

  const changes = board.groups
    .filter((g) => draft[g.id])
    .map((g) => ({ group: g, items: diffGroup(g, draft[g.id], lines) }))
  const targets = checkTargets(board, draft, lines)
  const focused = focus ? board.groups.find((g) => g.id === focus.group) : undefined

  const endDrag = () => { setDrag(null); setOver(null) }
  const startDrag = (event: DragEvent, next: Drag) => {
    setLanded(null)
    event.dataTransfer.effectAllowed = "copyMove"
    event.dataTransfer.setData("text/plain", next.line)
    setPicked(null)
    // 等浏览器拍好拖动影像再改界面，不然 Chrome 会立刻中断拖动
    setTimeout(() => setDrag(next), 0)
  }
  const hover = (group: number, index: number) => {
    if (over === null || over === "tray" || over.group !== group || over.index !== index) setOver({ group, index })
  }

  /** 新放进来的线路直接选好协议；看着不是同一类的放得进去，但要说一声。 */
  const put = (g: BoardGroup, key: string, index: number, from?: number) => {
    const { routes } = stateOf(g, draft)
    const line = lineOf(lines, key)
    const inside = routes.some((r) => r.line === key)
    if (inside && from !== g.id) {
      toast.info(`「${g.name}」里已经有这条线路了`)
      return
    }
    const route: BoardRoute = { line: key, protocol: bestProto(g, line, "auto", board.facts) }
    s.update(g, { routes: place(routes, route, index) })
    setLanded({ group: g.id, line: key })
    if (!inside && unlike(line, g)) toast.warning(`${lineLabel(line)} 看名字和「${g.name}」不是一类，应用前先看检查结果`)
  }
  const removeFrom = (g: BoardGroup, key: string) => s.update(g, { routes: stateOf(g, draft).routes.filter((r) => r.line !== key) })

  const mine = (r: BoardRoute) => lineOf(lines, r.line).pool === spot
  const spotted = spot ? board.groups.filter((g) => stateOf(g, draft).routes.some(mine)) : []
  const editSpotted = (change: (routes: BoardRoute[]) => BoardRoute[]) => {
    s.commit(spotted.reduce((d, g) => edit(d, g, { routes: change(stateOf(g, d).routes) }), draft))
    setSpot(null)
  }

  const fixProtocols = (list: CheckTarget[]) => {
    let next = draft
    for (const t of list) {
      const routes = stateOf(t.group, next).routes.map((r) =>
        r.line === t.route.line ? { ...r, protocol: bestProto(t.group, t.line, r.protocol, board.facts) } : r)
      next = edit(next, t.group, { routes })
    }
    s.commit(next)
    check(checkTargets(board, next, lines))
  }
  /** 同一条线路、同一种协议刚测过就不再花钱重测。 */
  const check = (list: CheckTarget[]) => {
    s.setChecked(true)
    void s.runChecks(list.filter((t) => !s.checks[targetKey(t)] || s.checks[targetKey(t)].tests.some((x) => x.status === "fail")))
  }

  const pickedLine = picked ? lineOf(lines, picked) : null
  const tabs = [{ id: "all" as const, label: "全部" }, ...KINDS.filter((k) => board.groups.some((g) => groupKind(g) === k)).map((k) => ({ id: k, label: KIND_LABEL[k] }))]

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <p className="text-sm text-muted-foreground">越靠左越先用，失败了才轮到下一条。改动要点「应用」才生效。</p>
        <div className="flex flex-wrap items-center gap-2">
          <div role="group" aria-label="按类型筛选" className="flex flex-wrap gap-0.5 rounded-lg bg-muted p-[3px]">
            {tabs.map((t) => (
              <button
                key={t.id}
                type="button"
                aria-pressed={kind === t.id}
                onClick={() => setKind(t.id)}
                className={cn("h-8 rounded-md px-3 text-sm", kind === t.id ? "bg-card font-medium shadow-xs" : "text-muted-foreground hover:text-foreground")}
              >
                {t.label}
              </button>
            ))}
          </div>
          <Button variant={onlyBad ? "default" : "outline"} aria-pressed={onlyBad} disabled={!onlyBad && bad.length === 0} onClick={() => setOnlyBad(!onlyBad)}>
            {onlyBad ? "看全部分组" : bad.length > 0 ? `${bad.length} 个分组有问题` : "没有发现问题"}
          </Button>
          {idleCount > 0 ? (
            <Button variant="outline" aria-pressed={showIdle} onClick={() => setShowIdle(!showIdle)}>
              {showIdle ? "只看有请求的" : `显示没请求的（${idleCount}）`}
            </Button>
          ) : null}
        </div>
      </div>

      {s.error ? <p role="alert" className="rounded-lg border border-amber-300 px-3 py-2 text-sm dark:border-amber-800">刷新失败，现在看到的是上一次的数据：{s.error}</p> : null}

      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-[14.5rem_minmax(0,1fr)_16rem] 2xl:grid-cols-[16rem_minmax(0,1fr)_18rem]">
        <UpstreamPool
          board={board}
          draft={draft}
          lines={lines}
          visible={(line) => kindMatches(line.kind) || (kind !== "all" && line.kind === "other")}
          spot={spot}
          onSpot={(name) => { setSpot(name); setPicked(null) }}
          picked={picked}
          onPick={(line) => { setPicked(line); setSpot(null) }}
          onDragStart={(e, line) => startDrag(e, { line })}
          onDragEnd={endDrag}
          removing={drag?.from != null}
          removeOver={over === "tray"}
          onRemoveOver={() => over !== "tray" && setOver("tray")}
          onRemoveDrop={() => {
            const g = board.groups.find((x) => x.id === drag?.from)
            if (g && drag) removeFrom(g, drag.line)
            endDrag()
          }}
        />

        <div className="min-w-0 space-y-2.5">
          {spot || pickedLine ? (
            <div className="sticky top-16 z-10 flex flex-wrap items-center justify-between gap-2 rounded-xl bg-foreground py-2.5 pr-2.5 pl-4 text-sm text-background">
              <span>{spot ? `${spot} 用在 ${spotted.length} 个分组` : `选一个分组，放入 ${lineLabel(pickedLine!)}`}</span>
              <span className="flex flex-wrap gap-2">
                {spot ? (
                  <>
                    <Button size="sm" variant="secondary" onClick={() => editSpotted((rows) => [...rows.filter((r) => !mine(r)), ...rows.filter(mine)])}>全部降到最后</Button>
                    <Button size="sm" variant="secondary" className="text-destructive" onClick={() => editSpotted((rows) => rows.filter((r) => !mine(r)))}>全部撤下</Button>
                  </>
                ) : null}
                <Button size="sm" variant="ghost" onClick={() => { setSpot(null); setPicked(null) }}>取消</Button>
              </span>
            </div>
          ) : null}
          {shown.map(({ group, state, health }) => (
            <GroupLane
              key={group.id}
              group={group}
              state={state}
              board={board}
              lines={lines}
              health={health}
              shops={s.shops[group.id] ?? []}
              changed={!!draft[group.id]}
              dim={!!(drag || picked) && unlike(lineOf(lines, (drag?.line ?? picked)!), group)}
              spot={spot}
              selected={focus?.group === group.id ? focus.line ?? null : null}
              settingsOpen={focus?.group === group.id && !focus.line}
              dragging={!!drag}
              dragged={drag?.from === group.id ? drag.line : null}
              landed={landed?.group === group.id ? landed.line : null}
              overIndex={over && over !== "tray" && over.group === group.id ? over.index : null}
              picking={!!picked && !state.routes.some((r) => r.line === picked)}
              onSelect={(line) => openFocus(line ? { group: group.id, line } : null)}
              onSettings={() => openFocus(focus?.group === group.id && !focus.line ? null : { group: group.id })}
              onOver={(index) => hover(group.id, index)}
              onDrop={(index) => { if (drag) put(group, drag.line, index, drag.from); endDrag() }}
              onDragStart={(e, route) => startDrag(e, { line: route.line, from: group.id })}
              onDragEnd={endDrag}
              onAdd={() => { if (picked) put(group, picked, state.routes.length); setPicked(null) }}
            />
          ))}
          {shown.length === 0 ? (
            <div className="rounded-xl border bg-card"><EmptyState compact icon={onlyBad ? CircleCheck : undefined} title={onlyBad ? "没有发现问题" : "这一类近 24 小时没有请求"} /></div>
          ) : null}
        </div>

        <aside aria-label="详情和改动" ref={panels} className="scroll-mt-20 space-y-3 lg:sticky lg:top-20 lg:max-h-[calc(100dvh-6rem)] lg:overflow-y-auto">
          {focused && focus?.line ? (
            <LinePanel
              group={focused}
              line={focus.line}
              board={board}
              draft={draft}
              lines={lines}
              check={s.checks[targetKey({ group: focused, route: stateOf(focused, draft).routes.find((r) => r.line === focus.line) ?? { line: "", protocol: "auto" } })]}
              onTest={(t) => void s.runChecks([t])}
              onProto={(protocol) => s.update(focused, { routes: stateOf(focused, draft).routes.map((r) => (r.line === focus.line ? { ...r, protocol } : r)) })}
              onMove={(to) => {
                const { routes } = stateOf(focused, draft)
                s.update(focused, { routes: place(routes, routes.find((r) => r.line === focus.line)!, to) })
              }}
              onRemove={() => { removeFrom(focused, focus.line!); setFocus(null) }}
              onClose={() => setFocus(null)}
            />
          ) : null}
          {focused && !focus?.line ? (
            <SettingsPanel
              group={focused}
              settings={stateOf(focused, draft).settings}
              onChange={(settings) => s.update(focused, { settings })}
              onClose={() => setFocus(null)}
            />
          ) : null}
          <ChangesPanel
            board={board}
            changes={changes}
            targets={targets}
            checks={s.checks}
            checked={s.checked}
            applying={s.applying}
            canUndo={s.canUndo}
            onUndo={s.undo}
            onDiscard={s.discard}
            onCheck={() => check(targets)}
            onFixProtocols={fixProtocols}
            onApply={() => void s.apply()}
          />
          <HistoryPanel
            history={board.history}
            onRewind={(id) => {
              const next = rewind(board, id)
              if (Object.keys(next).length === 0) toast.info("现在已经是那时候的样子")
              else s.commit(next)
            }}
          />
        </aside>
      </div>
      {changes.length > 0 ? (
        <div className="sticky bottom-3 z-10 flex items-center justify-between gap-3 rounded-xl bg-foreground py-2 pr-2 pl-4 text-sm text-background lg:hidden">
          <span>{changes.length} 个分组有改动未生效</span>
          <Button size="sm" variant="secondary" onClick={() => showPanels(true)}>去检查</Button>
        </div>
      ) : null}
      {dialog}
    </div>
  )
}

/** 名字认得出类型、又和组对不上，才算不是一类。 */
function unlike(line: LineInfo, g: BoardGroup): boolean {
  const mine = groupKind(g)
  return line.kind !== "other" && mine !== "other" && line.kind !== mine
}
