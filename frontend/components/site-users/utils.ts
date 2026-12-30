// 用户管理的纯函数，不依赖 React，用 node --test 覆盖
import type { AttributeDef, ChangeLine, QuotaRow, SiteGroup, SiteUser } from "./types"

export const PLATFORMS: Record<string, string> = {
  anthropic: "Anthropic", openai: "OpenAI", gemini: "Gemini", antigravity: "Antigravity", grok: "Grok", kimi: "Kimi", zhipu: "智谱 GLM",
  deepseek: "DeepSeek", minimax: "MiniMax", opencode_go: "OpenCode", typesafe: "TypeSafe / Jev", command_code: "Command Code", cline: "Cline",
  ollama_cloud: "Ollama Cloud",
}
export const platformName = (id: string) => PLATFORMS[id] ?? id

// ---- 列表的筛选、排序、翻页都放在网址里 ----

export interface ListState {
  search: string
  role: string
  status: string
  group: string // 授权分组的名字
  keyGroup: string // 密钥所在分组的编号
  attrs: Record<string, string>
  sort: string
  desc: boolean
  page: number
  size: number
}

export const PAGE_SIZES = [20, 50, 100]
export const DEFAULT_LIST: ListState = { search: "", role: "", status: "", group: "", keyGroup: "", attrs: {}, sort: "created_at", desc: true, page: 1, size: 20 }

export function parseList(params: URLSearchParams): ListState {
  const attrs: Record<string, string> = {}
  for (const [k, v] of params) if (/^attr\d+$/.test(k) && v) attrs[k.slice(4)] = v
  const size = Number(params.get("size"))
  return {
    search: params.get("q") ?? "",
    role: params.get("role") ?? "",
    status: params.get("status") ?? "",
    group: params.get("group") ?? "",
    keyGroup: params.get("keygroup") ?? "",
    attrs,
    sort: params.get("sort") || DEFAULT_LIST.sort,
    desc: params.get("order") !== "asc",
    page: Math.max(1, Math.floor(Number(params.get("page")) || 1)),
    size: PAGE_SIZES.includes(size) ? size : DEFAULT_LIST.size,
  }
}

export function listToParams(s: ListState): URLSearchParams {
  const p = new URLSearchParams()
  const put = (k: string, v: string, skip = "") => { if (v && v !== skip) p.set(k, v) }
  put("q", s.search); put("role", s.role); put("status", s.status); put("group", s.group); put("keygroup", s.keyGroup)
  for (const [id, v] of Object.entries(s.attrs)) put(`attr${id}`, v)
  put("sort", s.sort, DEFAULT_LIST.sort)
  if (!s.desc) p.set("order", "asc")
  if (s.page > 1) p.set("page", String(s.page))
  if (s.size !== DEFAULT_LIST.size) p.set("size", String(s.size))
  return p
}

/** 发给接口的参数 */
export function listQuery(s: ListState): string {
  const p = new URLSearchParams({ page: String(s.page), page_size: String(s.size), sort_by: s.sort, sort_order: s.desc ? "desc" : "asc" })
  const put = (k: string, v: string) => { if (v.trim()) p.set(k, v.trim()) }
  put("search", s.search); put("role", s.role); put("status", s.status); put("group_name", s.group); put("api_key_group_id", s.keyGroup)
  for (const [id, v] of Object.entries(s.attrs)) put(`attr[${id}]`, v)
  return p.toString()
}

export const filterCount = (s: ListState) =>
  [s.role, s.status, s.group, s.keyGroup, ...Object.values(s.attrs)].filter(Boolean).length

/** 点表头：先从大到小，再点从小到大，第三次回到默认 */
export function nextSort(s: ListState, column: string): ListState {
  if (s.sort !== column) return { ...s, sort: column, desc: true, page: 1 }
  if (s.desc) return { ...s, desc: false, page: 1 }
  return { ...s, sort: DEFAULT_LIST.sort, desc: true, page: 1 }
}

// ---- 金额 ----

/** 小额保留到看得出的位数，大额两位 */
export function usd(n: number | null | undefined): string {
  if (n == null || !Number.isFinite(n)) return "—"
  const abs = Math.abs(n)
  const text = abs === 0 || abs >= 0.01 ? abs.toFixed(2) : abs.toFixed(6).replace(/0+$/, "")
  return `${n < 0 ? "-" : ""}$${text}`
}

/** 填写的数字；空着是 null，不合法是 undefined */
export function parseAmount(raw: string): number | null | undefined {
  const text = raw.trim()
  if (!text) return null
  const n = Number(text)
  return Number.isFinite(n) && n >= 0 ? n : undefined
}

export function parseCount(raw: string): number | undefined {
  return /^\d{1,9}$/.test(raw.trim()) ? Number(raw.trim()) : undefined
}

// ---- 编辑 ----

export interface UserForm { email: string; password: string; username: string; notes: string; role: SiteUser["role"]; concurrency: string; rpm: string }

