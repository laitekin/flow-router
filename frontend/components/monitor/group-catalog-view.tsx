"use client"

import { useMemo, useState } from "react"
import { ChevronDown, ChevronRight, Search } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { CatalogModel, GroupCatalog } from "@/lib/api-types"
import { cn } from "@/lib/utils"
import { SOFT, type SoftColor } from "@/lib/soft-tone"

/**
 * GroupCatalogView 展示「分组 → 分组倍率（价格）→ 分组下的模型」。
 * 快速导入预览与渠道「分组与模型」对话框共用。
 */

/** 平台用柔和彩色小标签区分。 */
const PLATFORM_COLOR: Record<string, SoftColor> = {
  anthropic: "orange",
  openai: "emerald",
  gemini: "sky",
  antigravity: "violet",
}

function PlatformTag({ platform }: { platform: string }) {
  const color = PLATFORM_COLOR[platform.toLowerCase()] ?? "slate"
  return (
    <span className={cn("inline-flex h-[18px] items-center rounded border px-1.5 text-[11px] font-medium", SOFT[color].badge)}>
      {platform}
    </span>
  )
}

export function formatUSD(v: number): string {
  if (!Number.isFinite(v)) return "—"
  if (v === 0) return "$0"
  const abs = Math.abs(v)
  const digits = abs >= 100 ? 0 : abs >= 1 ? 2 : abs >= 0.01 ? 4 : 6
  return `$${v.toFixed(digits).replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "")}`
}

export function formatRatio(v: number): string {
  if (!Number.isFinite(v)) return "—"
  return `×${Number(v.toFixed(4))}`
}

/** 模型在该分组下的实际价格文案（已乘分组倍率）。 */
export function modelPriceLabel(m: CatalogModel, ratio: number): string | null {
  const r = Number.isFinite(ratio) && ratio > 0 ? ratio : 1
  if (m.per_request != null && m.per_request > 0) return `${formatUSD(m.per_request * r)}/次`
  if (m.input_per_mtok != null || m.output_per_mtok != null) {
    const parts: string[] = []
    if (m.input_per_mtok != null) parts.push(`入 ${formatUSD(m.input_per_mtok * r)}`)
    if (m.output_per_mtok != null) parts.push(`出 ${formatUSD(m.output_per_mtok * r)}`)
    return `${parts.join(" · ")} /1M`
  }
  return null
}

/** 比较价格用的单值：按次价 or 输入价。 */
function modelSortPrice(m: CatalogModel, ratio: number): number {
  if (m.per_request != null && m.per_request > 0) return m.per_request * ratio
  if (m.input_per_mtok != null) return m.input_per_mtok * ratio
  return Number.POSITIVE_INFINITY
}

/** 倍率：最便宜一档绿色、贵于 1 倍的琥珀色，其余中性。 */
function RatioText({ ratio, min, max, className }: { ratio: number; min: number; max: number; className?: string }) {
  const cheapest = max > min && ratio === min
  const tone = cheapest ? SOFT.emerald.badge : ratio > 1 ? SOFT.amber.badge : "border-border bg-card text-foreground/80"
  return (
    <span
      className={cn(
        "inline-flex h-6 shrink-0 items-center justify-center gap-1 rounded-md border px-1.5 font-mono text-xs font-medium tabular-nums",
        tone,
        className,
      )}
      title="分组倍率：实际价 = 模型基础价 × 分组倍率"
    >
      {cheapest ? <span className="font-sans text-[11px] font-normal opacity-80">最低</span> : null}
      {formatRatio(ratio)}
    </span>
  )
}

interface GroupCatalogViewProps {
  groups: GroupCatalog[]
  className?: string
  /** 列表最大高度（超出滚动），默认 22rem */
  maxHeightClass?: string
  /** 传入后每个分组显示「建密钥」 */
  onCreateKey?: (group: GroupCatalog) => void
}

