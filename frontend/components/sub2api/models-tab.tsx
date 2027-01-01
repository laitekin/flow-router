import { NoMatches } from "@/components/empty-state"
import { Fragment, useMemo, useState } from "react"
import { ChevronDown, Search } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { Sub2APIGroup, Sub2APIModel, Sub2APIOffer, Sub2APIOverview } from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { cn } from "@/lib/utils"
import { isListed, modelEdit, setListed, type Draft } from "./edits"
import { cheapestOffer, offerPrice } from "./overview-utils"
import { canPrice, type PriceTarget } from "./price-dialog"
import { Chip } from "./shared"

const ALL = "all"

export function ModelsTab({ overview, draft, onDraft, onPrice }: {
  overview: Sub2APIOverview
  draft: Draft
  onDraft: (draft: Draft) => void
  onPrice: (target: PriceTarget) => void
}) {
  const [query, setQuery] = useState("")
  const [vendor, setVendor] = useState("")
  const [scope, setScope] = useState(ALL)
  const [listedOnly, setListedOnly] = useState(false)
  const [open, setOpen] = useState<string | null>(null)
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const groups = useMemo(() => new Map(overview.groups.map((g) => [g.id, g])), [overview.groups])
  const order = useMemo(() => new Map(overview.vendors.map((v, i) => [v.key, i])), [overview.vendors])
  const labels = useMemo(() => new Map(overview.vendors.map((v) => [v.key, v.label])), [overview.vendors])

  const offersOf = (model: Sub2APIModel) => (scope === ALL ? model.offers : model.offers.filter((o) => String(o.group_id) === scope))
  const q = query.trim().toLowerCase()
  const matched = overview.models.filter(
    (m) => offersOf(m).length > 0 && (!listedOnly || m.listed) && (!q || m.name.toLowerCase().includes(q)),
  )
  const rows = matched
    .filter((m) => !vendor || m.vendor === vendor)
    .sort((a, b) => (order.get(a.vendor) ?? 0) - (order.get(b.vendor) ?? 0) || Number(b.listed) - Number(a.listed))
  // 筛选变了，看不见的行不能还处于选中状态
  const selected = rows.filter((m) => picked.has(m.name))

  function toggle(name: string, on: boolean) {
    const next = new Set(picked)
    if (on) next.add(name)
    else next.delete(name)
    setPicked(next)
  }

  function listSelected(listed: boolean) {
    let next = draft
    for (const model of selected) {
      for (const offer of offersOf(model)) {
        if (!listed || offer.supported || offer.listed) next = setListed(next, offer, model.name, listed)
      }
    }
    onDraft(next)
    setPicked(new Set())
  }

  return (
    <Panel>
      <div className="space-y-3 border-b border-border p-4">
        <div className="flex flex-wrap items-center gap-3">
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="搜索模型" aria-label="搜索模型" className="pl-9" />
          </div>
          <Select value={scope} onValueChange={setScope}>
            <SelectTrigger aria-label="按分组筛选" className="w-full sm:w-48"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>全部分组</SelectItem>
              {overview.groups.map((g) => <SelectItem key={g.id} value={String(g.id)}>{g.name}</SelectItem>)}
            </SelectContent>
          </Select>
          <Chip active={listedOnly} onClick={() => setListedOnly(!listedOnly)}>只看网站上展示的</Chip>
          <span className="ml-auto text-sm tabular-nums text-muted-foreground">
            {rows.length} 个，其中 {rows.filter((m) => m.listed).length} 个在网站展示
          </span>
        </div>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="按厂商筛选">
          <Chip active={!vendor} onClick={() => setVendor("")}>全部</Chip>
          {overview.vendors.map((v) => (
            <Chip key={v.key} active={vendor === v.key} onClick={() => setVendor(vendor === v.key ? "" : v.key)}>
              {v.label}<span className="tabular-nums opacity-60">{matched.filter((m) => m.vendor === v.key).length}</span>
            </Chip>
          ))}
        </div>
      </div>

      <div className="flex min-h-12 flex-wrap items-center gap-3 border-b border-border px-4 py-2 text-sm">
        <label className="flex items-center gap-2.5">
          <Checkbox
            checked={rows.length > 0 && selected.length === rows.length ? true : selected.length > 0 ? "indeterminate" : false}
            onCheckedChange={(v) => setPicked(v === true ? new Set(rows.map((m) => m.name)) : new Set())}
          />
          {selected.length > 0 ? `已选 ${selected.length} 个` : `选中这 ${rows.length} 个`}
        </label>
        {selected.length > 0 ? (
          <>
            <Button size="sm" variant="outline" onClick={() => listSelected(true)}>上架</Button>
            <Button size="sm" variant="outline" onClick={() => listSelected(false)}>下架</Button>
            <span className="text-muted-foreground">{scope === ALL ? "对所有分组生效" : `只对「${groups.get(Number(scope))?.name}」生效`}</span>
          </>
        ) : (
          <span className="text-muted-foreground max-sm:hidden">点一行，可以分组设置上下架和价格</span>
        )}
      </div>

      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-10 pl-4"><span className="sr-only">选择</span></TableHead>
            <TableHead>模型</TableHead>
            <TableHead>网站展示</TableHead>
            <TableHead>最低实付（输入 / 输出，每百万）</TableHead>
            <TableHead>分组</TableHead>
            <TableHead className="w-10 pr-4"><span className="sr-only">展开</span></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((model) => {
            const best = cheapestOffer(model, groups)
            const expanded = open === model.name
            const offers = offersOf(model)
            const edited = model.offers.some((o) => modelEdit(draft, o.group_id, model.name))
            return (
              <Fragment key={model.name}>
                <TableRow className="cursor-pointer" onClick={() => setOpen(expanded ? null : model.name)}>
                  <TableCell className="pl-4" onClick={(e) => e.stopPropagation()}>
                    <Checkbox checked={picked.has(model.name)} aria-label={`选择 ${model.name}`} onCheckedChange={(v) => toggle(model.name, v === true)} />
                  </TableCell>
                  <TableCell>
                    <div className="font-medium">{model.name}{edited ? <span className="ml-2 text-xs font-normal text-warning">未保存</span> : null}</div>
                    <div className="text-xs text-muted-foreground">{labels.get(model.vendor)}</div>
                  </TableCell>
                  <TableCell>{model.listed ? <Badge>展示中</Badge> : <Badge variant="outline" className="text-muted-foreground">不展示</Badge>}</TableCell>
                  <TableCell className={cn("tabular-nums", !best && "text-muted-foreground")}>
                    {best ? offerPrice(best) : offers.some((o) => o.listed) ? <span className="text-warning">没有价格</span> : "未上架"}
                  </TableCell>
                  <TableCell className="min-w-72 whitespace-normal">
                    <div className="flex flex-wrap gap-1">
                      {offers.map((offer) => <GroupBadge key={offer.group_id} offer={offer} group={groups.get(offer.group_id)} />)}
                    </div>
                  </TableCell>
                  <TableCell className="pr-4">
                    <button type="button" aria-expanded={expanded} aria-label={`${expanded ? "收起" : "展开"} ${model.name}`} className="flex size-8 cursor-pointer items-center justify-center rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring">
                      <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", expanded && "rotate-180")} />
                    </button>
                  </TableCell>
                </TableRow>
                {expanded ? (
                  <TableRow className="hover:bg-transparent">
                    <TableCell colSpan={6} className="bg-muted/40 p-0 whitespace-normal">
                      <ul className="sticky left-0 w-[calc(100vw-2.5rem)] divide-y divide-border px-4 sm:w-auto sm:pl-14">
                        {offers.map((offer) => (
                          <OfferRow key={offer.group_id} model={model} offer={offer} group={groups.get(offer.group_id)} draft={draft} onDraft={onDraft} onPrice={onPrice} />
                        ))}
                      </ul>
                    </TableCell>
                  </TableRow>
                ) : null}
              </Fragment>
            )
          })}
        </TableBody>
      </Table>
      {rows.length === 0 ? <NoMatches title="没有符合条件的模型" /> : null}
    </Panel>
  )
}

