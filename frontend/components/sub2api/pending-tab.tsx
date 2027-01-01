import { CircleCheck } from "lucide-react"
import { EmptyState } from "@/components/empty-state"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import type { Sub2APIModel, Sub2APIOffer, Sub2APIOverview } from "@/lib/api-types"
import { isListed, modelEdit, setListed, type Draft } from "./edits"
import type { PendingIssues } from "./overview-utils"
import type { PriceTarget } from "./price-dialog"

export function PendingTab({ overview, issues, draft, onDraft, onPrice }: {
  overview: Sub2APIOverview
  issues: PendingIssues
  draft: Draft
  onDraft: (draft: Draft) => void
  onPrice: (target: PriceTarget) => void
}) {
  if (issues.unpriced.length + issues.noAccount.length + issues.unsupported.length === 0) {
    return <Panel><EmptyState icon={CircleCheck} title="没有需要处理的">没定价或没有可用账号的模型会出现在这里。</EmptyState></Panel>
  }
  const find = (groupID: number, name: string): PriceTarget | null => {
    const model = overview.models.find((m) => m.name === name)
    const offer = model?.offers.find((o) => o.group_id === groupID)
    return model && offer ? { model, offer } : null
  }
  const section = (entries: PendingIssues["unpriced"], priced: boolean) => (
    <ul className="divide-y divide-border">
      {entries.map(({ group, models }) => {
        const targets = models.map((name) => find(group.id, name)).filter((t) => t != null)
        const left = targets.filter((t) => isListed(draft, t.offer, t.model.name))
        return (
          <li key={group.id} className="px-5 py-3">
            <div className="flex items-center gap-3">
              <p className="text-sm font-medium">{group.name}<span className="ml-2 font-normal text-muted-foreground">{models.length} 个</span></p>
              <Button size="sm" variant="ghost" className="ml-auto" disabled={left.length === 0}
                onClick={() => onDraft(left.reduce((next, t) => setListed(next, t.offer, t.model.name, false), draft))}>
                全部下架
              </Button>
            </div>
            <ul>
              {targets.map((t) => (
                <PendingRow key={t.model.name} {...t} draft={draft} onDraft={onDraft} onPrice={priced ? undefined : () => onPrice(t)} />
              ))}
            </ul>
          </li>
        )
      })}
    </ul>
  )
  return (
    <div className="space-y-6">
      {issues.unpriced.length > 0 ? (
        <Panel title="没有价格的模型" hint={<span className="max-sm:hidden">用户能调用，但几乎不收钱，所以没有在网站上展示</span>}>{section(issues.unpriced, false)}</Panel>
      ) : null}
      {issues.unsupported.length > 0 ? (
        <Panel title="上架了但调用不了" hint={<span className="max-sm:hidden">这些模型在白名单里，但分组的账号都没有配置</span>}>{section(issues.unsupported, true)}</Panel>
      ) : null}
      {issues.noAccount.length > 0 ? (
        <Panel title="没有可用账号的分组" hint={<span className="max-sm:hidden">现在调用不了，请到 sub2api 后台添加或启用账号</span>}>
          <div className="flex flex-wrap gap-1.5 px-5 py-4">{issues.noAccount.map((g) => <Badge key={g.id} variant="secondary">{g.name}</Badge>)}</div>
        </Panel>
      ) : null}
    </div>
  )
}

function PendingRow({ model, offer, draft, onDraft, onPrice }: {
  model: Sub2APIModel
  offer: Sub2APIOffer
  draft: Draft
  onDraft: (draft: Draft) => void
  onPrice?: () => void
}) {
  const price = modelEdit(draft, offer.group_id, model.name)?.price
  const listed = isListed(draft, offer, model.name)
  return (
    <li className="flex min-h-11 items-center gap-2 text-sm">
      <span className="min-w-0 truncate">{model.name}</span>
      {!listed ? <span className="shrink-0 text-xs text-warning">将下架</span> : null}
      {price ? <span className="shrink-0 text-xs tabular-nums text-warning">${price.input} / ${price.output}</span> : null}
      <span className="ml-auto flex shrink-0 gap-2">
        {onPrice ? <Button size="sm" variant="outline" onClick={onPrice}>{price ? "改价" : "定价"}</Button> : null}
        <Button size="sm" variant="ghost" onClick={() => onDraft(setListed(draft, offer, model.name, !listed))}>{listed ? "下架" : "不下架了"}</Button>
      </span>
    </li>
  )
}
