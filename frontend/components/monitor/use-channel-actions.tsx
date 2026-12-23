"use client"

import { useEffect, useRef, useState } from "react"
import { CheckCircle2, Loader2, XCircle } from "lucide-react"
import { toast } from "sonner"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { apiFetch } from "@/lib/api"
import type { Channel, ChannelRedeemResult } from "@/lib/api-types"
import { money } from "@/lib/format"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { syncAllChannelsStream, syncChannelStream, testLoginStream, type ProgressEvent } from "@/lib/sync-stream"
import { cn } from "@/lib/utils"

export interface ChannelSyncState {
  running: boolean
  events: ProgressEvent[]
  latest: ProgressEvent | null
  finalOk: boolean | null
  fading: boolean
}

function emptySyncState(): ChannelSyncState {
  return { running: false, events: [], latest: null, finalOk: null, fading: false }
}

interface BulkSyncState {
  running: boolean
  completed: number
  total: number
}

const stageLabel: Record<ProgressEvent["stage"], string> = {
  captcha: "打码",
  session: "会话",
  login: "登录",
  balance: "余额",
  cost: "消费",
  subscription: "订阅",
  rates: "倍率",
  done: "完成",
  error: "失败",
}

const stageOrder: Record<ProgressEvent["stage"], number> = {
  captcha: 1,
  session: 2,
  login: 3,
  balance: 4,
  cost: 5,
  subscription: 6,
  rates: 7,
  done: 9,
  error: 9,
}

/** 按 stage 去重，每个 stage 只留最后一条事件（"在做中→完成"会被覆盖成完成态）。 */
function deriveSteps(events: ProgressEvent[]): ProgressEvent[] {
  const byStage = new Map<ProgressEvent["stage"], ProgressEvent>()
  for (const ev of events) byStage.set(ev.stage, ev)
  return [...byStage.values()].sort((a, b) => stageOrder[a.stage] - stageOrder[b.stage])
}