function GroupBadge({ offer, group }: { offer: Sub2APIOffer; group?: Sub2APIGroup }) {
  if (!offer.listed) return <Badge variant="outline" className="border-dashed text-muted-foreground" title="未上架">{group?.name}</Badge>
  return <Badge variant="secondary" className={cn((!offer.priced || !offer.supported) && "text-warning")} title={offerPrice(offer)}>{group?.name}</Badge>
}

function OfferRow({ model, offer, group, draft, onDraft, onPrice }: {
  model: Sub2APIModel
  offer: Sub2APIOffer
  group?: Sub2APIGroup
  draft: Draft
  onDraft: (draft: Draft) => void
  onPrice: (target: PriceTarget) => void
}) {
  const edit = modelEdit(draft, offer.group_id, model.name)
  const listed = isListed(draft, offer, model.name)
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1.5 py-2.5 text-sm">
      <label className="flex w-28 shrink-0 items-center gap-2">
        <Switch checked={listed} onCheckedChange={(v) => onDraft(setListed(draft, offer, model.name, v))} />
        <span className={cn(!listed && "text-muted-foreground")}>{listed ? "上架" : "未上架"}</span>
      </label>
      <div className="min-w-40 flex-1">
        <span className="font-medium">{group?.name}</span>
        <span className="ml-2 text-muted-foreground">倍率 {formatRatio(group?.rate_multiplier)}</span>
        {!offer.supported ? <p className="text-xs text-warning">账号里没有配置这个模型，调用不了</p> : null}
      </div>
      <div className="tabular-nums">
        {edit?.price ? (
          <><span className="mr-2 text-muted-foreground line-through">{offerPrice(offer)}</span><span className="text-warning">${edit.price.input} / ${edit.price.output}</span></>
        ) : edit?.reset_price ? (
          <><span className="mr-2 text-muted-foreground line-through">{offerPrice(offer)}</span><span className="text-warning">恢复默认价</span></>
        ) : (
          <span className={cn(!offer.priced && "text-warning")}>{offerPrice(offer)}</span>
        )}
      </div>
      <Button size="sm" variant="outline" disabled={!canPrice(offer)} title={canPrice(offer) ? undefined : "按次计费的模型请在 sub2api 后台改价"} onClick={() => onPrice({ model, offer })}>
        {offer.priced ? "改价" : "定价"}
      </Button>
    </li>
  )
}
