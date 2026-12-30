/** 表格列的显示 / 隐藏，按表格分别记在浏览器里。 */
export interface ColumnDef<Id extends string = string> {
  id: Id
  label: string
  /** 默认收起，在表格上方点一下就能加回来 */
  hidden?: boolean
}

export type ColumnVisibility<Id extends string = string> = Record<Id, boolean>

export function defaultVisibility<Id extends string>(columns: readonly ColumnDef<Id>[]): ColumnVisibility<Id> {
  return Object.fromEntries(columns.map((c) => [c.id, !c.hidden])) as ColumnVisibility<Id>
}

/** 还原保存的选择；后来新增的列用默认值，存坏了或一列不剩时恢复默认。 */
export function parseVisibility<Id extends string>(raw: string | null, columns: readonly ColumnDef<Id>[]): ColumnVisibility<Id> {
  const next = defaultVisibility(columns)
  try {
    const saved = JSON.parse(raw ?? "null") as Record<string, unknown> | null
    for (const { id } of columns) {
      const value = saved?.[id]
      if (typeof value === "boolean") next[id] = value
    }
  } catch {
    return defaultVisibility(columns)
  }
  return columns.some((c) => next[c.id]) ? next : defaultVisibility(columns)
}

/** 切换一列。最后一列不能隐藏，这时原样返回。 */
export function withColumn<Id extends string>(current: ColumnVisibility<Id>, id: Id, visible: boolean): ColumnVisibility<Id> {
  const next = { ...current, [id]: visible }
  return Object.values(next).some(Boolean) ? next : current
}
