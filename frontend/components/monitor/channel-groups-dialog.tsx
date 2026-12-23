"use client"

import { useEffect, useMemo, useRef, useState } from "react"
import { ArrowRightLeft, ChevronDown, Layers, Loader2, Plus, Search } from "lucide-react"
import {
  Surface,
  SurfaceContent,
  SurfaceDescription,
  SurfaceHeader,
  SurfaceTitle,
} from "@/components/ui/surface"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { Channel, RateSnapshot } from "@/lib/api-types"
import { apiFetch } from "@/lib/api"
import { channelTypeLabel, formatRatio, relativeTime } from "@/lib/format"
import { SOFT } from "@/lib/soft-tone"
import { cn } from "@/lib/utils"

/**
 * 「分组」：所有渠道的上游分组与倍率。
 *  - 按渠道：每个渠道一张卡，组内按倍率从低到高
 *  - 比价：跨渠道按倍率排成一列，倍率条直观对比
 * 每行直接给「建密钥 / 迁入」操作，不再藏在图标菜单里。
 */

interface Row {
  key: string
  channel: Channel
  rate: RateSnapshot
}

type View = "channel" | "compare"
type TypeFilter = "all" | "sub2api" | "newapi"

/** 倍率配色：便宜绿、偏贵琥珀、很贵玫红，其余中性（与卡片内倍率 chip 同一套阈值）。 */
function ratioBadge(r: number) {
  if (r > 2) return "border-transparent bg-danger/8 text-danger"
  if (r > 1.2) return "border-transparent bg-warning/10 text-warning"
  return "border-transparent bg-muted text-foreground"
}

function ratioBar(r: number) {
  if (r > 2) return "bg-danger/70"
  if (r > 1.2) return "bg-warning/70"
  return "bg-brand/60"
}

function TypeTag({ type }: { type: Channel["type"] }) {
  return (
    <span
      className={cn(
        "inline-flex h-[18px] shrink-0 items-center rounded border px-1.5 text-[11px] font-medium",
        type === "newapi" ? "border-border bg-muted text-muted-foreground" : "border-border bg-muted text-muted-foreground",
      )}
    >
      {channelTypeLabel(type)}
    </span>
  )
}

interface ChannelGroupsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channels: Channel[]
  onAPIKeyAction: (channel: Channel, rate: RateSnapshot, type: "create" | "migrate") => void
  /** 打开某渠道的「分组与模型」 */
  onOpenCatalog?: (channel: Channel) => void
  nestedDialogOpen?: boolean
  /** 平铺在页面里而不是弹窗；open 应恒为 true */
  embedded?: boolean
}

