import { useBusy } from "@/lib/activity"
import { EmptyState } from "@/components/empty-state"
import { Fragment, useEffect, useState } from "react"
import { ChevronDown, CircleCheck, Settings2, TriangleAlert } from "lucide-react"
import { LoadingPanel } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { HiddenColumns, HideableHead, useColumnVisibility } from "@/components/ui/column-visibility"
import { DateRangePicker } from "@/components/ui/date-range-picker"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import type { Sub2APIProfit } from "@/lib/api-types"
import { DATE_PRESETS, presetRange, type DatePreset, type DateRange } from "@/lib/date-range"
import { formatTokens, money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { CostDialog } from "./cost-dialog"
import { PROFIT_COLUMNS, type ProfitRow } from "./profit-columns"
import { hitRate, isLosing, lostMoney, marginOf, percent, profitOf, tokensOf, yuan } from "./profit-utils"
import { Chip, errorText } from "./shared"

/** 和后端 maxProfitDays 一致 */
const MAX_DAYS = 92

export function ProfitTab() {
  const [preset, setPreset] = useState<DatePreset | null>("7d")
  const [range, setRange] = useState<DateRange>(() => presetRange("7d"))
  const columns = useColumnVisibility("sub2api-profit-columns-v1", PROFIT_COLUMNS)
  const [profit, setProfit] = useState<Sub2APIProfit | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [attempt, setAttempt] = useState(0)
  const [losingOnly, setLosingOnly] = useState(false)
  const [open, setOpen] = useState<number | null>(null)
  const [editing, setEditing] = useState(false)

  useBusy(loading)
  useEffect(() => {
    let stale = false
    setLoading(true)
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    apiFetch<Sub2APIProfit>(`/sub2api/profit?${new URLSearchParams({ ...range, tz })}`)
      .then((p) => { if (!stale) { setProfit(p); setError(null) } })
      .catch((e) => !stale && setError(errorText(e)))
      .finally(() => !stale && setLoading(false))
    return () => { stale = true }
  }, [range, attempt])

  const periods = (
    <>
      {DATE_PRESETS.map((p) => <Chip key={p.id} active={preset === p.id} onClick={() => { setPreset(p.id); setRange(presetRange(p.id)) }}>{p.label}</Chip>)}
      <DateRangePicker value={range} active={preset == null} maxDays={MAX_DAYS} onChange={(next) => { setPreset(null); setRange(next) }} />
    </>
  )
  const settings = editing ? <CostDialog onClose={() => setEditing(false)} onSaved={() => { setEditing(false); setAttempt((n) => n + 1) }} /> : null
  if (!profit) {
    if (!error) return <LoadingPanel label="正在汇总收入和成本…" />
    return (
      <Panel className="flex flex-col items-center gap-3 py-12 text-center">
        <p role="alert" className="text-sm text-danger">算不出利润：{error}</p>
        <Button size="sm" variant="outline" onClick={() => setAttempt(attempt + 1)}>重试</Button>
        <div className="flex flex-wrap justify-center gap-1.5">{periods}</div>
      </Panel>
    )
  }

  const { total } = profit
  const margin = marginOf(total)
  const rows = profit.groups
    .map((group) => ({ group, models: losingOnly ? group.models.filter(isLosing) : group.models }))
    .filter(({ group, models }) => !losingOnly || models.length > 0 || lostMoney(group))
  const shown = PROFIT_COLUMNS.filter((c) => columns.visible[c.id])
  const losing = profit.groups.reduce((n, g) => n + g.models.filter(isLosing).length, 0)

  return (
    <div className={cn("space-y-4 transition-opacity", loading && "opacity-60")} aria-busy={loading}>
      <div className="flex flex-wrap items-center gap-1.5">
        {periods}
        <Button size="sm" variant="outline" className="ml-auto" onClick={() => setEditing(true)}><Settings2 className="size-4" />成本来源</Button>
      </div>

      {error ? (
        <p role="alert" className="flex flex-wrap items-center gap-3 rounded-lg border border-danger/40 px-4 py-2 text-sm text-danger">
          这段时间没有算出来，下面还是之前的数据：{error}
          <Button size="sm" variant="outline" onClick={() => setAttempt(attempt + 1)}>重试</Button>
        </p>
      ) : null}

      <Panel>
        <dl className="grid grid-cols-3 divide-x divide-border">
          <Figure label="收入" value={yuan(total.revenue)} />
          <Figure label="上游成本" value={yuan(total.cost)} note={total.guessed >= 0.005 ? `其中 ${yuan(total.guessed)} 是估算` : undefined} />
          <Figure label="利润" value={yuan(profitOf(total))} note={margin == null ? undefined : `毛利率 ${percent(margin)}`} bad={lostMoney(total)} />
        </dl>
        <dl className="grid grid-cols-2 gap-x-5 gap-y-2 border-t border-border px-3 py-3 text-sm sm:grid-cols-4 sm:px-5">
          <Detail label="调用" value={total.requests.toLocaleString()} note={total.requests > 0 && margin != null ? `每千次利润 ${yuan((profitOf(total) / total.requests) * 1000)}` : undefined} />
          <Detail label="Token" value={formatTokens(tokensOf(total))} note={`输入 ${formatTokens(total.input_tokens)} · 输出 ${formatTokens(total.output_tokens)}`} />
          <Detail label="缓存命中" value={hitRate(total) == null ? "—" : percent(hitRate(total)!)} note={`读 ${formatTokens(total.cache_read_tokens)} · 写 ${formatTokens(total.cache_creation_tokens)}`} />
          <Detail label="扣用户额度" value={money(total.paid_credits)} note={`标准价 ${money(total.list_credits)}`} />
        </dl>
        {total.unknown >= 0.005 ? (
          <p className="flex items-start gap-2 border-t border-border bg-warning/8 px-5 py-3 text-sm">
            <TriangleAlert className="mt-0.5 size-4 shrink-0 text-warning" />
            <span>
              有 {yuan(total.unknown)} 收入不知道成本，没有算进利润。{" "}
              <button type="button" onClick={() => setEditing(true)} className="cursor-pointer rounded font-medium underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring">设置成本来源</button>
            </span>
          </p>
        ) : null}
      </Panel>

      <Panel>
        <div className="flex flex-wrap items-center gap-3 border-b border-border p-4">
          <Chip active={losingOnly} onClick={() => setLosingOnly(!losingOnly)}>只看亏本的<span className="tabular-nums opacity-60">{losing}</span></Chip>
          <HiddenColumns columns={PROFIT_COLUMNS} state={columns} />
        </div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="pl-4">分组 / 模型</TableHead>
              {shown.map((c) => <HideableHead key={c.id} label={c.label} onHide={() => columns.hide(c.id)} className="text-right"><span title={c.help}>{c.label}</span></HideableHead>)}
              <TableHead className="w-10 pr-4"><span className="sr-only">展开</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map(({ group, models }) => {
              const expanded = losingOnly || open === group.id
              return (
                <Fragment key={group.id}>
                  <TableRow className={cn(!losingOnly && "cursor-pointer")} onClick={() => !losingOnly && setOpen(expanded ? null : group.id)}>
                    <TableCell className="pl-4 font-medium">{group.name}{group.active ? null : <span className="ml-2 text-xs font-normal text-muted-foreground">已停用</span>}</TableCell>
                    <Numbers columns={shown} row={{ line: group, now: group.now, total, group: true }} />
                    <TableCell className="pr-4">
                      {losingOnly ? null : (
                        <button type="button" aria-expanded={expanded} aria-label={`${expanded ? "收起" : "展开"} ${group.name}`} className="flex size-8 cursor-pointer items-center justify-center rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring">
                          <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", expanded && "rotate-180")} />
                        </button>
                      )}
                    </TableCell>
                  </TableRow>
                  {expanded ? models.map((model) => (
                    <TableRow key={model.name} className="bg-muted/40 hover:bg-muted/60">
                      <TableCell className="pl-8">{model.name}</TableCell>
                      <Numbers columns={shown} row={{ line: model, now: model.now, total }} />
                      <TableCell />
                    </TableRow>
                  )) : null}
                </Fragment>
              )
            })}
          </TableBody>
        </Table>
        {rows.length === 0 ? <EmptyState compact icon={losingOnly ? CircleCheck : undefined} title={losingOnly ? "没有亏本的模型" : "这段时间没有收入"} /> : null}
      </Panel>
      <p className="text-xs leading-5 text-muted-foreground">
        收入按每 1 美元额度 {yuan(profit.credit_price)} 折算。成本 = 官方原价 × 请求当时的上游分组倍率；上游没设充值倍率的，按 1 元 = 1 美元额度算。
      </p>
      {settings}
    </div>
  )
}

function Figure({ label, value, note, bad }: { label: string; value: string; note?: string; bad?: boolean }) {
  return (
    <div className="min-w-0 px-3 py-4 sm:px-5">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className={cn("mt-1 truncate text-lg font-semibold tabular-nums sm:text-2xl", bad && "text-danger")}>{value}</dd>
      {note ? <dd className="mt-0.5 text-xs text-muted-foreground">{note}</dd> : null}
    </div>
  )
}

function Detail({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <div className="min-w-0 tabular-nums">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="font-medium">{value}</dd>
      {note ? <dd className="text-xs text-muted-foreground">{note}</dd> : null}
    </div>
  )
}

function Numbers({ columns, row }: { columns: typeof PROFIT_COLUMNS; row: ProfitRow }) {
  return columns.map((c) => <TableCell key={c.id} className={cn("text-right tabular-nums", c.tone?.(row))}>{c.cell(row)}</TableCell>)
}
