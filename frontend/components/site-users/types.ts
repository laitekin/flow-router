// sub2api 用户管理的数据，字段名与 sub2api 接口一致

export interface SiteSubscription {
  id: number
  group_id: number
  status: string
  expires_at: string | null
  group?: { name: string } | null
}

export interface SiteUser {
  id: number
  email: string
  username: string
  notes: string
  role: "admin" | "user"
  status: "active" | "disabled"
  balance: number
  frozen_balance?: number
  concurrency: number
  current_concurrency?: number
  rpm_limit?: number
  allowed_groups: number[] | null
  restrict_public_groups?: boolean
  group_rates?: Record<string, number> | null
  subscriptions?: SiteSubscription[] | null
  last_active_at?: string | null
  last_used_at?: string | null
  created_at: string
}

export interface SiteGroup {
  id: number
  name: string
  platform: string
  active: boolean
  is_exclusive: boolean
  subscription: boolean
  rate_multiplier: number
}

export interface Paged<T> { items: T[]; total: number }

export interface UserUsage {
  today_actual_cost: number
  total_actual_cost: number
  by_platform?: { platform: string; today_actual_cost: number; total_actual_cost: number }[]
}

export type AttributeType = "text" | "textarea" | "number" | "email" | "url" | "date" | "select" | "multi_select"

export interface AttributeDef {
  id: number
  key: string
  name: string
  description: string
  type: AttributeType
  options: { value: string; label: string }[] | null
  required: boolean
  placeholder: string
  enabled: boolean
}

export interface SiteKey {
  id: number
  name: string
  key: string
  status: string
  group_id: number | null
  quota?: number
  quota_used?: number
  usage_5h?: number
  usage_1d?: number
  usage_7d?: number
  rate_limit_5h?: number
  rate_limit_1d?: number
  rate_limit_7d?: number
  last_used_at?: string | null
  created_at: string
}

export type QuotaWindow = "daily" | "weekly" | "monthly"
export type QuotaRow = { platform: string } & Record<`${QuotaWindow}_limit_usd`, number | null> & Record<`${QuotaWindow}_usage_usd`, number>

export interface BalanceRecord {
  id: number
  type: string
  value: number
  used_at: string | null
  created_at: string
  validity_days: number
  notes: string
  group?: { name: string } | null
}

export interface ChangeLine { field: string; before?: unknown; after?: unknown }
export interface UserChange {
  id: number
  action: string
  user_id: number
  user_email: string
  error?: string
  created_at: string
  lines: ChangeLine[]
}
