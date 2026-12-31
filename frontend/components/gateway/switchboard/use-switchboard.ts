import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { apiFetch, type ApiError } from "@/lib/api"
import { useRefreshTick } from "@/lib/refresh-context"
import {
  edit, lineIndex, rebase, stateOf, targetKey,
  type Board, type BoardGroup, type CheckTarget, type Draft, type GroupState, type LineFact, type LineTest,
} from "./board"

export interface CheckState { running: boolean; tests: LineTest[] }
interface CheckResult { upstream: string; tests: LineTest[]; fact?: LineFact }
export interface Sub2APIGroup { group_id: number; name: string; rate_multiplier: number; active: boolean }

const MAX_UNDO = 50
const CHECKS_AT_ONCE = 3

const errorText = (e: unknown) => (e instanceof Error ? e.message : "请求失败")

async function requestCheck(t: CheckTarget): Promise<CheckResult> {
  if (!t.model) {
    return { upstream: "", tests: [{ name: "实测", status: "skip", detail: "这个组近 7 天没有成功的请求，没有模型可以拿来测" }] }
  }
  try {
    return await apiFetch<CheckResult>("/gateway/switchboard/check", {
      method: "POST",
      body: JSON.stringify({ group_id: t.group.id, line: t.route.line, protocol: t.route.protocol, inbound: t.inbound, model: t.model }),
    })
  } catch (e) {
    return { upstream: "", tests: [{ name: "实测", status: "fail", detail: errorText(e) }] }
  }
}

export function useSwitchboard() {
  const tick = useRefreshTick()
  const [board, setBoard] = useState<Board | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [draft, setDraft] = useState<Draft>({})
  const [past, setPast] = useState<Draft[]>([])
  const [checks, setChecks] = useState<Record<string, CheckState>>({})
  const [checked, setChecked] = useState(false)
  const [applying, setApplying] = useState(false)
  const [shops, setShops] = useState<Record<string, Sub2APIGroup[]>>({})
  const live = useRef({ board, draft })
  live.current = { board, draft }

  const load = useCallback(async () => {
    try {
      const next = await apiFetch<Board>("/gateway/switchboard")
      const { board: before, draft: mine } = live.current
      if (before && Object.keys(mine).length > 0) {
        const { draft: kept, lost } = rebase(mine, before, next)
        setDraft(kept)
        // 撤销记录是对着旧数据的，组变了就不能再用
        if (lost.length > 0) {
          setPast([])
          setChecked(false)
          toast.warning(`${lost.join("、")} 刚被别处改过，你在这几个组的改动已作废，请重新调整`)
        }
      }
      setBoard(next)
      setError(null)
    } catch (e) {
      setError(errorText(e))
    }
  }, [])

  useEffect(() => { void load() }, [load, tick])
  useEffect(() => {
    // 没连 sub2api 或它暂时连不上，只是少显示售价
    apiFetch<Record<string, Sub2APIGroup[]>>("/gateway/switchboard/sub2api").then(setShops).catch(() => {})
  }, [tick])

  const lines = useMemo(() => (board ? lineIndex(board) : new Map()), [board])

  /** 所有改动都走这里：记一步撤销，并让之前的检查作废。 */
  const commit = useCallback((next: Draft) => {
    const { draft: now } = live.current
    if (next === now) return
    setPast((p) => [...p, now].slice(-MAX_UNDO))
    setDraft(next)
    setChecked(false)
  }, [])

  const update = useCallback((g: BoardGroup, next: Partial<GroupState>) => commit(edit(live.current.draft, g, next)), [commit])

  const undo = () => {
    const last = past.at(-1)
    if (!last) return
    setDraft(last)
    setPast(past.slice(0, -1))
    setChecked(false)
  }

  const discard = () => {
    setDraft({})
    setPast([])
    setChecked(false)
  }

  const runChecks = async (targets: CheckTarget[]) => {
    const queue = targets.filter((t) => !checks[targetKey(t)]?.running)
    // 先算好再交给 setChecks：它晚一点才执行，那时队列已经被取走了
    const started = Object.fromEntries(queue.map((t) => [targetKey(t), { running: true, tests: [] }]))
    setChecks((c) => ({ ...c, ...started }))
    const work = async () => {
      for (let t = queue.shift(); t; t = queue.shift()) {
        const key = targetKey(t)
        const result = await requestCheck(t)
        setChecks((c) => ({ ...c, [key]: { running: false, tests: result.tests } }))
        const fact = result.fact
        if (fact) {
          setBoard((b) => b && { ...b, facts: [...b.facts.filter((f) => f.line !== fact.line || f.protocol !== fact.protocol), fact] })
        }
      }
    }
    await Promise.all(Array.from({ length: CHECKS_AT_ONCE }, work))
  }

  const apply = async () => {
    if (!board) return
    setApplying(true)
    try {
      const groups = board.groups.filter((g) => draft[g.id]).map((g) => ({ id: g.id, version: g.version, ...stateOf(g, draft) }))
      await apiFetch("/gateway/switchboard/apply", { method: "POST", body: JSON.stringify({ groups }) })
      live.current = { ...live.current, draft: {} }
      discard()
      toast.success("已应用，新请求马上按新的顺序走")
      await load()
    } catch (e) {
      if ((e as ApiError).status === 409) await load()
      else toast.error(errorText(e))
    } finally {
      setApplying(false)
    }
  }

  return {
    board, error, load, draft, lines, shops, checks, checked, applying, canUndo: past.length > 0,
    commit, update, undo, discard, runChecks, setChecked, apply,
  }
}

export type SwitchboardState = ReturnType<typeof useSwitchboard>
