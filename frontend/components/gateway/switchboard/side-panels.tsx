import { ArrowLeft, ArrowRight, Check, Loader2, Minus, TriangleAlert, Undo2, X } from "lucide-react"
import type { ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"
import {
  bestProto, demandShare, groupKind, knownProblems, lineLabel, lineOf, pathOf, percentText, PROTO_LABEL, stateOf, successRate,
  targetKey, WIRES,
  type Board, type BoardGroup, type Change, type CheckTarget, type Draft, type HistoryRecord, type LineInfo, type LineTest, type Proto,
  type Settings, type Tone,
} from "./board"
import type { CheckState } from "./use-switchboard"

const TONE: Record<Tone, string> = { plain: "", good: SOFT.emerald.text, warn: SOFT.amber.text, bad: SOFT.rose.text }

function Panel({ title, action, children, label }: { title: ReactNode; action?: ReactNode; children: ReactNode; label?: string }) {
  return (
    <section aria-label={label} className="space-y-3 rounded-xl border bg-card p-4">
      <div className="flex min-h-8 items-center justify-between gap-2">
        <h2 className="min-w-0 text-[15px] font-semibold break-words">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}

function CloseButton({ label, onClick }: { label: string; onClick: () => void }) {
  return <Button variant="ghost" size="icon-sm" aria-label={label} onClick={onClick}><X className="size-4" /></Button>
}

const TEST_ICON = { ok: Check, warn: TriangleAlert, fail: X, skip: Minus }
const TEST_TONE = { ok: SOFT.emerald.text, warn: SOFT.amber.text, fail: SOFT.rose.text, skip: "text-muted-foreground" }

function Tests({ check }: { check?: CheckState }) {
  if (!check) return null
  if (check.running) {
    return <p className="flex items-center gap-1.5 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" />正在用真实请求测试…</p>
  }
  return <ul className="space-y-0.5">{check.tests.map((t) => <TestRow key={t.name} test={t} />)}</ul>
}

function TestRow({ test }: { test: LineTest }) {
  const Icon = TEST_ICON[test.status]
  return (
    <li className={cn("flex gap-1.5 text-xs leading-5", TEST_TONE[test.status])}>
      <Icon className="mt-[3px] size-3.5 shrink-0" />
      <span className="min-w-0 break-words">{test.name}{test.detail ? `：${test.detail}` : ""}</span>
    </li>
  )
}

interface LinePanelProps {
  group: BoardGroup
  line: string
  board: Board
  draft: Draft
  lines: Map<string, LineInfo>
  check?: CheckState
  onTest: (target: CheckTarget) => void
  onProto: (proto: Proto) => void
  onMove: (to: number) => void
  onRemove: () => void
  onClose: () => void
}

export function LinePanel({ group, line: key, board, draft, lines, check, onTest, onProto, onMove, onRemove, onClose }: LinePanelProps) {
  const { routes } = stateOf(group, draft)
  const at = routes.findIndex((r) => r.line === key)
  if (at < 0) return null
  const route = routes[at]
  const line = lineOf(lines, key)
  const others = board.groups.filter((g) => g.id !== group.id && stateOf(g, draft).routes.some((r) => r.line === key)).length
  const stat = route.id ? board.stats[route.id] : undefined
  const share = new Map(demandShare(group).map((d) => [d.wire, d.percent]))
  const better = bestProto(group, line, route.protocol, board.facts)
  const target: CheckTarget = { group, route, line, inbound: demandShare(group)[0].wire, model: group.models[0] ?? "" }
  const problems = knownProblems(target, board).filter((p) => !p.protocol)
  const last = routes.length - 1

  return (
    <Panel label="线路详情" title={line.upstream} action={<CloseButton label="关闭线路详情" onClick={onClose} />}>
      {line.name !== line.upstream ? <p className="-mt-3 text-[13px] break-words text-muted-foreground">{line.name}</p> : null}
      <p className="text-[13px] leading-5">
        {group.name} 的{at === 0 ? "主线路" : `备用 ${at}`}{others > 0 ? `，另有 ${others} 个分组也在用` : ""}
        <br />
        {successRate(stat) === null ? "近 24 小时没有用到" : `近 24 小时 ${stat!.total} 次，成功 ${stat!.ok} 次${stat!.first_token_ms ? `，首字 ${(stat!.first_token_ms / 1000).toFixed(1)} 秒` : ""}`}
      </p>
      {problems.map((p) => <p key={p.text} className={cn("text-[13px]", SOFT.rose.text)}>{p.text}</p>)}

      <div className="space-y-1">
        <label htmlFor="switchboard-protocol" className="text-[13px] font-medium">发给上游用的协议</label>
        <Select value={route.protocol} onValueChange={(v) => onProto(v as Proto)}>
          <SelectTrigger id="switchboard-protocol" className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="auto">自动（跟用户的协议）</SelectItem>
            <SelectItem value="openai_chat">OpenAI Chat</SelectItem>
            <SelectItem value="openai_responses">OpenAI Responses</SelectItem>
            <SelectItem value="anthropic">Anthropic Messages</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <ul className="space-y-2">
        {WIRES.map((wire) => {
          const path = pathOf(groupKind(group), line, route.protocol, wire, board.facts)
          const percent = share.get(wire)
          return (
            <li key={wire} className={cn("text-[13px]", percent == null && "opacity-60")}>
              <span className="flex justify-between gap-2">
                <span className="font-medium">{PROTO_LABEL[wire]} → {PROTO_LABEL[path.to]}</span>
                <span className="text-xs text-muted-foreground">{percent == null ? "没人用" : `占 ${percentText(percent)}`}</span>
              </span>
              <span className={cn("block text-xs", [SOFT.emerald.text, SOFT.amber.text, SOFT.amber.text, SOFT.rose.text][path.level])}>{path.text}</span>
            </li>
          )
        })}
      </ul>
      {better !== route.protocol ? <Button variant="outline" className="w-full" onClick={() => onProto(better)}>改成建议的 {PROTO_LABEL[better]}</Button> : null}

      <Tests check={check} />
      <Button variant="outline" className="w-full" disabled={check?.running} onClick={() => onTest(target)}>{check ? "再测一次" : "实测这条线路"}</Button>

      <div className="grid grid-cols-2 gap-2">
        <Button className="col-span-2" disabled={at === 0} onClick={() => onMove(0)}>设为主线路</Button>
        <Button variant="outline" disabled={at === 0} onClick={() => onMove(at - 1)}><ArrowLeft />前移</Button>
        <Button variant="outline" disabled={at === last} onClick={() => onMove(at + 2)}>后移<ArrowRight /></Button>
        <Button variant="outline" className={cn("col-span-2", SOFT.rose.text)} onClick={onRemove}>撤下</Button>
      </div>
    </Panel>
  )
}

const SETTINGS: { key: "failover" | "failover_on_4xx" | "balance_failover"; label: string; hint: string }[] = [
  { key: "failover", label: "失败自动切备用", hint: "报错或超时就换下一条" },
  { key: "failover_on_4xx", label: "遇到 4xx 也切", hint: "适合模型不全的上游，会多花一次请求" },
  { key: "balance_failover", label: "余额不足自动切", hint: "上游欠费时跳过它" },
]

export function SettingsPanel({ group, settings, onChange, onClose }: {
  group: BoardGroup; settings: Settings; onChange: (settings: Settings) => void; onClose: () => void
}) {
  const row = "flex min-h-11 cursor-pointer items-center justify-between gap-3"
  const text = (label: string, hint: string) => (
    <span className="min-w-0"><span className="block text-[13px] font-medium">{label}</span><span className="block text-xs text-muted-foreground">{hint}</span></span>
  )
  return (
    <Panel label="容错设置" title={`${group.name} 容错`} action={<CloseButton label="关闭容错设置" onClick={onClose} />}>
      {SETTINGS.map((s) => (
        <label key={s.key} className={row}>
          {text(s.label, s.hint)}
          <Switch aria-label={s.label} checked={settings[s.key]} onCheckedChange={(on) => onChange({ ...settings, [s.key]: on })} />
        </label>
      ))}
      <label className={row}>
        {text("先在同一条上重试", "保住缓存，但出错时会慢一点")}
        <Switch aria-label="先在同一条上重试" checked={settings.retry_count > 0} onCheckedChange={(on) => onChange({ ...settings, retry_count: on ? 1 : 0 })} />
      </label>
    </Panel>
  )
}

interface ChangesPanelProps {
  board: Board
  changes: { group: BoardGroup; items: Change[] }[]
  targets: CheckTarget[]
  checks: Record<string, CheckState>
  checked: boolean
  applying: boolean
  canUndo: boolean
  onUndo: () => void
  onDiscard: () => void
  onCheck: () => void
  onFixProtocols: (targets: CheckTarget[]) => void
  onApply: () => void
}

export function ChangesPanel(props: ChangesPanelProps) {
  const { board, changes, targets, checks, checked, applying } = props
  const count = changes.reduce((n, c) => n + c.items.length, 0)
  const rows = targets.map((t) => ({ target: t, problems: knownProblems(t, board), check: checks[targetKey(t)] }))
  const running = rows.filter((r) => !r.check || r.check.running).length
  const failures = rows.reduce((n, r) => n + r.problems.length + (r.check?.tests.filter((t) => t.status === "fail").length ?? 0), 0)
  // 没有线路的组不算「线路问题」，但同样会让请求全部失败
  const empty = changes.filter((c) => c.items.some((i) => i.tone === "bad" && i.text.startsWith("没有线路"))).length
  const bad = failures + empty
  const fixable = rows.filter((r) => r.problems.some((p) => p.protocol)
    && bestProto(r.target.group, r.target.line, r.target.route.protocol, board.facts) !== r.target.route.protocol)

  return (
    <Panel
      label="改动"
      title={count > 0 ? `${count} 处改动未生效` : "改动"}
      action={props.canUndo ? <Button variant="secondary" size="sm" onClick={props.onUndo}><Undo2 />撤销一步</Button> : null}
    >
      {count === 0 ? (
        <p className="text-[13px] leading-5 text-muted-foreground">拖动线路后，这里会列出具体改了什么。检查并应用后才会生效。</p>
      ) : (
        <>
          <ul className="space-y-2.5 text-[13px] leading-5">
            {changes.map(({ group, items }) => (
              <li key={group.id}>
                <span className="font-semibold">{group.name}</span>
                {items.map((i) => <span key={i.text} className={cn("block break-words", TONE[i.tone])}>{i.text}</span>)}
              </li>
            ))}
          </ul>
          {checked ? (
            <div className="space-y-2.5 border-t pt-3" aria-live="polite">
              <h3 className="text-[13px] font-semibold">
                {rows.length === 0 ? "没有新线路要检查" : running > 0 ? `正在实测 ${rows.length - running}/${rows.length}` : bad > 0 ? `检查出 ${bad} 个问题` : "检查通过"}
              </h3>
              {rows.map(({ target, problems, check }) => (
                <div key={targetKey(target)} className="space-y-0.5">
                  <p className="text-[13px] font-medium break-words">{target.group.name} · {lineLabel(target.line)}</p>
                  {problems.map((p) => <TestRowPlain key={p.text} text={p.text} />)}
                  <Tests check={check} />
                </div>
              ))}
              {fixable.length > 0 ? <Button variant="outline" className="w-full" onClick={() => props.onFixProtocols(fixable.map((r) => r.target))}>协议问题一键改好</Button> : null}
            </div>
          ) : null}
          <div className="space-y-2">
            <Button
              size="lg"
              className="w-full"
              variant={checked && running === 0 && bad > 0 ? "destructive" : "default"}
              disabled={applying || (checked && running > 0)}
              onClick={checked ? props.onApply : props.onCheck}
            >
              {applying ? "正在应用…" : !checked ? "检查这些改动" : running > 0 ? "正在实测…" : bad > 0 ? "有问题，仍然应用" : "应用"}
            </Button>
            <Button variant="outline" className="w-full" disabled={applying} onClick={props.onDiscard}>全部放弃</Button>
          </div>
        </>
      )}
    </Panel>
  )
}

function TestRowPlain({ text }: { text: string }) {
  return <p className={cn("flex gap-1.5 text-xs leading-5", SOFT.rose.text)}><X className="mt-[3px] size-3.5 shrink-0" /><span className="min-w-0 break-words">{text}</span></p>
}

export function HistoryPanel({ history, onRewind }: { history: HistoryRecord[]; onRewind: (id: number) => void }) {
  if (history.length === 0) return null
  return (
    <Panel label="历史" title="历史">
      <ul className="space-y-2">
        {history.map((h) => (
          <li key={h.id} className="flex items-center justify-between gap-2 text-[13px]">
            <span className="min-w-0">
              <span className="block">{new Date(h.created_at).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" })}</span>
              <span className="block truncate text-xs text-muted-foreground" title={h.groups.map((g) => g.name).join("、")}>{h.groups.map((g) => g.name).join("、")}</span>
            </span>
            <Button variant="secondary" size="sm" onClick={() => onRewind(h.id)}>退回到这之前</Button>
          </li>
        ))}
      </ul>
    </Panel>
  )
}