/** 只提交改过的字段；数字不合法时返回说明 */
export function editPatch(user: SiteUser, form: UserForm): { patch: Record<string, unknown> } | { error: string } {
  const concurrency = parseCount(form.concurrency)
  const rpm = parseCount(form.rpm)
  if (concurrency == null || rpm == null) return { error: "并发数和每分钟请求数要填 0 或正整数" }
  if (!form.email.trim()) return { error: "请填写邮箱" }
  if (form.password && form.password.length < 6) return { error: "密码至少 6 位" }
  const patch: Record<string, unknown> = {}
  if (form.email.trim() !== user.email) patch.email = form.email.trim()
  if (form.password) patch.password = form.password
  if (form.username !== (user.username ?? "")) patch.username = form.username
  if (form.notes !== (user.notes ?? "")) patch.notes = form.notes
  if (form.role !== user.role) patch.role = form.role
  if (concurrency !== user.concurrency) patch.concurrency = concurrency
  if (rpm !== (user.rpm_limit ?? 0)) patch.rpm_limit = rpm
  return { patch }
}

export function randomPassword(length = 16): string {
  const chars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
  const out: string[] = []
  // 丢掉尾部不能整除的取值，保证每个字符机会相同
  const limit = 256 - (256 % chars.length)
  while (out.length < length) {
    for (const b of crypto.getRandomValues(new Uint8Array(length))) if (b < limit && out.length < length) out.push(chars[b % chars.length])
  }
  return out.join("")
}

// ---- 分组权限 ----

export interface AccessForm { restrict: boolean; selected: Set<number>; rates: Record<number, string> }

/** 能在这里设置的分组：启用中的按量分组。订阅分组由订阅决定，停用的没法用 */
export const usableGroups = (groups: SiteGroup[]) => groups.filter((g) => g.active && !g.subscription)

export function accessForm(user: SiteUser, groups: SiteGroup[]): AccessForm {
  const allowed = new Set(user.allowed_groups ?? [])
  const restrict = !!user.restrict_public_groups
  return {
    restrict,
    selected: new Set(usableGroups(groups).filter((g) => (g.is_exclusive || restrict ? allowed.has(g.id) : true)).map((g) => g.id)),
    rates: Object.fromEntries(Object.entries(user.group_rates ?? {}).map(([id, r]) => [id, String(r)])),
  }
}

export function accessPatch(user: SiteUser, groups: SiteGroup[], form: AccessForm): { patch: Record<string, unknown> } | { error: string } {
  const usable = usableGroups(groups)
  const shown = new Set(usable.map((g) => g.id))
  // 页面上没列出来的（停用的、订阅的）原样保留，免得悄悄取消了授权
  const allowed = (user.allowed_groups ?? []).filter((id) => !shown.has(id))
  for (const g of usable) if (form.selected.has(g.id) && (g.is_exclusive || form.restrict)) allowed.push(g.id)
  const rates: Record<string, number | null> = {}
  for (const g of usable) {
    const before = user.group_rates?.[g.id]
    const after = parseAmount(form.rates[g.id] ?? "")
    if (after === undefined) return { error: `「${g.name}」的专属倍率不对` }
    if (after !== (before ?? null)) rates[g.id] = after
  }
  const patch: Record<string, unknown> = {}
  const same = (a: number[], b: number[]) => a.length === b.length && a.every((id) => b.includes(id))
  if (!same(allowed, user.allowed_groups ?? [])) patch.allowed_groups = allowed
  if (form.restrict !== !!user.restrict_public_groups) patch.restrict_public_groups = form.restrict
  if (Object.keys(rates).length > 0) patch.group_rates = rates
  return { patch }
}

// ---- 平台额度 ----

export const WINDOWS = [["daily", "每日"], ["weekly", "每周"], ["monthly", "每月"]] as const

export function quotaRows(saved: Partial<QuotaRow>[] | null | undefined): QuotaRow[] {
  const by = new Map((saved ?? []).map((q) => [q.platform, q]))
  const ids = [...Object.keys(PLATFORMS), ...[...by.keys()].filter((id): id is string => !!id && !(id in PLATFORMS))]
  return ids.map((platform) => {
    const q = by.get(platform)
    return {
      platform,
      daily_limit_usd: q?.daily_limit_usd ?? null, weekly_limit_usd: q?.weekly_limit_usd ?? null, monthly_limit_usd: q?.monthly_limit_usd ?? null,
      daily_usage_usd: q?.daily_usage_usd ?? 0, weekly_usage_usd: q?.weekly_usage_usd ?? 0, monthly_usage_usd: q?.monthly_usage_usd ?? 0,
    }
  })
}
export const hasLimit = (q: Partial<QuotaRow>) => q.daily_limit_usd != null || q.weekly_limit_usd != null || q.monthly_limit_usd != null

// ---- 自定义字段 ----

export function multiValue(raw: string | undefined): string[] {
  try {
    const list = JSON.parse(raw || "[]")
    return Array.isArray(list) ? list.map(String) : []
  } catch {
    return []
  }
}

