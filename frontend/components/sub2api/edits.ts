import type { Sub2APIGroup, Sub2APIOffer } from "@/lib/api-types"

/** 用户实付价，每百万 token 美元。换算成 sub2api 的基础价由后端做。 */
export interface PriceEdit {
  input: number
  output: number
  cache_read?: number
  cache_write?: number
}

export interface GroupEdit {
  rate_multiplier?: number
  active?: boolean
  is_exclusive?: boolean
}

export interface ModelEdit {
  listed?: boolean
  price?: PriceEdit
  reset_price?: boolean
}

/** 还没保存的修改。和 sub2api 现在的值一样的不会留在里面。 */
export interface Draft {
  groups: Record<number, GroupEdit>
  /** 键是「分组 ID/模型名」 */
  models: Record<string, ModelEdit>
}

export const EMPTY_DRAFT: Draft = { groups: {}, models: {} }

const modelKey = (groupID: number, model: string) => `${groupID}/${model}`

export function modelEdit(draft: Draft, groupID: number, model: string): ModelEdit | undefined {
  return draft.models[modelKey(groupID, model)]
}

export function isListed(draft: Draft, offer: Sub2APIOffer, model: string): boolean {
  return modelEdit(draft, offer.group_id, model)?.listed ?? offer.listed
}

function withModel(draft: Draft, key: string, edit: ModelEdit): Draft {
  const models = { ...draft.models }
  if (Object.values(edit).some((v) => v !== undefined)) models[key] = edit
  else delete models[key]
  return { ...draft, models }
}

export function setListed(draft: Draft, offer: Sub2APIOffer, model: string, listed: boolean): Draft {
  const key = modelKey(offer.group_id, model)
  return withModel(draft, key, { ...draft.models[key], listed: listed === offer.listed ? undefined : listed })
}

/** 改价和恢复默认价互相取代；两个都不传表示撤掉这次的改价。 */
export function setPrice(draft: Draft, groupID: number, model: string, price?: PriceEdit, reset?: boolean): Draft {
  const key = modelKey(groupID, model)
  return withModel(draft, key, { ...draft.models[key], price, reset_price: reset || undefined })
}

export function setGroup(draft: Draft, group: Sub2APIGroup, next: Required<GroupEdit>): Draft {
  const edit: GroupEdit = {}
  if (next.rate_multiplier !== group.rate_multiplier) edit.rate_multiplier = next.rate_multiplier
  if (next.active !== group.active) edit.active = next.active
  if (next.is_exclusive !== group.is_exclusive) edit.is_exclusive = next.is_exclusive
  const groups = { ...draft.groups }
  if (Object.keys(edit).length > 0) groups[group.id] = edit
  else delete groups[group.id]
  return { ...draft, groups }
}

export function countEdits(draft: Draft): number {
  let n = 0
  for (const edit of Object.values(draft.groups)) n += Object.keys(edit).length
  for (const edit of Object.values(draft.models)) n += Number(edit.listed !== undefined) + Number(Boolean(edit.price || edit.reset_price))
  return n
}

/** 后端要的形状。 */
export function toRequest(draft: Draft) {
  return {
    groups: Object.entries(draft.groups).map(([id, edit]) => ({ id: Number(id), ...edit })),
    models: Object.entries(draft.models).map(([key, edit]) => {
      const slash = key.indexOf("/")
      return { group_id: Number(key.slice(0, slash)), model: key.slice(slash + 1), ...edit }
    }),
  }
}

/** 价格输入框：空的是 undefined，填错是 NaN。 */
export function parsePrice(text: string): number | undefined {
  const trimmed = text.trim().replace(/^\$/, "")
  if (!trimmed) return undefined
  return /^\d*\.?\d+$|^\d+\.$/.test(trimmed) ? Number(trimmed) : NaN
}