export function SyncProgressStrip({ state }: { state?: ChannelSyncState }) {
  if (!state || (!state.running && state.latest == null)) return null
  const steps = deriveSteps(state.events)

  return (
    <div
      className={cn(
        "rounded-lg border border-border bg-muted/40 px-3 py-2.5",
        // 入场：上方滑入 + 淡入
        "animate-in fade-in slide-in-from-top-1 duration-300",
        // 出场：和 scheduleHide 里的 500ms 对齐
        "transition-all duration-500 ease-out",
        state.fading ? "-translate-y-0.5 opacity-0" : "opacity-100",
      )}
    >
      {steps.length === 0 ? (
        <div className="flex items-center gap-2 text-xs">
          <Loader2 className="size-3.5 shrink-0 animate-spin text-muted-foreground" />
          <span className="text-foreground/80">{"准备中…"}</span>
        </div>
      ) : (
        <ul className="space-y-1.5">
          {steps.map((ev) => {
            // 终止态：stage=done 或 error；显式 ok=true / false 也算
            const failed = ev.stage === "error" || ev.ok === false
            const succeeded = ev.stage === "done" || ev.ok === true
            const running = !failed && !succeeded
            const Icon = running ? Loader2 : failed ? XCircle : CheckCircle2
            const tone = running ? "text-muted-foreground" : failed ? "text-danger" : "text-success"
            return (
              <li
                key={ev.stage}
                className="flex items-start gap-2 text-xs animate-in fade-in duration-200"
              >
                <Icon
                  className={cn("size-3.5 shrink-0", tone, running && "animate-spin")}
                />
                <span className="w-9 shrink-0 text-xs text-muted-foreground">
                  {stageLabel[ev.stage]}
                </span>
                <div className="min-w-0 flex-1 overflow-x-auto">
                  <span
                    className={cn(
                      "block whitespace-pre-wrap",
                      failed ? "text-danger" : running ? "text-foreground/80" : "text-foreground",
                    )}
                  >
                    {ev.message}
                  </span>
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

export function redeemSummary(result: ChannelRedeemResult) {
  if (result.type === "subscription") {
    const group = result.group_name ? ` · ${result.group_name}` : ""
    const days = result.validity_days ? ` · ${result.validity_days} 天` : ""
    return `${result.message || "兑换成功"}${group}${days}`
  }
  if (result.type === "concurrency") {
    const extra = result.new_concurrency != null ? ` · 当前并发 ${result.new_concurrency}` : ""
    return `${result.message || "兑换成功"}${extra}`
  }
  const extra = result.new_balance != null ? ` · 当前余额 ${money(result.new_balance)}` : ""
  return `${result.message || "兑换成功"}${extra}`
}

/** 渠道列表（表格 / 卡片）与详情页共用的操作：同步、测试登录、启停、清空登录、删除。 */
export function useChannelActions() {
  const refresh = useTriggerRefresh()
  const { confirm, dialog } = useConfirm()
  const [busyAction, setBusyAction] = useState<string | null>(null)
  const [syncState, setSyncState] = useState<Record<number, ChannelSyncState>>({})
  const [bulkSync, setBulkSync] = useState<BulkSyncState>({ running: false, completed: 0, total: 0 })
  const syncing = bulkSync.running || Object.values(syncState).some((state) => state.running)

  // 成功后自动消失需要的两段定时器：先 5s 显示，再 500ms 过渡（与 strip 的 transition-opacity duration-500 对齐）。
  const hideTimers = useRef<Map<number, ReturnType<typeof setTimeout>>>(new Map())

  useEffect(() => {
    const timers = hideTimers.current
    return () => {
      timers.forEach((t) => clearTimeout(t))
      timers.clear()
    }
  }, [])

  function clearHideTimer(id: number) {
    const t = hideTimers.current.get(id)
    if (t != null) {
      clearTimeout(t)
      hideTimers.current.delete(id)
    }
  }

  function scheduleHide(id: number) {
    clearHideTimer(id)
    const t1 = setTimeout(() => {
      patchSync(id, (prev) => ({ ...prev, fading: true }))
      const t2 = setTimeout(() => {
        setSyncState((s) => {
          const { [id]: _gone, ...rest } = s
          void _gone
          return rest
        })
        hideTimers.current.delete(id)
      }, 500)
      hideTimers.current.set(id, t2)
    }, 5000)
    hideTimers.current.set(id, t1)
  }

  function patchSync(id: number, fn: (prev: ChannelSyncState) => ChannelSyncState) {
    setSyncState((s) => ({ ...s, [id]: fn(s[id] ?? emptySyncState()) }))
  }

  async function startStream(channel: Channel, action: "sync" | "test-login") {
    clearHideTimer(channel.id)
    patchSync(channel.id, () => ({
      running: true,
      events: [],
      latest: null,
      finalOk: null,
      fading: false,
    }))
    let sawError = false
    const stream = action === "sync" ? syncChannelStream : testLoginStream
    try {
      await stream(channel.id, {
        onEvent: (ev) => {
          if (ev.stage === "error" || ev.ok === false) sawError = true
          patchSync(channel.id, (prev) => ({
            ...prev,
            events: [...prev.events, ev],
            latest: ev,
          }))
        },
      })
      const ok = !sawError
      patchSync(channel.id, (prev) => ({
        ...prev,
        running: false,
        finalOk: ok,
      }))
      if (ok) scheduleHide(channel.id)
    } catch (e) {
      const err = e as Error
      const failureLabel = action === "sync" ? "同步失败" : "测试登录失败"
      patchSync(channel.id, (prev) => ({
        ...prev,
        running: false,
        finalOk: false,
        latest: {
          stage: "error",
          message: err.message || failureLabel,
          time: new Date().toISOString(),
        },
      }))
      // 失败保留，不调度自动隐藏
    } finally {
      refresh()
    }
  }

  async function startBulkSync(list: Channel[]) {
    if (list.length === 0) return

    for (const channel of list) {
      clearHideTimer(channel.id)
      patchSync(channel.id, () => ({
        running: true,
        events: [],
        latest: null,
        finalOk: null,
        fading: false,
      }))
    }

    setBulkSync({ running: true, completed: 0, total: list.length })
    try {
      await syncAllChannelsStream({
        onEvent: (ev) => {
          if (ev.channel_id != null) {
            patchSync(ev.channel_id, (prev) => ({
              ...prev,
              events: [...prev.events, ev],
              latest: ev,
              running: ev.stage !== "done" && ev.stage !== "error",
              finalOk: ev.stage === "done" ? true : ev.stage === "error" ? false : prev.finalOk,
              fading: false,
            }))
            if (ev.stage === "done") {
              scheduleHide(ev.channel_id)
            }
          }

          if (ev.index != null && ev.total != null) {
            setBulkSync((prev) => ({
              ...prev,
              completed: Math.max(prev.completed, ev.index ?? prev.completed),
              total: ev.total ?? prev.total,
            }))
          }

          if (ev.channel_id == null && (ev.stage === "done" || ev.stage === "error")) {
            if (ev.stage === "done") {
              toast.success(ev.message)
            } else {
              toast.error(ev.message)
            }
          }
        },
      })
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "批量同步失败")
    } finally {
      setSyncState((s) => {
        const next: Record<number, ChannelSyncState> = {}
        for (const [id, state] of Object.entries(s)) {
          next[Number(id)] = { ...state, running: false }
        }
        return next
      })
      setBulkSync((prev) => ({ ...prev, running: false }))
      refresh()
    }
  }

  async function withBusy(key: string, fn: () => Promise<unknown>) {
    setBusyAction(key)
    try {
      await fn()
      refresh()
    } catch (e) {
      const err = e as Error
      toast.error(err.message || "操作失败")
    } finally {
      setBusyAction(null)
    }
  }

  /** 逐个同步，避免同时打满上游的登录与打码接口 */
  async function syncMany(list: Channel[]) {
    for (const channel of list) await startStream(channel, "sync")
  }

  function setMonitor(list: Channel[], enabled: boolean) {
    const targets = list.filter((channel) => channel.monitor_enabled !== enabled)
    if (targets.length === 0) {
      toast.info(enabled ? "所选渠道都已在监控中" : "所选渠道都已暂停")
      return
    }
    void withBusy("monitor", async () => {
      const results = await Promise.allSettled(
        targets.map((channel) => apiFetch(`/channels/${channel.id}/${enabled ? "enable" : "disable"}`, { method: "POST" })),
      )
      const failed = results.filter((result) => result.status === "rejected").length
      const verb = enabled ? "恢复监控" : "暂停监控"
      if (failed > 0) toast.error(`${targets.length - failed} 个已${verb}，${failed} 个失败`)
      else toast.success(targets.length === 1 ? `「${targets[0].name}」已${verb}` : `${targets.length} 个渠道已${verb}`)
    })
  }

  async function clearLogin(channel: Channel) {
    const ok = await confirm({
      title: `清空 ${channel.name} 的登录信息？`,
      description: "将清空缓存会话；Token 模式还会清空已保存的 Access Token、Refresh Token 和 NewAPI Cookie。账号密码本身不会删除。",
      confirmLabel: "清空",
      destructive: true,
    })
    if (!ok) return
    await withBusy("clear-login", async () => {
      await apiFetch(`/channels/${channel.id}/clear-login-info`, { method: "POST" })
      toast.success("已清空登录信息")
    })
  }

  async function remove(channel: Channel, onDeleted?: () => void) {
    const ok = await confirm({
      title: `删除渠道 ${channel.name}？`,
      description: "删除后该渠道的余额历史、倍率快照与登录凭据都将一并清除，且无法恢复。",
      confirmLabel: "删除",
      destructive: true,
    })
    if (!ok) return
    await withBusy("delete", async () => {
      await apiFetch(`/channels/${channel.id}`, { method: "DELETE" })
      toast.success(`已删除「${channel.name}」`)
      onDeleted?.()
    })
  }

  return { syncState, syncing, bulkSync, busy: busyAction != null, startStream, startBulkSync, syncMany, setMonitor, clearLogin, remove, dialog }
}

export type ChannelActions = ReturnType<typeof useChannelActions>
