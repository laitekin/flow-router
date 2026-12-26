import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import type { Sub2APIGroup, Sub2APIModel, Sub2APIOffer } from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { modelEdit, parsePrice, setPrice, type Draft, type PriceEdit } from "./edits"
import { offerPrice } from "./overview-utils"

export interface PriceTarget {
  model: Sub2APIModel
  offer: Sub2APIOffer
}

/** 图片等按次计费的模型在 sub2api 后台改价。 */
export const canPrice = (offer: Sub2APIOffer) => !offer.priced || offer.billing_mode === "token"

const FIELDS = [
  { key: "input", label: "输入", required: true },
  { key: "output", label: "输出", required: true },
  { key: "cache_read", label: "缓存读取", required: false },
  { key: "cache_write", label: "缓存写入", required: false },
] as const

const show = (v: number | null | undefined) => (v == null ? "" : String(Number((v * 1_000_000).toPrecision(6))))

export function PriceDialog({ target, groups, draft, onDraft, onClose }: {
  target: PriceTarget
  groups: Map<number, Sub2APIGroup>
  draft: Draft
  onDraft: (draft: Draft) => void
  onClose: () => void
}) {
  const { model, offer } = target
  const pending = modelEdit(draft, offer.group_id, model.name)
  const [text, setText] = useState<Record<string, string>>(() => {
    const p = pending?.price
    if (p) return Object.fromEntries(FIELDS.map(({ key }) => [key, p[key] == null ? "" : String(p[key])]))
    return { input: show(offer.input_price), output: show(offer.output_price), cache_read: show(offer.cache_read_price), cache_write: show(offer.cache_write_price) }
  })
  const others = model.offers.filter((o) => o.group_id !== offer.group_id && canPrice(o))
  const [everywhere, setEverywhere] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const group = groups.get(offer.group_id)
  const targets = everywhere ? [offer, ...others] : [offer]

  function commit(price?: PriceEdit, reset?: boolean) {
    onDraft(targets.reduce((next, o) => setPrice(next, o.group_id, model.name, price, reset && o.override), draft))
    onClose()
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    const values = Object.fromEntries(FIELDS.map(({ key }) => [key, parsePrice(text[key] ?? "")]))
    const bad = FIELDS.find(({ key, required }) => Number.isNaN(values[key]) || (required && !values[key]))
    if (bad) {
      setError(bad.required ? `请填写${bad.label}价，要大于 0` : `${bad.label}价填写有误`)
      return
    }
    commit(values as unknown as PriceEdit)
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{model.name} 的价格</DialogTitle>
          <DialogDescription>
            {group?.name}，现在{offer.priced ? `用户实付 ${offerPrice(offer)}` : "没有价格"}。
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-4">
          <p className="text-sm leading-6 text-muted-foreground">
            填用户实际付的价格，单位是美元 / 每百万 token。{everywhere ? "会按各分组的倍率" : `会按这个分组的倍率 ${formatRatio(group?.rate_multiplier)} `}换算后写入 sub2api。
          </p>
          <div className="grid grid-cols-2 gap-3">
            {FIELDS.map(({ key, label, required }) => (
              <div key={key} className="space-y-1.5">
                <Label htmlFor={`price-${key}`}>{label}{required ? null : <span className="font-normal text-muted-foreground">选填</span>}</Label>
                <Input id={`price-${key}`} inputMode="decimal" autoComplete="off" value={text[key]} autoFocus={key === "input"}
                  onChange={(e) => { setText({ ...text, [key]: e.target.value }); setError(null) }} className="tabular-nums" />
              </div>
            ))}
          </div>
          <p className="text-xs leading-5 text-muted-foreground">缓存价不填：有官方价的沿用官方价，没有的按输入价收。</p>
          {others.length > 0 ? (
            <label className="flex items-center gap-2 text-sm">
              <Checkbox checked={everywhere} onCheckedChange={(v) => setEverywhere(v === true)} />
              其他 {others.length} 个分组也卖这个价
            </label>
          ) : null}
          {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
          <DialogFooter className="gap-2">
            {pending?.price || pending?.reset_price ? (
              <Button type="button" variant="ghost" onClick={() => commit()}>撤掉这次改价</Button>
            ) : offer.override ? (
              <Button type="button" variant="ghost" onClick={() => commit(undefined, true)}>恢复默认价</Button>
            ) : null}
            <Button type="submit">确定</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