export function attributeText(def: AttributeDef, raw: string | undefined): string {
  if (!raw) return ""
  const label = (v: string) => def.options?.find((o) => o.value === v)?.label ?? v
  if (def.type === "multi_select") return multiValue(raw).map(label).join("、")
  return def.type === "select" ? label(raw) : raw
}

// ---- 余额与修改记录的说明 ----

const BALANCE_TYPES: Record<string, string> = {
  balance: "兑换码充值", affiliate_balance: "邀请返利转入", admin_balance: "管理员调整", concurrency: "兑换码加并发",
  admin_concurrency: "管理员调整并发", subscription: "订阅",
}
export const balanceType = (type: string) => BALANCE_TYPES[type] ?? type
export const BALANCE_FILTERS = Object.entries(BALANCE_TYPES)

export const ACTIONS: Record<string, string> = {
  create: "新建用户", update: "修改用户", delete: "删除用户", add: "充值", subtract: "扣款", replace_group: "替换专属分组", update_key: "修改密钥",
  quotas: "修改平台额度", reset_quota: "重置平台用量", attributes: "修改自定义字段", batch_limits: "批量改限额", batch_disable: "批量停用",
  attribute_create: "新增自定义字段", attribute_update: "修改自定义字段", attribute_delete: "删除自定义字段", attribute_order: "调整字段顺序",
}

const FIELDS: Record<string, string> = {
  email: "邮箱", username: "用户名", notes: "备注", role: "角色", status: "状态", concurrency: "并发数", rpm_limit: "每分钟请求数",
  allowed_groups: "授权分组", restrict_public_groups: "限制公开分组", group: "分组", key: "密钥", balance: "余额", amount: "金额",
  attribute: "字段", users: "用户",
}

/** 一条修改写成一两句话 */
export function describeLine(line: ChangeLine, groups: SiteGroup[], attributes: AttributeDef[] = []): string[] {
  const groupName = (id: unknown) => (!id || id === "0" ? "未分组" : groups.find((g) => g.id === Number(id))?.name ?? `分组 #${id}`)
  const label = FIELDS[line.field] ?? line.field
  const change = (before: string, after: string) => [`${label}：${before} → ${after}`]
  switch (line.field) {
    case "password": return ["重新设置了密码"]
    case "reset_usage": return ["清零限速用量"]
    case "role": return change(line.before === "admin" ? "管理员" : "普通用户", line.after === "admin" ? "管理员" : "普通用户")
    case "status": return change(line.before === "active" ? "正常" : "已停用", line.after === "active" ? "正常" : "已停用")
    case "restrict_public_groups": return [line.after ? "公开分组改为只能用勾选的" : "公开分组改为都能用"]
    case "amount": return [usd(line.after as number)]
    case "balance": return [line.after == null ? `删除时余额 ${usd(line.before as number)}` : `初始余额 ${usd(line.after as number)}`]
    case "group": return change(groupName(line.before), groupName(line.after))
    case "users": return [`${(line.after as unknown[])?.length ?? 0} 个用户：${((line.after as unknown[]) ?? []).slice(0, 10).map((id) => `#${id}`).join("、")}${((line.after as unknown[])?.length ?? 0) > 10 ? " 等" : ""}`]
    case "window": return [`${platformName(String(line.before))} 的${WINDOWS.find(([w]) => w === line.after)?.[1] ?? ""}用量清零`]
    case "allowed_groups": {
      const before = (line.before as number[] | null) ?? []
      const after = (line.after as number[] | null) ?? []
      const out: string[] = []
      const added = after.filter((id) => !before.includes(id))
      const removed = before.filter((id) => !after.includes(id))
      if (added.length > 0) out.push(`授权 ${added.map(groupName).join("、")}`)
      if (removed.length > 0) out.push(`取消授权 ${removed.map(groupName).join("、")}`)
      return out
    }
    case "group_rates": {
      const before = (line.before ?? {}) as Record<string, number | null>
      return Object.entries((line.after ?? {}) as Record<string, number | null>).map(([id, rate]) =>
        `${groupName(id)} 专属倍率：${before[id] ?? "无"} → ${rate ?? "无"}`)
    }
    case "quotas": {
      const rows = (line.after as Partial<QuotaRow>[] | null) ?? []
      if (rows.length === 0) return ["全部平台不限额"]
      return rows.map((q) => `${platformName(q.platform ?? "")}：${WINDOWS.filter(([w]) => q[`${w}_limit_usd`] != null).map(([w, name]) => `${name} ${usd(q[`${w}_limit_usd`])}`).join("，")}`)
    }
    case "attributes":
      return Object.entries((line.after ?? {}) as Record<string, string>).map(([id, v]) => {
        const def = attributes.find((a) => a.id === Number(id))
        return `${def?.name ?? `字段 #${id}`}：${(def ? attributeText(def, v) : v) || "清空"}`
      })
  }
  if (line.before === undefined) return [`${label}：${line.after || line.after === 0 ? String(line.after) : "空"}`]
  return change(line.before === "" ? "空" : String(line.before), line.after === "" ? "空" : String(line.after ?? 0))
}