export function ChannelGroupsDialog({
  open,
  onOpenChange,
  channels,
  onAPIKeyAction,
  onOpenCatalog,
  nestedDialogOpen = false,
  embedded,
}: ChannelGroupsDialogProps) {
  const [query, setQuery] = useState("")
  const [view, setView] = useState<View>(embedded ? "compare" : "channel")
  const [typeFilter, setTypeFilter] = useState<TypeFilter>("all")
  const [rows, setRows] = useState<Row[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [collapsed, setCollapsed] = useState<Record<number, boolean>>({})

  // 只有第一次加载才显示占位；后台刷新时保留现有列表，避免整页闪烁
  const hasRows = useRef(false)
  useEffect(() => {
    if (!open) return
    let cancelled = false
    setLoading(!hasRows.current)
    setError(null)
    Promise.all(
      channels.map(async (channel) => {
        const rates = await apiFetch<RateSnapshot[]>(
          `/channels/${channel.id}/rates${channel.only_created_key_groups_enabled ? "?only_with_keys=1" : ""}`,
        )
        return { channel, rates }
      }),
    )
      .then((result) => {
        if (cancelled) return
        hasRows.current = true
        setRows(
          result.flatMap(({ channel, rates }) =>
            rates.map((rate) => ({ key: `${channel.id}-${rate.id}`, channel, rate })),
          ),
        )
      })
      .catch((e: Error) => {
        if (!cancelled) setError(e.message || "加载分组失败")
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, channels])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return rows.filter(({ channel, rate }) => {
      if (typeFilter !== "all" && channel.type !== typeFilter) return false
      if (!q) return true
      return [channel.name, rate.model_name, rate.description ?? "", formatRatio(rate.ratio)].some((v) =>
        v.toLowerCase().includes(q),
      )
    })
  }, [rows, query, typeFilter])

  const byChannel = useMemo(() => {
    const map = new Map<number, { channel: Channel; rows: Row[] }>()
    for (const r of filtered) {
      const entry = map.get(r.channel.id) ?? { channel: r.channel, rows: [] }
      entry.rows.push(r)
      map.set(r.channel.id, entry)
    }
    return [...map.values()]
      .map((e) => ({ ...e, rows: e.rows.sort((a, b) => a.rate.ratio - b.rate.ratio) }))
      .sort((a, b) => a.channel.name.localeCompare(b.channel.name, "zh-CN"))
  }, [filtered])

  const compare = useMemo(() => [...filtered].sort((a, b) => a.rate.ratio - b.rate.ratio), [filtered])
  const maxRatio = Math.max(1, ...filtered.map((r) => r.rate.ratio))
  const channelCount = new Set(rows.map((r) => r.channel.id)).size
  const minAll = rows.length ? Math.min(...rows.map((r) => r.rate.ratio)) : 0

  const typeCounts = useMemo(() => {
    const c = { all: rows.length, sub2api: 0, newapi: 0 }
    for (const r of rows) c[r.channel.type as "sub2api" | "newapi"]++
    return c
  }, [rows])

  function renderActions(row: Row) {
    return (
      <div className={cn("flex shrink-0 items-center gap-0.5", !embedded && "transition-opacity sm:opacity-0 sm:group-hover:opacity-100 sm:group-focus-within:opacity-100")}>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
          onClick={() => onAPIKeyAction(row.channel, row.rate, "create")}
          title="在此分组新建 API Key"
        >
          <Plus className="size-3" />
          <span className="max-sm:sr-only">建密钥</span>
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
          onClick={() => onAPIKeyAction(row.channel, row.rate, "migrate")}
          title="把现有 API Key 移到此分组"
        >
          <ArrowRightLeft className="size-3" />
          <span className="max-sm:sr-only">迁入</span>
        </Button>
      </div>
    )
  }

  return (
    <Surface embedded={embedded} open={open} onOpenChange={onOpenChange}>
      <SurfaceContent
        className="grid-cols-1 sm:max-w-3xl [&>*]:min-w-0"
        onInteractOutside={(event) => {
          if (nestedDialogOpen) event.preventDefault()
        }}
        onEscapeKeyDown={(event) => {
          if (nestedDialogOpen) event.preventDefault()
        }}
      >
        <SurfaceHeader>
          <SurfaceTitle className="flex items-center gap-2 text-base">
            <span className={cn("flex size-6 items-center justify-center rounded-md border", "border-border bg-muted text-muted-foreground")}>
              <Layers className="size-3.5" />
            </span>
            分组与倍率
          </SurfaceTitle>
          <SurfaceDescription className="text-xs">
            {loading
              ? "正在读取全部渠道分组…"
              : `${channelCount} 个渠道 · ${rows.length} 个分组${rows.length ? ` · 最低 ${formatRatio(minAll)}` : ""}`}
          </SurfaceDescription>
        </SurfaceHeader>

        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <div className="relative min-w-0 flex-1 sm:max-w-sm">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜渠道、分组、描述或倍率" className="h-9 bg-card pl-8" />
          </div>
          <div className="inline-flex shrink-0 rounded-lg bg-muted p-0.5" role="tablist" aria-label="视图">
            {(
              [
                ["channel", "按渠道"],
                ["compare", "比价"],
              ] as const
            ).map(([key, label]) => (
              <button
                key={key}
                type="button"
                role="tab"
                aria-selected={view === key}
                onClick={() => setView(key)}
                className={cn(
                  "rounded-md px-3 py-1 text-xs font-medium transition-colors",
                  view === key ? "bg-card text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
                )}
              >
                {label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {(
            [
              ["all", "全部"],
              ["sub2api", "Sub2API"],
              ["newapi", "NewAPI"],
            ] as const
          ).map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setTypeFilter(key)}
              className={cn(
                "inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs transition-colors",
                typeFilter === key
                  ? key === "newapi"
                    ? "border-border bg-muted text-muted-foreground"
                    : key === "sub2api"
                      ? "border-border bg-muted text-muted-foreground"
                      : "border-foreground/20 bg-muted text-foreground"
                  : "border-border text-muted-foreground hover:text-foreground",
              )}
            >
              {label}
              <span className="tabular-nums opacity-70">{typeCounts[key]}</span>
            </button>
          ))}
        </div>

        <div className={embedded ? "min-h-48" : "max-h-[58vh] min-h-48 overflow-y-auto pr-0.5"}>
          {loading ? (
            <p className="py-16 text-center text-xs text-muted-foreground">
              <Loader2 className="mr-1.5 inline size-3.5 animate-spin" />
              加载中…
            </p>
          ) : error ? (
            <p className={cn("rounded-lg border px-3 py-3 text-xs", SOFT.rose.badge)}>{error}</p>
          ) : filtered.length === 0 ? (
            <p className="rounded-lg border border-dashed border-border py-16 text-center text-xs text-muted-foreground">
              {rows.length === 0 ? "暂无分组数据，先同步渠道" : "没有匹配的分组"}
            </p>
          ) : view === "channel" ? (
            <div className="space-y-2.5">
              {byChannel.map(({ channel, rows: list }) => {
                const isCollapsed = collapsed[channel.id]
                const lowest = list[0]?.rate.ratio
                return (
                  <section key={channel.id} className="overflow-hidden rounded-xl border border-border bg-card shadow-card">
                    <header className="flex items-center gap-2 px-5 py-3">
                      <button
                        type="button"
                        className="flex min-w-0 flex-1 items-center gap-2 text-left"
                        onClick={() => setCollapsed((p) => ({ ...p, [channel.id]: !isCollapsed }))}
                        aria-expanded={!isCollapsed}
                      >
                        <ChevronDown className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform", isCollapsed && "-rotate-90")} />
                        <span className="truncate text-sm font-medium">{channel.name}</span>
                        <TypeTag type={channel.type} />
                        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{list.length} 个分组</span>
                      </button>
                      {lowest != null ? (
                        <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">
                          最低 <span className="font-mono text-foreground/80">{formatRatio(lowest)}</span>
                        </span>
                      ) : null}
                      {onOpenCatalog ? (
                        <Button type="button" variant="ghost" size="sm" className="h-7 shrink-0 px-2 text-xs" onClick={() => onOpenCatalog(channel)}>
                          模型与价格
                        </Button>
                      ) : null}
                    </header>
                    {!isCollapsed ? (
                      <ul className="border-t border-border/70">
                        {list.map((row) => (
                          <li key={row.key} className="group flex items-center gap-3 px-5 py-3 transition-colors hover:bg-muted/30">
                            <span
                              className={cn(
                                "inline-flex h-6 min-w-14 shrink-0 items-center justify-center rounded-md border px-1.5 font-mono text-xs font-medium tabular-nums",
                                ratioBadge(row.rate.ratio),
                              )}
                            >
                              {formatRatio(row.rate.ratio)}
                            </span>
                            <div className="min-w-0 flex-1">
                              <p className="truncate text-sm font-medium text-foreground">{row.rate.model_name}</p>
                              {row.rate.description ? (
                                <p className="truncate text-xs text-muted-foreground" title={row.rate.description}>
                                  {row.rate.description}
                                </p>
                              ) : null}
                            </div>
                            <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">{relativeTime(row.rate.last_seen_at)}</span>
                            {renderActions(row)}
                          </li>
                        ))}
                      </ul>
                    ) : null}
                  </section>
                )
              })}
            </div>
          ) : (
            <ul className="overflow-hidden rounded-xl border border-border bg-card shadow-card">
              {compare.map((row, i) => (
                <li key={row.key} className="group flex items-center gap-3 border-b border-border/70 px-5 py-3 last:border-b-0 transition-colors hover:bg-muted/30">
                  <span className={cn("w-6 shrink-0 text-right font-mono text-xs tabular-nums", i === 0 ? SOFT.emerald.text : "text-muted-foreground")}>
                    {i + 1}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className="truncate text-sm font-medium text-foreground">{row.rate.model_name}</span>
                      <span className="max-sm:hidden"><TypeTag type={row.channel.type} /></span>
                    </div>
                    <p className="truncate text-xs text-muted-foreground">{row.channel.name}{row.rate.description ? ` · ${row.rate.description}` : ""}</p>
                  </div>
                  <div className="hidden w-48 shrink-0 lg:block" aria-hidden>
                    <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                      <div className={cn("h-full rounded-full", ratioBar(row.rate.ratio))} style={{ width: `${Math.max(4, (row.rate.ratio / maxRatio) * 100)}%` }} />
                    </div>
                  </div>
                  <span
                    className={cn(
                      "inline-flex h-6 min-w-14 shrink-0 items-center justify-center rounded-md border px-1.5 font-mono text-xs font-medium tabular-nums",
                      ratioBadge(row.rate.ratio),
                    )}
                  >
                    {formatRatio(row.rate.ratio)}
                  </span>
                  {renderActions(row)}
                </li>
              ))}
            </ul>
          )}
        </div>
      </SurfaceContent>
    </Surface>
  )
}