export function GroupCatalogView({ groups, className, maxHeightClass = "max-h-[22rem]", onCreateKey }: GroupCatalogViewProps) {
  const [query, setQuery] = useState("")
  const [expanded, setExpanded] = useState<Record<string, boolean>>({})

  const ratios = groups.map((g) => g.ratio).filter((r) => Number.isFinite(r))
  const minRatio = ratios.length ? Math.min(...ratios) : 1
  const maxRatio = ratios.length ? Math.max(...ratios) : 1
  const totalModels = useMemo(() => new Set(groups.flatMap((g) => g.models.map((m) => m.name))).size, [groups])
  const anyModelsKnown = groups.some((g) => g.models_known)

  const q = query.trim().toLowerCase()
  const hits = useMemo(() => {
    if (!q) return []
    const out: { group: GroupCatalog; model: CatalogModel; price: number }[] = []
    for (const g of groups) {
      for (const m of g.models) {
        if (m.name.toLowerCase().includes(q)) out.push({ group: g, model: m, price: modelSortPrice(m, g.ratio) })
      }
    }
    // 先按实际价，价格未知时按分组倍率
    return out.sort((a, b) => a.price - b.price || a.group.ratio - b.group.ratio || a.model.name.localeCompare(b.model.name))
  }, [groups, q])

  if (groups.length === 0) {
    return (
      <p className={cn("rounded-lg border border-dashed border-border px-3 py-6 text-center text-xs text-muted-foreground", className)}>
        该账号没有可用分组
      </p>
    )
  }

  const isOpen = (key: string) => expanded[key] ?? groups.length <= 2

  return (
    <div className={cn("space-y-2", className)}>
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-0 flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={anyModelsKnown ? "搜模型：看哪个分组有、实际多少钱" : "上游未公开分组模型清单"}
            disabled={!anyModelsKnown}
            className="h-8 pl-8 text-xs"
          />
        </div>
        <p className="shrink-0 text-xs text-muted-foreground tabular-nums">
          {groups.length} 个分组{anyModelsKnown ? ` · ${totalModels} 个模型` : ""}
        </p>
      </div>

      {q ? (
        <div className={cn("overflow-y-auto rounded-lg border border-border", maxHeightClass)}>
          {hits.length === 0 ? (
            <p className="px-3 py-6 text-center text-xs text-muted-foreground">没有分组提供「{query}」</p>
          ) : (
            <ul className="divide-y divide-border">
              {hits.map(({ group, model }, i) => {
                const price = modelPriceLabel(model, group.ratio)
                return (
                  <li key={`${group.name}-${model.name}`} className="flex items-center gap-2 px-3 py-2 text-xs">
                    <span
                      className={cn(
                        "w-9 shrink-0 text-center text-[11px] tabular-nums",
                        i === 0 ? cn("font-medium", SOFT.emerald.text) : "text-muted-foreground",
                      )}
                    >
                      {i === 0 ? "最便宜" : `#${i + 1}`}
                    </span>
                    <code className="min-w-0 flex-1 truncate font-mono" title={model.name}>{model.name}</code>
                    <span className="max-w-[9rem] shrink-0 truncate text-muted-foreground" title={group.name}>{group.name}</span>
                    <RatioText ratio={group.ratio} min={minRatio} max={maxRatio} className="min-w-12" />
                    <span className="w-[9.5rem] shrink-0 text-right font-mono text-xs tabular-nums text-foreground/80">{price ?? "—"}</span>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
      ) : (
        <div className={cn("overflow-y-auto rounded-lg border border-border", maxHeightClass)}>
          <ul className="divide-y divide-border">
            {groups.map((g) => {
              const key = `${g.id ?? ""}:${g.name}`
              const open = isOpen(key)
              return (
                <li key={key}>
                  <div className="flex items-center">
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 px-3 py-2.5 text-left transition-colors hover:bg-muted/40"
                    onClick={() => setExpanded((prev) => ({ ...prev, [key]: !open }))}
                    aria-expanded={open}
                  >
                    {open ? (
                      <ChevronDown className="size-3.5 shrink-0 text-muted-foreground/70" />
                    ) : (
                      <ChevronRight className="size-3.5 shrink-0 text-muted-foreground/70" />
                    )}
                    <div className="min-w-0 flex-1">
                      <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5">
                        <span className="truncate text-[13px] font-medium text-foreground">{g.name}</span>
                        {g.platform ? <PlatformTag platform={g.platform} /> : null}
                        {g.subscription_type === "subscription" ? (
                          <span className={cn("inline-flex h-[18px] items-center rounded border px-1.5 text-[11px] font-medium", SOFT.violet.badge)}>订阅</span>
                        ) : null}
                      </div>
                      {g.description ? (
                        <p className="truncate text-xs text-muted-foreground" title={g.description}>{g.description}</p>
                      ) : null}
                    </div>
                    <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                      {g.models_known ? `${g.models.length} 个模型` : "模型未公开"}
                    </span>
                    <RatioText ratio={g.ratio} min={minRatio} max={maxRatio} className="min-w-16" />
                  </button>
                    {onCreateKey ? (
                      <Button type="button" variant="ghost" size="sm" className="mr-2 h-7 px-2 text-xs text-muted-foreground" onClick={() => onCreateKey(g)}>
                        建密钥
                      </Button>
                    ) : null}
                  </div>
                  {open ? (
                    <div className="border-t border-border/60 bg-muted/20 px-3 pt-2 pb-2.5 pl-8">
                      {!g.models_known ? (
                        <p className="text-xs text-muted-foreground">
                          上游没有公开该分组的模型清单（Sub2API 需站点开启「可用渠道」）。保存后为该分组创建密钥，网关「从渠道同步」即可拉到模型。
                        </p>
                      ) : g.models.length === 0 ? (
                        <p className="text-xs text-muted-foreground">该分组下没有模型</p>
                      ) : (
                        <div className="flex flex-wrap gap-1">
                          {g.models.map((m) => {
                            const price = modelPriceLabel(m, g.ratio)
                            return (
                              <Tooltip key={m.name}>
                                <TooltipTrigger asChild>
                                  <span className="inline-flex h-6 max-w-full cursor-default items-center gap-1.5 rounded-md border border-border bg-card px-2 text-xs text-foreground/85">
                                    <span className="truncate font-mono">{m.name}</span>
                                    {price ? <span className="shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">{price.replace(" /1M", "")}</span> : null}
                                  </span>
                                </TooltipTrigger>
                                <TooltipContent side="top" className="text-xs">
                                  <div className="font-mono">{m.name}</div>
                                  <div>{price ? `${price}（已含 ${formatRatio(g.ratio)}）` : "上游未提供价格"}</div>
                                </TooltipContent>
                              </Tooltip>
                            )
                          })}
                        </div>
                      )}
                    </div>
                  ) : null}
                </li>
              )
            })}
          </ul>
        </div>
      )}
    </div>
  )
}
