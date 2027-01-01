"use client"

import { RowsSkeleton } from "@/components/load-boundary"
import { EmptyState } from "@/components/empty-state"
import { useEffect, useMemo, useState } from "react"
import { ArrowDownRight, ArrowUpRight } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { apiFetch } from "@/lib/api"
import type { RateChangeLog, RateChangeLogPage } from "@/lib/api-types"
import { formatRatio, ratioDelta, relativeTime } from "@/lib/format"
import { useChannels, useDashboardSummary } from "@/lib/queries"
import { cn } from "@/lib/utils"

const DIALOG_SIZE = 20

export function MultiplierChanges({ limit = 6 }: { limit?: number }) {
  const summary = useDashboardSummary()
  const channels = useChannels()
  const [detailOpen, setDetailOpen] = useState(false)
  const [page, setPage] = useState(1)
  const [feed, setFeed] = useState<RateChangeLog[]>([])
  const [feedMeta, setFeedMeta] = useState<{ total: number; pages: number }>({
    total: 0,
    pages: 1,
  })
  const [feedLoading, setFeedLoading] = useState(false)
  const [feedError, setFeedError] = useState<string | null>(null)

  const channelMap = useMemo(() => {
    const m = new Map<number, { name: string; type: string }>()
    for (const c of channels.data ?? []) m.set(c.id, { name: c.name, type: c.type })
    return m
  }, [channels.data])

  const items = summary.data?.recent_rate_changes ?? []

  function loadNextPage() {
    if (feedLoading || page >= feedMeta.pages) return
    setPage((prev) => prev + 1)
  }

  useEffect(() => {
    if (!detailOpen) return
    let cancelled = false
    setFeedLoading(true)
    setFeedError(null)
    apiFetch<RateChangeLogPage>(`/rate-changes?page=${page}&page_size=${DIALOG_SIZE}`)
      .then((res) => {
        if (cancelled) return
        const next = Array.isArray(res?.items) ? res.items : []
        setFeed((prev) => (page === 1 ? next : [...prev, ...next]))
        setFeedMeta({
          total: res?.total ?? 0,
          pages: Math.max(1, res?.pages ?? 1),
        })
      })
      .catch((e) => {
        if (cancelled) return
        const err = e as Error
        setFeedError(err.message || "加载倍率变动记录失败")
      })
      .finally(() => {
        if (!cancelled) setFeedLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [detailOpen, page])

  function openDetail() {
    setFeed([])
    setFeedMeta({ total: items.length, pages: 1 })
    setFeedError(null)
    setPage(1)
    setDetailOpen(true)
  }

  return (
    <>
      <Panel
        title="最近倍率变动"
        action={
          <Button size="sm" variant="ghost" className="-mr-2 h-7 px-2 text-xs text-muted-foreground" onClick={openDetail}>
            查看全部
          </Button>
        }
      >
        {items.length === 0 ? (
          summary.loading ? <RowsSkeleton rows={3} /> : <EmptyState compact title="倍率还没有变过">上游调整分组倍率后，会记在这里。</EmptyState>
        ) : (
          <ul className="divide-y divide-border">
            {items.slice(0, limit).map((item) => (
              <MultiplierChangeRow key={item.id} item={item} channelMap={channelMap} />
            ))}
          </ul>
        )}
      </Panel>

      <Dialog open={detailOpen} onOpenChange={setDetailOpen}>
        <DialogContent className="max-h-[85vh] overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{"最近倍率变动"}</DialogTitle>
          </DialogHeader>
          <div
            className="max-h-[60vh] overflow-y-auto rounded-md border border-border"
            onScroll={(e) => {
              const target = e.currentTarget
              if (target.scrollTop + target.clientHeight >= target.scrollHeight - 32) {
                loadNextPage()
              }
            }}
          >
            <ul className="divide-y divide-border">
              {feed.map((item) => (
                <MultiplierChangeRow key={item.id} item={item} channelMap={channelMap} />
              ))}
              {feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"加载中…"}</li>
              ) : null}
              {!feedLoading && feed.length === 0 ? (
                <li className="px-4 py-6 text-sm text-muted-foreground">{"暂无倍率变动记录"}</li>
              ) : null}
              {feedLoading && feed.length > 0 ? (
                <li className="px-4 py-3 text-xs text-muted-foreground">{"加载更多中…"}</li>
              ) : null}
            </ul>
          </div>
          {feedError ? <p className="text-sm text-danger">{feedError}</p> : null}
          <div className="flex items-center justify-between">
            <span className="text-xs text-muted-foreground">
              {feedMeta.total > 0 ? `已加载 ${feed.length} / ${feedMeta.total} 条` : ""}
            </span>
            <Button
              variant="outline"
              size="sm"
              disabled={feedLoading || page >= feedMeta.pages}
              onClick={loadNextPage}
            >
              {feedLoading && page > 1 ? "加载中…" : "查看更多"}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

export function MultiplierChangeRow({
  item,
  channelMap,
}: {
  item: RateChangeLog
  /** 不传则不显示渠道名（用于单渠道页面） */
  channelMap?: Map<number, { name: string; type: string }>
}) {
  const delta = ratioDelta(item.old_ratio, item.new_ratio)
  const isUp = delta.direction === "up"
  const Icon = isUp ? ArrowUpRight : ArrowDownRight

  return (
    <li className="flex items-center gap-4 px-5 py-3">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{item.model_name}</p>
        <p className="truncate text-xs text-muted-foreground">
          {channelMap ? `${channelMap.get(item.channel_id)?.name ?? `渠道 #${item.channel_id}`} · ` : ""}
          {relativeTime(item.changed_at)}
        </p>
      </div>
      <p className="shrink-0 text-sm tabular-nums">
        <span className="text-muted-foreground">{formatRatio(item.old_ratio)} → </span>
        <span className="font-medium">{formatRatio(item.new_ratio)}</span>
      </p>
      {/* 倍率上涨 = 成本变高，用红色；下降用绿色 */}
      <span className={cn("inline-flex w-18 shrink-0 items-center justify-end gap-0.5 text-sm font-medium tabular-nums", isUp ? "text-danger" : "text-success")}>
        <Icon className="size-3.5" />
        {delta.pct}
      </span>
    </li>
  )
}
