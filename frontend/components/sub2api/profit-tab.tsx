import { Fragment, useEffect, useState } from "react"
import { ChevronDown, Settings2, TriangleAlert } from "lucide-react"
import { LoadingPanel } from "@/components/load-boundary"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { apiFetch } from "@/lib/api"
import type { Sub2APIMargin, Sub2APIProfit, Sub2APIProfitLine, Sub2APIProfitModel } from "@/lib/api-types"
import { cn } from "@/lib/utils"
import { CostDialog } from "./cost-dialog"
import { isLosing, losesNow, lostMoney, marginOf, marginRange, percent, profitOf, yuan } from "./profit-utils"
import { Chip, errorText } from "./shared"

const PERIODS = [{ days: 1, label: "今天" }, { days: 7, label: "近 7 天" }, { days: 30, label: "近 30 天" }]

export function ProfitTab() {
  const [days, setDays] = useState(7)
  const [profit, setProfit] = useState<Sub2APIProfit | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [attempt, setAttempt] = useState(0)
  const [losingOnly, setLosingOnly] = useState(false)
  const [open, setOpen] = useState<number | null>(null)
  const [editing, setEditing] = useState(false)

  useEffect(() => {
    let stale = false
    setLoading(true)
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    apiFetch<Sub2APIProfit>(`/sub2api/profit?${new URLSearchParams({ days: String(days), tz })}`)
      .then((p) => { if (!stale) { setProfit(p); setError(null) } })
      .catch((e) => !stale && setError(errorText(e)))
      .finally(() => !stale && setLoading(false))
    return () => { stale = true }
  }, [days, attempt])

  const settings = editing ? <CostDialog onClose={() => setEditing(false)} onSaved={() => { setEditing(false); setAttempt((n) => n + 1) }} /> : null
  if (!profit) {
    if (!error) return <LoadingPanel label="正在汇总收入和成本…" />
    return (
      <Panel className="flex flex-col items-center gap-3 py-12 text-center">
        <p role="alert" className="text-sm text-danger">算不出利润：{error}</p>
        <Button size="sm" variant="outline" onClick={() => setAttempt(attempt + 1)}>重试</Button>
      </Panel>
    )
  }

  const { total } = profit
  const margin = marginOf(total)
  const rows = profit.groups
    .map((group) => ({ group, models: losingOnly ? group.models.filter(isLosing) : group.models }))
    .filter(({ group, models }) => !losingOnly || models.length > 0 || lostMoney(group))
  const losing = profit.groups.reduce((n, g) => n + g.models.filter(isLosing).length, 0)

  return (
    <div className={cn("space-y-4 transition-opacity", loading && "opacity-60")} aria-busy={loading}>
      <div className="flex flex-wrap items-center gap-1.5">
        {PERIODS.map((p) => <Chip key={p.days} active={days === p.days} onClick={() => setDays(p.days)}>{p.label}</Chip>)}
        <Button size="sm" variant="outline" className="ml-auto" onClick={() => setEditing(true)}><Settings2 className="size-4" />成本来源</Button>
      </div>

      <Panel>
        <dl className="grid grid-cols-3 divide-x divide-border">
          <Figure label="收入" value={yuan(total.revenue)} />
          <Figure label="上游成本" value={yuan(total.cost)} note={total.guessed >= 0.005 ? `其中 ${yuan(total.guessed)} 是估算` : undefined} />
          <Figure label="利润" value={yuan(profitOf(total))} note={margin == null ? undefined : `毛利率 ${percent(margin)}`} bad={lostMoney(total)} />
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
          <p className="text-sm text-muted-foreground">「现在」按目前的售价和启用中的线路算，不受以前改价影响</p>
        </div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="pl-4">分组 / 模型</TableHead>
              <TableHead className="text-right max-sm:hidden">调用</TableHead>
              <TableHead className="text-right">收入</TableHead>
              <TableHead className="text-right">上游成本</TableHead>
              <TableHead className="text-right">利润</TableHead>
              <TableHead className="text-right">毛利率</TableHead>
              <TableHead className="text-right">现在的毛利率</TableHead>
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
                    <Numbers line={group} now={group.now} group />
                    <TableCell className="pr-4">
                      {losingOnly ? null : (
                        <button type="button" aria-expanded={expanded} aria-label={`${expanded ? "收起" : "展开"} ${group.name}`} className="flex size-8 cursor-pointer items-center justify-center rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring">
                          <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", expanded && "rotate-180")} />
                        </button>
                      )}
                    </TableCell>
                  </TableRow>
                  {expanded ? models.map((model) => <ModelRow key={model.name} model={model} />) : null}
                </Fragment>
              )
            })}
          </TableBody>
        </Table>
        {rows.length === 0 ? <p className="py-12 text-center text-sm text-muted-foreground">{losingOnly ? "没有亏本的模型" : "这段时间没有收入"}</p> : null}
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

function ModelRow({ model }: { model: Sub2APIProfitModel }) {
  return (
    <TableRow className="bg-muted/40 hover:bg-muted/60">
      <TableCell className="pl-8">{model.name}</TableCell>
      <Numbers line={model} now={model.now} />
      <TableCell />
    </TableRow>
  )
}

function Numbers({ line, now, group }: { line: Sub2APIProfitLine; now: Sub2APIMargin | null; group?: boolean }) {
  const margin = marginOf(line)
  const unknown = line.unknown >= 0.005
  const nothingKnown = line.requests > 0 && margin == null
  const bad = lostMoney(line)
  const cell = "text-right tabular-nums"
  return (
    <>
      <TableCell className={cn(cell, "max-sm:hidden")}>{line.requests.toLocaleString()}</TableCell>
      <TableCell className={cell}>
        {yuan(line.revenue)}
        {unknown && !nothingKnown ? <div className="text-xs text-warning">{yuan(line.unknown)} 不知道成本</div> : null}
      </TableCell>
      <TableCell className={cell}>
        {nothingKnown ? <span className="text-warning">不知道</span> : line.requests === 0 ? "—" : yuan(line.cost)}
        {line.guessed >= 0.005 && !nothingKnown ? <div className="text-xs text-muted-foreground">{line.guessed > line.cost * 0.995 ? "估算" : `${yuan(line.guessed)} 是估算`}</div> : null}
      </TableCell>
      <TableCell className={cn(cell, "font-medium", bad && "text-danger")}>{nothingKnown || line.requests === 0 ? "—" : yuan(profitOf(line))}</TableCell>
      <TableCell className={cn(cell, bad && "text-danger")}>{margin == null ? "—" : percent(margin)}</TableCell>
      <TableCell className={cn(cell, losesNow(now) && "text-danger")}>
        {now ? marginRange(now) : "—"}
        {now?.guess ? <div className="text-xs text-muted-foreground">估算</div> : null}
        {group && now && losesNow(now) ? <div className="text-xs">最差的模型</div> : null}
      </TableCell>
    </>
  )
}
