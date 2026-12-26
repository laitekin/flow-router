import type { Sub2APIGroup, Sub2APIModel, Sub2APIOffer, Sub2APIOverview } from "@/lib/api-types"

export type GroupVisibility = { shown: boolean; label: string; reason?: string }

/** 分组在网站上看不看得到，以及为什么。规则与后端 plaza.Public 一致。 */
export function groupVisibility(group: Sub2APIGroup): GroupVisibility {
  if (!group.active) return { shown: false, label: "已停用" }
  if (group.accounts === 0) return { shown: false, label: "不展示", reason: "没有可用账号" }
  if (group.model_count === 0) return { shown: false, label: "不展示", reason: "没有识别到模型" }
  if (group.unpriced_count === group.model_count) return { shown: false, label: "不展示", reason: "模型都没有价格" }
  return group.is_exclusive ? { shown: true, label: "仅授权用户" } : { shown: true, label: "公开" }
}

function perMillion(value: number): string {
  const n = value * 1_000_000
  if (n >= 100) return `$${n.toFixed(0)}`
  return n >= 1 ? `$${n.toFixed(2)}` : `$${Number(n.toPrecision(3))}`
}

/** 「输入 / 输出」实付价，或每次价格。 */
export function offerPrice(offer: Sub2APIOffer): string {
  if (!offer.priced) return "没有价格"
  if (offer.unit_price != null) return `$${Number(offer.unit_price.toPrecision(3))} / 次`
  const part = (v: number | null) => (v == null ? "—" : perMillion(v))
  return `${part(offer.input_price)} / ${part(offer.output_price)}`
}

function cost(offer: Sub2APIOffer): number {
  return offer.unit_price ?? offer.input_price ?? offer.output_price ?? Infinity
}

/** 展示用的价格：有公开在售的就看公开的，取最便宜一档。 */
export function cheapestOffer(model: Sub2APIModel, groups: Map<number, Sub2APIGroup>): Sub2APIOffer | null {
  const priced = model.offers.filter((offer) => offer.priced && offer.listed)
  const open = priced.filter((offer) => {
    const group = groups.get(offer.group_id)
    return group != null && !group.is_exclusive && groupVisibility(group).shown
  })
  const pool = open.length > 0 ? open : priced
  return pool.reduce<Sub2APIOffer | null>((best, offer) => (!best || cost(offer) < cost(best) ? offer : best), null)
}

export interface PendingIssues {
  /** 启用中、有账号的分组里没有价格的模型：能调用，但 sub2api 按 $0 计费 */
  unpriced: { group: Sub2APIGroup; models: string[] }[]
  /** 启用中但没有可用账号的分组 */
  noAccount: Sub2APIGroup[]
  /** 上架了，但分组的账号都没配置这个模型，调用不了 */
  unsupported: { group: Sub2APIGroup; models: string[] }[]
}

export function pendingIssues(overview: Sub2APIOverview): PendingIssues {
  const active = overview.groups.filter((group) => group.active)
  const collect = (wanted: (offer: Sub2APIOffer) => boolean) =>
    active
      .filter((group) => group.accounts > 0)
      .map((group) => ({
        group,
        models: overview.models
          .filter((model) => model.offers.some((offer) => offer.group_id === group.id && offer.listed && wanted(offer)))
          .map((model) => model.name),
      }))
      .filter((entry) => entry.models.length > 0)
  return {
    unpriced: collect((offer) => !offer.priced),
    noAccount: active.filter((group) => group.accounts === 0),
    unsupported: collect((offer) => !offer.supported),
  }
}

export function moveItem<T>(list: T[], from: number, to: number): T[] {
  if (to < 0 || to >= list.length) return list
  const next = [...list]
  const [item] = next.splice(from, 1)
  next.splice(to, 0, item)
  return next
}
