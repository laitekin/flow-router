import type { ReactNode } from "react"
import type { Sub2APIMargin, Sub2APIProfitLine } from "@/lib/api-types"
import type { ColumnDef } from "@/lib/column-visibility"
import { formatTokens, money } from "@/lib/format"
import { cn } from "@/lib/utils"
import { hitRate, losesNow, lostMoney, marginOf, marginRange, percent, profitOf, share, tokensOf, yuan } from "./profit-utils"

export interface ProfitRow {
  line: Sub2APIProfitLine
  now: Sub2APIMargin | null
  total: Sub2APIProfitLine
  group?: boolean
}

interface ProfitColumn extends ColumnDef {
  help?: string
  tone?: (row: ProfitRow) => string | false
  cell: (row: ProfitRow) => ReactNode
}

const Sub = ({ children, warn }: { children: ReactNode; warn?: boolean }) => (
  <div className={cn("text-xs", warn ? "text-warning" : "text-muted-foreground")}>{children}</div>
)

/** 有调用，但一点成本都查不到。 */
const costUnknown = (line: Sub2APIProfitLine) => line.requests > 0 && marginOf(line) == null
const tokenCell = (read: (line: Sub2APIProfitLine) => number) => ({ line }: ProfitRow) => (line.requests ? formatTokens(read(line)) : "—")
const red = (bad: boolean) => bad && "text-danger"

export const PROFIT_COLUMNS: ProfitColumn[] = [
  { id: "requests", label: "调用", cell: ({ line }) => line.requests.toLocaleString() },
  { id: "tokens", label: "Token", help: "输入、输出、缓存读写加在一起", cell: tokenCell(tokensOf) },
  { id: "input", label: "输入", hidden: true, help: "不含缓存", cell: tokenCell((l) => l.input_tokens) },
  { id: "output", label: "输出", hidden: true, cell: tokenCell((l) => l.output_tokens) },
  { id: "cacheRead", label: "缓存读取", hidden: true, cell: tokenCell((l) => l.cache_read_tokens) },
  { id: "cacheWrite", label: "缓存写入", hidden: true, cell: tokenCell((l) => l.cache_creation_tokens) },
  { id: "hit", label: "缓存命中", help: "缓存读取 ÷ 全部输入", cell: ({ line }) => ratio(hitRate(line)) },
  { id: "list", label: "标准价", hidden: true, help: "乘分组倍率之前的美元额度", cell: ({ line }) => money(line.list_credits) },
  { id: "paid", label: "扣用户额度", help: "实际从用户余额或订阅里扣的美元额度", cell: ({ line }) => money(line.paid_credits) },
  {
    id: "revenue", label: "收入",
    cell: ({ line }) => (
      <>
        {yuan(line.revenue)}
        {line.unknown >= 0.005 && !costUnknown(line) ? <Sub warn>{yuan(line.unknown)} 不知道成本</Sub> : null}
      </>
    ),
  },
  { id: "share", label: "收入占比", hidden: true, cell: ({ line, total }) => ratio(share(line.revenue, total.revenue)) },
  {
    id: "cost", label: "上游成本",
    cell: ({ line }) => (
      <>
        {costUnknown(line) ? <span className="text-warning">不知道</span> : line.requests === 0 ? "—" : yuan(line.cost)}
        {line.guessed >= 0.005 && !costUnknown(line) ? <Sub>{line.guessed > line.cost * 0.995 ? "估算" : `${yuan(line.guessed)} 是估算`}</Sub> : null}
      </>
    ),
  },
  {
    id: "profit", label: "利润",
    tone: ({ line }) => cn("font-medium", red(lostMoney(line))),
    cell: ({ line }) => (costUnknown(line) || line.requests === 0 ? "—" : yuan(profitOf(line))),
  },
  {
    id: "each", label: "每千次利润", hidden: true,
    tone: ({ line }) => red(lostMoney(line)),
    cell: ({ line }) => (costUnknown(line) || line.requests === 0 ? "—" : yuan((profitOf(line) / line.requests) * 1000)),
  },
  { id: "perMillion", label: "每百万 Token 收入", hidden: true, cell: ({ line }) => (tokensOf(line) ? yuan((line.revenue / tokensOf(line)) * 1e6) : "—") },
  { id: "margin", label: "毛利率", tone: ({ line }) => red(lostMoney(line)), cell: ({ line }) => ratio(marginOf(line)) },
  {
    id: "now", label: "现在的毛利率", help: "按目前的售价和启用中的线路算，不受以前改价影响",
    tone: ({ now }) => red(losesNow(now)),
    cell: ({ now, group }) => (
      <>
        {now ? marginRange(now) : "—"}
        {now?.guess ? <Sub>估算</Sub> : null}
        {group && losesNow(now) ? <div className="text-xs">最差的模型</div> : null}
      </>
    ),
  },
]

function ratio(value: number | null) {
  return value == null ? "—" : percent(value)
}
