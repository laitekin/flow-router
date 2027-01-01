/**
 * API response shapes for the Flow-Router backend.
 * Keep in sync with backend/storage/*.go and backend/api/*.go.
 */

export type ChannelType = "newapi" | "sub2api"

export type CredentialMode = "password" | "token"

export type RechargeMultiplierMode = "divide" | "multiply"

export type NotificationChannelType =
  | "telegram"
  | "webhook"
  | "email"
  | "wecom"
  | "dingtalk"
  | "feishu"
  | "serverchan3"

export type CaptchaProviderType =
  | "capsolver"
  | "2captcha"
  | "anticaptcha"
  | "yescaptcha"

export type MonitorJob = "login" | "balance" | "rates"

export type NotificationEvent =
  | "balance_low"
  | "balance_critical"
  | "balance_exhausted"
  | "balance_recovered"
  | "rate_changed"
  | "rate_structure_changed"
  | "rate_added"
  | "rate_removed"
  | "announcement"
  | "login_failed"
  | "captcha_failed"
  | "monitor_failed"
  | "subscription_daily_remaining_low"
  | "subscription_weekly_remaining_low"
  | "subscription_monthly_remaining_low"
  | "subscription_expiring"
  | "cache_write"
  | "line_degraded"
  | "line_recovered"

/** GET /sub2api/cache-writes/summary：还没处理的大缓存写 */
export interface CacheWriteSummary { count: number; users: number; amount: number; latest_id: number }

export type BalanceAlertLevel = "ok" | "warn" | "critical" | "exhausted"

/** GET /balance-alerts：余额分级提醒状态 */
export interface BalanceAlertStatus {
  subject_kind: "channel" | "provider"
  subject_id: number
  name: string
  level: BalanceAlertLevel
  level_since: string
  last_sent_level?: string
  last_sent_at?: string
  last_balance?: number
  /** 每小时消耗（与余额同单位） */
  burn_per_hour?: number
  /** 预计可用小时数；无消耗时为空 */
  runway_hours?: number
  reason?: string
  exhausted_at?: string
  recharge_at?: string
  snooze_until?: string
  recharge_url?: string
  /** 近 24h 有网关流量 */
  in_use: boolean
  budget_amount?: number
  budget_set_at?: string
  budget_remaining?: number
  budget_threshold?: number
}

export interface Channel {
  id: number
  name: string
  type: ChannelType
  site_url: string
  username: string
  sort_order: number
  user_id?: string
  credential_mode: CredentialMode
  login_extra_params: string
  turnstile_enabled: boolean
  ignore_announcements: boolean
  subscription_enabled: boolean
  proxy_enabled: boolean
  captcha_config_id?: number | null
  balance_threshold: number
  /** 余额提醒里的充值链接；空则 NewAPI 默认 /console/topup */
  recharge_url?: string
  recharge_multiplier?: number | null
  recharge_multiplier_mode: RechargeMultiplierMode
  monitor_enabled: boolean
  only_created_key_groups_enabled: boolean
  last_balance?: number | null
  last_balance_at?: string | null
  today_cost?: number | null
  total_cost?: number | null
  last_error?: string
  created_at: string
  updated_at: string
}

export interface ChannelPage {
  items: Channel[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface CaptchaConfig {
  id: number
  name: string
  type: CaptchaProviderType
  endpoint?: string
  extra?: string
  enabled: boolean
  proxy_enabled: boolean
  last_balance?: number | null
  balance_unit?: string
  balance_at?: string | null
  balance_error?: string
  created_at: string
  updated_at: string
}

export interface RateSnapshot {
  id: number
  channel_id: number
  remote_group_id?: number | null
  model_name: string
  description?: string
  ratio: number
  completion_ratio: number
  first_seen_at: string
  last_seen_at: string
}

export interface RateChangeLog {
  id: number
  channel_id: number
  model_name: string
  old_ratio: number | null
  new_ratio: number
  old_completion_ratio?: number | null
  new_completion_ratio?: number
  changed_at: string
}

export interface RateChangeLogPage {
  items: RateChangeLog[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface BalanceSnapshot {
  id: number
  channel_id: number
  balance: number
  sampled_at: string
}

export interface NotificationSubscription {
  channel_ids: number[]
  mode: "all" | "groups"
  groups?: string[]
  events?: NotificationEvent[]
}

export interface NotificationChannel {
  id: number
  name: string
  type: NotificationChannelType
  enabled: boolean
  proxy_enabled: boolean
  subscriptions?: string
  created_at: string
  updated_at: string
}

export interface NotificationLog {
  id: number
  channel_id: number
  upstream_channel_id?: number
  channel_name?: string
  channel_type?: string
  event: NotificationEvent
  subject: string
  body: string
  success: boolean
  error_message?: string
  sent_at: string
}

export interface UpstreamAnnouncement {
  id: number
  channel_id: number
  source_key: string
  title?: string
  content: string
  type?: string
  link?: string
  published_at?: string | null
  source_updated_at?: string | null
  first_seen_at: string
}

export interface MonitorLog {
  id: number
  channel_id: number
  job: MonitorJob
  success: boolean
  error_message?: string
  duration_ms: number
  started_at: string
  finished_at: string
}

export interface DashboardLowest {
  channel_id: number
  name: string
  balance: number | null
}

export interface DashboardChannelStat {
  id: number
  name: string
  type: string
  monitor_enabled: boolean
  last_balance?: number | null
  today_cost?: number | null
  total_cost?: number | null
  last_error?: string
}

export interface DashboardSummary {
  total_channels: number
  active_channels: number
  failed_channels: number
  total_balance: number
  today_total_cost: number
  total_cost: number
  lowest_balance: DashboardLowest | null
  channels: DashboardChannelStat[]
  recent_rate_changes: RateChangeLog[]
}

export interface BalanceTrendPoint {
  day: string
  balance: number
}

export interface CostTrendPoint {
  day: string
  cost: number
}

export interface SystemAuthConfig {
  enabled: boolean
  username: string
  password: string
  tokenSecret: string
  sessionTTLHours: number
}

export interface AppConfig {
  title: string
  notificationPrefix: string
}

export interface SystemSchedulerRetentionConfig {
  cron: string
  monitorLogsDays: number
  balanceSnapshotsDays: number
  notificationLogsDays: number
  announcementsDays: number
}

export interface SystemSchedulerConfig {
  balanceCron: string
  rateCron: string
  concurrency: number
  retention: SystemSchedulerRetentionConfig
}

export interface SystemNotificationsConfig {
  minChangePct: number
  balanceLowCooldownMinutes: number
  subscriptionDailyRemainingThresholdPct: number
  subscriptionWeeklyRemainingThresholdPct: number
  subscriptionMonthlyRemainingThresholdPct: number
  subscriptionExpiryThresholdHours: number
  subscriptionAlertCooldownMinutes: number
  sendMaxAttempts: number
  balanceRunwayWarnHours: number
  balanceRunwayCriticalHours: number
  balanceAlertWarnRepeatMinutes: number
  balanceAlertCriticalRepeatMinutes: number
  balanceAlertExhaustedRepeatMinutes: number
  balanceRunwayAllChannels: boolean
  balanceAutoReleaseOnRecharge: boolean
  balanceUrgentScanMinutes: number
}

export interface SystemProxyConfig {
  enabled: boolean
  versionCheckEnabled: boolean
  protocol: "http" | "https" | "socks5"
  host: string
  port: number
  username: string
  password: string
}

export interface SystemUpstreamConfig {
  timeoutSeconds: number
  userAgent: string
}

/** 网关运行时参数（设置页可改，Apply 后立即生效） */
export interface SystemGatewayConfig {
  tempPauseSeconds: number
  forwardTimeoutSeconds: number
  modelsCacheTTLSeconds: number
  maxFailoverSwitches: number
  routeBatchConcurrency: number
  usageErrorBodyBytes: number
  usageErrorMsgRunes: number
  usageErrorHeaderValueRunes: number
  usageErrorHeadersJSONBytes: number
  streamKeepaliveSeconds: number
  streamIdleTimeoutSeconds: number
  streamMaxLineBytes: number
  firstTokenMaxTimeoutSeconds: number
}

export interface SystemConfig {
  app: AppConfig
  auth: SystemAuthConfig
  scheduler: SystemSchedulerConfig
  notifications: SystemNotificationsConfig
  proxy: SystemProxyConfig
  upstream: SystemUpstreamConfig
  gateway: SystemGatewayConfig
}

export interface SystemConfigResponse {
  config_path: string
  config: SystemConfig
}

export interface AppVersion {
  name: string
  title: string
  version: string
  latest_version?: string
  update_available?: boolean
  repo_url?: string
  release_url?: string
  update_error?: string
}

export interface ApplyConfigResult {
  applied_sections: string[]
  message: string
}

export interface ChannelRedeemResult {
  message: string
  type: string
  value: number
  new_balance?: number
  new_concurrency?: number
  group_name?: string
  validity_days?: number
}

/** 上游卖兑换码的店铺 */
export interface ChannelShop {
  title: string
  url: string
  /** false：对方禁止嵌入，只能新开标签页 */
  embeddable: boolean
}

export type RechargePaymentMethod = "alipay" | "wxpay"
export type SubscriptionPaymentMethod =
  | "balance"
  | "alipay"
  | "wxpay"
  | "stripe"
  | "creem"
  | "waffo_pancake"
  | string

export interface ChannelRechargeMethod {
  type: RechargePaymentMethod
  name: string
  min_amount: number
  max_amount: number
}

export interface ChannelRechargeInfo {
  amount_label: string
  amount_step: number
  min_amount: number
  max_amount: number
  preset_amounts: number[]
  help_text?: string
  help_image_url?: string
  alipay_force_qrcode: boolean
  methods: ChannelRechargeMethod[]
}

export interface ChannelRechargeLaunch {
  mode: "qrcode" | "redirect" | "form" | "success"
  qr_code?: string
  pay_url?: string
  form_action?: string
  form_fields?: Record<string, string>
  expires_at?: string
}

export interface ChannelSubscriptionMethod {
  type: SubscriptionPaymentMethod
  name: string
}

export interface ChannelSubscriptionPlan {
  id: string
  name: string
  description?: string
  price: number
  currency?: string
  validity?: string
  group_name?: string
  quota?: number
  daily_limit_usd?: number | null
  weekly_limit_usd?: number | null
  monthly_limit_usd?: number | null
  features?: string[]
  payment_methods?: string[]
}

export interface ChannelSubscriptionInfo {
  plans: ChannelSubscriptionPlan[]
  methods: ChannelSubscriptionMethod[]
}

export type ChannelSubscriptionLaunch = ChannelRechargeLaunch

export interface ChannelSubscriptionUsageWindow {
  limit_usd: number
  used_usd: number
  remaining_usd: number
  remaining_percent: number
  used_percent: number
  window_start?: string | null
  resets_at?: string | null
  resets_in_seconds: number
}

export interface ChannelSubscriptionUsage {
  id: number
  group_id: number
  group_name: string
  status: string
  starts_at?: string | null
  expires_at?: string | null
  expires_in_days: number
  daily?: ChannelSubscriptionUsageWindow | null
  weekly?: ChannelSubscriptionUsageWindow | null
  monthly?: ChannelSubscriptionUsageWindow | null
}

export interface ChannelSubscriptionUsageInfo {
  items: ChannelSubscriptionUsage[]
}

export type ChannelAPIKeyStatus = "active" | "disabled" | "expired" | "quota_exhausted" | "unknown"

export interface ChannelAPIKey {
  id: number
  key: string
  name: string
  status: ChannelAPIKeyStatus | string
  group?: string
  group_name?: string
  group_description?: string
  group_ratio: number
  group_id?: number | null
  quota: number
  quota_used: number
  unlimited_quota: boolean
  expired_time: number
  expires_at?: string | null
  created_at?: string | null
  updated_at?: string | null
  last_used_at?: string | null
  allow_ips?: string
  ip_whitelist?: string[]
  ip_blacklist?: string[]
  model_limits_enabled: boolean
  model_limits?: string
  cross_group_retry: boolean
  rate_limit_5h: number
  rate_limit_1d: number
  rate_limit_7d: number
  usage_5h: number
  usage_1d: number
  usage_7d: number
}

export interface ChannelAPIKeyPage {
  items: ChannelAPIKey[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface NotificationLogPage {
  items: NotificationLog[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface UpstreamAnnouncementPage {
  items: UpstreamAnnouncement[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface ChannelAPIKeyGroup {
  id?: number | null
  name: string
  description?: string
  ratio: number
}

export interface ChannelAPIKeyReveal {
  key: string
}

// ---------- Gateway ----------

export type GatewayKeyStatus = "active" | "disabled"
export type GatewayGroupStatus = "active" | "disabled"
/** 路由先后：按倍率（asc / desc），或手动排序（manual，在接线台拖动调整） */
export type GatewayRateSortDirection = "asc" | "desc" | "manual"
export type GatewayRateConvertMode = "raw" | "multiply_100" | "divide_100" | "custom"
export type GatewayModelsMode = "auto" | "manual" | "hybrid"
export type GatewayServiceTier = "all" | "priority" | "flex"
export type GatewayServiceTierAction = "filter" | "passthrough" | "block" | "force_priority"
export type GatewayServiceTierKeyScope = "all" | "selected"

export interface GatewayServiceTierRule {
  tier: GatewayServiceTier
  action: GatewayServiceTierAction
  key_scope?: GatewayServiceTierKeyScope
  key_ids?: number[]
  /** 仅兼容旧版单 Key 规则；新规则请使用 key_ids。 */
  key_id?: number
  /** 仅兼容旧版按用户邮箱保存的规则。 */
  user_email?: string
  models?: string[]
}

export interface GatewaySystemPromptRule {
  enabled: boolean
  text: string
  override: boolean
  key_scope: "all" | "selected"
  key_ids: number[]
}
/** 上游协议：auto / OpenAI Chat / OpenAI Responses / Anthropic；openai 为 chat 历史别名 */
export type GatewayUpstreamProtocol =
  | "auto"
  | "openai"
  | "openai_chat"
  | "openai_responses"
  | "anthropic"

export interface GatewayGroup {
  id: number
  name: string
  description?: string
  /** 侧栏排序，越小越靠前 */
  position?: number
  status: GatewayGroupStatus
  rate_sort_direction: GatewayRateSortDirection
  /**
   * 渠道分组价格倍率重排：开启后，倍率扫描结束时按源分组实时倍率
   * 重写路由顺序与账号计费倍率。
   */
  rate_resort_enabled?: boolean
  model_mapping?: string
  models_json?: string
  models_mode: GatewayModelsMode
  service_tier_rules_json?: string
  system_prompt_rules_json?: string
  /** 重试总开关：关闭则失败直接回显，不重试不顺延 */
  retry_enabled?: boolean
  /** 同一路由额外重试次数（不含首次） */
  retry_count?: number
  /** 是否顺延下一条路由 */
  failover_enabled?: boolean
  /** 顺延次数（首条之后最多再换几条） */
  failover_max?: number
  /**
   * 4xx 也走重试/顺延。默认 false：仅网络错误、429、5xx；
   * 开启后 400/401/403/404 等 4xx 同样会重试与顺延（429 始终可顺延）。
   */
  failover_on_4xx?: boolean
  /** 明确余额不足是否顺延；关闭优先于通用 4xx 顺延。 */
  balance_failover_enabled?: boolean
  /** 余额不足初始冷却（秒）；0=不新增冷却。 */
  balance_cooldown_seconds?: number
  /** 余额不足连续失败冷却上限（秒）。 */
  balance_cooldown_max_seconds?: number
  /** 失败冷却秒数，0=不冷却 */
  cooldown_seconds?: number
  /**
   * 首字/首字节超时（秒）。0=关闭；≥1 时超过该时间未收到首字节则主动断开并走重试/顺延。
   * 可能增加计费（上游已计费却换路由再请求）。
   */
  first_token_timeout_sec?: number
  /**
   * 组级统一 User-Agent。路由 user_agent_mode=group 时使用；
   * 转发 / 模型测试 / 拉模型渠道共用。
   */
  user_agent?: string
  created_at: string
  updated_at: string
}

export interface GatewayKey {
  id: number
  group_id: number
  name: string
  key_prefix: string
  status: GatewayKeyStatus
  quota: number
  quota_used: number
  ip_whitelist?: string
  ip_blacklist?: string
  last_used_at?: string | null
  created_at: string
  updated_at: string
}

export interface GatewayKeyCreateResult {
  key: GatewayKey
  secret: string
}

/** monitor = 监控渠道；provider = 直连 BaseURL+Key */
export type GatewayRouteSourceKind = "monitor" | "provider"

export interface GatewayProvider {
  id: number
  name: string
  base_url: string
  api_key_hint: string
  upstream_protocol: GatewayUpstreamProtocol
  default_billing_rate: number
  auth_style?: string
  enabled: boolean
  /** 与监控渠道一致：全局代理开启且本开关打开时，转发走系统代理 */
  proxy_enabled?: boolean
  extra_headers?: string
  notes?: string
  /** 直连渠道预算（与网关账户侧费用同单位）；剩余 = 预算 − 登记后网关记录的费用 */
  budget_amount?: number | null
  budget_set_at?: string | null
  budget_threshold?: number
  recharge_url?: string
  created_at: string
  updated_at: string
}

/** 路由 User-Agent：透传客户端 / 用组 UA / 路由自定义 */
export type GatewayUserAgentMode = "passthrough" | "group" | "custom"

export interface GatewayProviderPage {
  items: GatewayProvider[]
  total: number
  page: number
  page_size: number
  pages: number
}

/** 插件的生效范围：all 全部请求，group 网关组，provider 直连渠道，monitor 同步渠道 */
export interface GatewayPluginBinding {
  kind: "all" | "group" | GatewayRouteSourceKind
  id?: number
}

export type GatewayPluginHook = "admit" | "request" | "response" | "stream" | "done"

export type GatewayPluginValue = string | number | boolean

export interface GatewayPluginConfigField {
  key: string
  label: string
  description?: string
  type: "string" | "text" | "number" | "boolean" | "select"
  options?: string[]
  required?: boolean
  secret?: boolean
}

export interface GatewayPluginManifest {
  id: string
  name: string
  version: string
  description: string
  author?: string
  hooks: GatewayPluginHook[]
  protocols?: string[]
  network?: string[]
  config?: GatewayPluginConfigField[]
}

/** 按上游的检查结果，从当前实例启动起算 */
export interface GatewayPluginUpstreamStats {
  kind: string
  id: number
  checked: number
  affected: number
  changed_events: number
  clean_streak: number
  last_affected_at?: string
}

export interface GatewayPlugin extends GatewayPluginManifest {
  builtin: boolean
  revision_id?: number
  enabled: boolean
  bindings: GatewayPluginBinding[]
  values: Record<string, GatewayPluginValue>
  secrets_set: string[]
  load_error?: string
  stats: {
    calls: number
    changed: number
    failures: number
    last_used_at?: string
    last_error?: string
    last_error_at?: string
    paused_until?: string
  }
  upstreams: GatewayPluginUpstreamStats[]
  logs: { at: string; text: string }[]
}

export interface GatewayPluginCheck extends GatewayPluginManifest {
  tests: number
  current_version?: string
  enabled: boolean
  new_network: string[]
}

export interface GatewayPluginRevision {
  id: number
  version: string
  sha256: string
  source?: string
  created_at: string
}

export interface GatewayProviderOption {
  id: number
  name: string
  base_url: string
  api_key_hint: string
  upstream_protocol: GatewayUpstreamProtocol
  default_billing_rate: number
  enabled: boolean
}

export interface GatewayRoute {
  id: number
  gateway_group_id: number
  position: number
  source_kind?: GatewayRouteSourceKind
  source_channel_id: number
  gateway_provider_id?: number
  source_group_id?: number | null
  source_group_name?: string
  weight: number
  rate_convert_mode: GatewayRateConvertMode
  rate_convert_value: number
  billing_rate_multiplier: number
  enabled: boolean
  model_mapping?: string
  upstream_protocol: GatewayUpstreamProtocol
  concurrency: number
  /** 透传 / 组 UA / 自定义；默认透传 */
  user_agent_mode?: GatewayUserAgentMode
  /** mode=custom 时的 User-Agent；转发/模型测试/拉模型共用 */
  user_agent_custom?: string
  source_api_key_id: number
  source_api_key_name: string
  temp_unschedulable_until?: string | null
  temp_unschedulable_reason?: string
  /** 最近一次触发暂停的失败请求时间 */
  temp_unschedulable_at?: string | null
  /** 最近一次触发暂停的网关 request_id（与使用记录关联） */
  temp_unschedulable_request_id?: string
  created_at: string
  updated_at: string
}

export interface GatewayModelSource {
  route_id?: number
  channel_id: number
  channel_name?: string
  source_group_id?: number | null
  source_group_name?: string
}

export interface GatewayModelListItem {
  id: string
  source: "sync" | "custom" | "catalog"
  channel_ids?: number[]
  sources?: GatewayModelSource[]
}

export interface GatewayModelPreviewItem {
  id: string
  channel_ids?: number[]
  sources?: GatewayModelSource[]
}

/** 单条路由拉取 /v1/models 的结果（失败不影响其他路由） */
export interface GatewayModelRoutePull {
  route_id: number
  source_kind: string
  label: string
  ok: boolean
  skipped: boolean
  model_count: number
  error?: string
  skip_reason?: string
}

export interface GatewayModelPreviewResponse {
  items: GatewayModelPreviewItem[]
  routes?: GatewayModelRoutePull[]
}

export interface GatewayCatalogModel {
  model_name: string
  description?: string
  icon?: string
  tags?: string
  vendor_name?: string
  status: number
}

export interface GatewayCatalogSyncResult {
  group: GatewayGroup
  model_ids: string[]
  route_ids: number[]
  model_count: number
  mode_changed: boolean
  models_mode: GatewayModelsMode
}

export interface GatewayModelTestResult {
  route_id: number
  channel_id: number
  channel_name?: string
  source_group_id?: number | null
  source_group_name?: string
  label: string
  requested_model: string
  upstream_model: string
  upstream_path?: string
  ok: boolean
  status_code: number
  /** 首字耗时：探测走流式，拿到第一个字节就算这条路通（跟客户端的真实体感同一个口径） */
  latency_ms: number
  error?: string
}

/** 路由当前仍生效的冷却（GET /gateway/groups/:id/route-cooldowns） */
export interface GatewayRouteCooldownState {
  route_id: number
  /** 普通失败触发的路由暂停 */
  pause_until?: string
  /** 余额不足触发的密钥冷却；端点+凭据相同的路由共享 */
  credential?: {
    until: string
    failures: number
    reason: string
    request_id?: string
    last_failure_at: string
    trigger_route_id?: number
  }
  /** 该路由上单个模型的冷却 */
  models?: {
    model: string
    until: string
    failures: number
    reason?: string
    request_id?: string
  }[]
}

/** POST /gateway/routes/:id/release-cooldown：先测试，成功后才解除 */
export interface GatewayReleaseCooldownResult {
  released: boolean
  tests: GatewayModelTestResult[]
  cleared_pause: boolean
  cleared_credential: boolean
  cleared_models?: string[]
  remaining?: GatewayRouteCooldownState
}

export interface GatewayModelSyncRouteResult {
  route_id: number
  source_kind: string
  channel_id?: number
  channel_name?: string
  provider_id?: number
  provider_name?: string
  label: string
  ok: boolean
  skipped: boolean
  model_count: number
  error?: string
  skip_reason?: string
}

export interface GatewayModelSyncResult {
  group: GatewayGroup
  model_count: number
  routes: GatewayModelSyncRouteResult[]
  ok_count: number
  fail_count: number
  skip_count: number
}

export interface GatewayEnsureKeyRouteResult {
  route_id: number
  source_kind: string
  channel_id?: number
  channel_name?: string
  provider_id?: number
  provider_name?: string
  label: string
  key_name?: string
  ok: boolean
  skipped: boolean
  error?: string
  skip_reason?: string
}

export interface GatewayEnsureKeysResult {
  items: GatewayRoute[]
  routes: GatewayEnsureKeyRouteResult[]
  ok_count: number
  fail_count: number
  skip_count: number
}

export interface GatewayModelTestResponse {
  items: GatewayModelTestResult[]
  ok_count: number
  total: number
  all_ok: boolean
}

export interface GatewayProbeMessage {
  role: "system" | "user" | "assistant"
  content: string
}

export interface GatewayProbeRound {
  label: string
  messages: GatewayProbeMessage[]
}

export interface GatewayProbeRequest {
  model: string
  route_id: number
  /** image = /v1/images/generations；auto 下生图模型自动走 image */
  protocol: "auto" | "chat" | "responses" | "image"
  /** 生图尺寸，如 1024x1024；仅 image 使用 */
  image_size?: string
  /** gpt-image 系生图参数；仅 image 使用 */
  image_options?: GatewayImageOptions
  rounds: GatewayProbeRound[]
  interval_sec: number
  max_tokens: number
  temperature: number | null
  reasoning: "default" | "off" | "low" | "medium" | "high"
  timeout_sec: number
  continue_on_error: boolean
}

export interface GatewayImageOptions {
  quality?: "auto" | "low" | "medium" | "high" | "xhigh" | "max"
  background?: "auto" | "opaque" | "transparent"
  output_format?: "png" | "jpeg" | "webp" | "gif" | "svg"
  output_compression?: number
  n?: number
  moderation?: "auto" | "low"
  frame_count?: number
  frame_duration_ms?: number
}

/** 上游回报的实际出图参数与用量（gpt-image 系） */
export interface GatewayImageInfo {
  size?: string
  quality?: string
  output_format?: string
  background?: string
  input_text_tokens?: number
  input_image_tokens?: number
  output_image_tokens?: number
  output_text_tokens?: number
  bytes?: number[]
}

export interface GatewayProbeSample {
  round: number
  label: string
  ok: boolean
  status_code: number
  input_tokens: number | null
  cached_tokens: number | null
  token_hit_rate: number | null
  output_tokens: number | null
  reasoning_tokens: number | null
  first_token_ms: number | null
  first_text_ms: number | null
  duration_ms: number
  output_tps: number | null
  text: string
  text_truncated?: boolean
  reasoning_chars: number
  finish_reason?: string
  error?: string
  /** 生图返回的图片（URL 或 data URI）；超出回传上限的项为空串 */
  images?: string[]
  images_truncated?: boolean
  image_info?: GatewayImageInfo
}

export interface GatewayProbeEvent {
  stage: "started" | "waiting" | "requesting" | "sample" | "done" | "error"
  route_id?: number
  label?: string
  upstream_model?: string
  upstream_path?: string
  protocol?: string
  total?: number
  round?: number
  wait_ms?: number
  sample?: GatewayProbeSample
  error?: string
}

export interface GatewayUsageLog {
  id: number
  gateway_group_id: number
  gateway_key_id: number
  route_id: number
  channel_id: number
  gateway_provider_id?: number
  provider_name?: string
  request_id: string
  /** 同一 request_id 下第几次尝试（从 1 起） */
  attempt?: number
  /** primary | retry | failover */
  attempt_kind?: string
  /** 本条失败触发的冷却截止 */
  cooldown_until?: string | null
  requested_model: string
  upstream_model?: string
  model_mapping_chain?: string
  inbound_endpoint?: string
  upstream_endpoint?: string
  inbound_protocol?: string
  upstream_protocol?: string
  protocol_converted?: boolean
  request_type: number
  service_tier?: string
  reasoning_effort?: string
  billing_mode?: string
  /** 不含缓存的新鲜输入（sub2api 互斥桶） */
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  cache_creation_5m_tokens?: number
  cache_creation_1h_tokens?: number
  image_output_tokens?: number
  /** 推理 token（含在 output 计费内，仅展示） */
  reasoning_tokens?: number
  input_cost: number
  output_cost: number
  cache_creation_cost: number
  cache_read_cost: number
  image_output_cost?: number
  total_cost: number
  actual_cost: number
  account_stats_cost?: number
  rate_multiplier: number
  billing_rate_multiplier: number
  account_rate_multiplier?: number
  /** 请求当时上游分组的真实倍率；旧记录和找不到源分组时没有 */
  source_ratio?: number | null
  stream: boolean
  status_code: number
  success: boolean
  /** 短摘要 */
  error_message?: string
  /** transport | http | config | internal */
  error_type?: string
  /** 人类可读详情（含 method/url/status） */
  error_detail?: string
  upstream_url?: string
  /** 上游原始错误 body（截断） */
  upstream_error_body?: string
  /** 上游响应头 JSON（脱敏） */
  upstream_error_headers?: string
  duration_ms: number
  first_token_ms?: number | null
  ip_address?: string
  user_agent?: string
  created_at: string
  /** 列表 enrich 字段 */
  gateway_key_name?: string
  gateway_group_name?: string
  channel_name?: string
  source_group_name?: string
  source_api_key_name?: string
  /** 列表省略了上游错误 body / header 等大字段时，标记还有可展开的详情（按 id 补拉） */
  has_error_payload?: boolean
}

export interface GatewayUsagePage {
  items: GatewayUsageLog[]
  total: number
  page: number
  page_size: number
  pages: number
  sum_cost: number
}

export interface GatewayUsageStats {
  total_requests: number
  success_count: number
  error_count: number
  total_input_tokens: number
  total_output_tokens: number
  total_cache_creation_tokens: number
  total_cache_read_tokens: number
  total_tokens: number
  total_cost: number
  total_actual_cost: number
  average_duration_ms: number
  /** 近 5 分钟平均每分钟请求数 */
  rpm?: number
  /** 近 5 分钟平均每分钟 Token 数（input+output） */
  tpm?: number
  endpoints: { endpoint: string; requests: number }[]
}

export type GatewayDispatchWindow = "1m" | "5m" | "30m" | "1h" | "4h" | "8h" | "12h" | "24h"

export interface GatewayDispatchStatsRoute {
  route_id: number
  route_name: string
  provider_name?: string
  source_api_key_name?: string
  source_group_name?: string
  billing_rate_multiplier?: number
  route_available?: boolean
  total_attempts: number
  failed_attempts: number
  failure_rate: number
  first_token_samples: number
  average_first_token_ms: number | null
}

export interface GatewayDispatchStatsGroup {
  gateway_group_id: number
  gateway_group_name: string
  routes: GatewayDispatchStatsRoute[]
}

export interface GatewayDispatchStats {
  window: GatewayDispatchWindow
  from: string
  to: string
  groups: GatewayDispatchStatsGroup[]
}

export type DispatchTrendMetric = "ttft" | "quality" | "throughput"
export type DispatchTrendAggregation = "p50" | "p90" | "p95" | "avg" | "max" | "final_error" | "failover_trigger" | "failover_recovery" | "rpm" | "requests"

export interface GatewayDispatchTrendPoint {
  timestamp: string
  ttft_p50: number
  ttft_p90: number
  ttft_p95: number
  ttft_avg: number
  ttft_max: number
  final_error_rate: number
  failover_trigger_rate: number
  failover_recovery_rate: number
  requests: number
  rpm: number
}

export interface GatewayDispatchTrendRoute {
  route_id: number
  route_name: string
  provider_name?: string
  points: GatewayDispatchTrendPoint[]
}

export interface GatewayDispatchTrendGroup {
  gateway_group_id: number
  gateway_group_name: string
  points: GatewayDispatchTrendPoint[]
  routes: GatewayDispatchTrendRoute[]
}

export interface GatewayDispatchErrorCode {
  status_code: number
  label: string
  count: number
}

export interface GatewayDispatchErrorCategory {
  error_type: string
  label: string
  count: number
  codes: GatewayDispatchErrorCode[]
}

/**
 * 错误按「要不要人工介入」分级，不是按 HTTP 状态码也不是按用户影响面：
 * P0 需人工处理（认证失效 / 欠费 / 分组被删 / 配置写错，放着永远不会自愈）
 * P1 上游抖动（5xx / 429 / 超时 / 传输错，可能自愈但要盯着）
 * P2 噪声（客户端主动断开或取消，通常不用管）
 */
export interface GatewayDispatchSeverityCounts {
  p0: number
  p1: number
  p2: number
}

export type DispatchHealth = "action" | "watch" | "ok"

/** 桑基图的一个节点。name 用 id 保证唯一（同一条路由在不同跳是不同节点，否则会成环）。 */
export interface GatewayDispatchFlowNode {
  id: string
  label: string
  /** root | gateway | route | overflow | outcome */
  kind: string
  depth: number
  value: number
  gateway_group_id?: number
  route_id?: number
  /** 路由节点在第几跳，1 = 首发 */
  hop?: number
  /** false = 路由已删除，只剩历史日志，不提供跳转（路由节点必有此字段） */
  alive?: boolean
  /** 终点节点的结局：direct | recovered | failed */
  outcome?: string
}

export interface GatewayDispatchFlowLink {
  source: string
  target: string
  value: number
  /** true = 这股流量是上一跳失败之后转走的 */
  failed: boolean
}

export interface GatewayDispatchFlow {
  from: string
  to: string
  /** all = 按网关分流；gateway = 下钻到该网关内部按跳数分流 */
  scope: "all" | "gateway"
  gateway_group_id?: number
  gateway_group_name?: string
  requests: number
  attempts: number
  /** 窗口内实际出现过的最深跳数（可能超过图上铺开的跳数） */
  max_hops: number
  nodes: GatewayDispatchFlowNode[]
  links: GatewayDispatchFlowLink[]
  /** 窗口内有流量的网关清单，不受下钻过滤影响——下钻后还要靠它画切换 tag */
  gateways: GatewayDispatchFlowGateway[]
  /** 按「顺延次数」分组的完整路径（节点 id / "source|target" 连线 key），只在
   *  scope=gateway 时非空；用来给「顺延次数」按钮做原地高亮，不用为高亮重新拉数据 */
  highlights: GatewayDispatchFlowHighlight[]
}

export interface GatewayDispatchFlowHighlight {
  /** 这条链一共顺延了几次：总尝试数－1，含同路由重试 */
  failovers: number
  /** 这一组有多少条链。图上线宽是"这条边总共多少请求"，高亮只改深浅不改粗细，
   *  所以要把真实条数标出来，免得把"走过这条路"读成"这么多流量走了这条路" */
  requests: number
  node_ids: string[]
  /** 格式 "source|target"，跟 link.source + "|" + link.target 对应 */
  link_keys: string[]
}

export interface GatewayDispatchFlowGateway {
  gateway_group_id: number
  name: string
  requests: number
}

export interface GatewayDispatchErrorSample {
  message: string
  /** 0/1/2 对应 P0/P1/P2，按处理紧急度分级 */
  severity: number
  error_type: string
  status_code: number
  count: number
  last_seen: string
}

/**
 * 总体 / 网关 / 路由三层共用的统计口径。
 * requests / final_failed / error_rate / recovered_requests 是请求链口径；
 * attempts / failed_attempts / attempt_error_rate 及 categories、samples 是尝试口径。
 * 路由层没有「最终失败」概念（顺延后可能由别的路由收尾），只有尝试口径有意义。
 */
export interface GatewayDispatchErrorScope {
  requests: number
  final_failed: number
  error_rate: number
  recovered_requests: number
  attempts: number
  failed_attempts: number
  attempt_error_rate: number
  severity: GatewayDispatchSeverityCounts
  categories: GatewayDispatchErrorCategory[]
  samples: GatewayDispatchErrorSample[]
}

export interface GatewayDispatchErrorRoute extends GatewayDispatchErrorScope {
  route_id: number
  route_name: string
  provider_name?: string
}

export interface GatewayDispatchErrorGroup extends GatewayDispatchErrorScope {
  gateway_group_id: number
  gateway_group_name: string
  routes: GatewayDispatchErrorRoute[]
}

export interface GatewayDispatchErrors extends GatewayDispatchErrorScope {
  from: string
  to: string
  groups: GatewayDispatchErrorGroup[]
}

export interface GatewayDispatchTrends {
  from: string
  to: string
  bucket: string
  groups: GatewayDispatchTrendGroup[]
}

/** 使用记录模型下拉：后端按 requested_model 聚合 */
export interface GatewayUsageModelOption {
  model: string
  count: number
}

export interface ModelPriceOverride {
  id: number
  model_name: string
  billing_mode: "token" | "per_request" | "image" | "video"
  input_price_per_token: number
  output_price_per_token: number
  cache_creation_price_per_token: number
  cache_read_price_per_token: number
  per_request_price: number
  pricing_tiers_json: string
  image_price_1k: number
  image_price_2k: number
  image_price_4k: number
  video_price_480p: number
  video_price_720p: number
  video_price_1080p: number
  enabled: boolean
  created_at: string
  updated_at: string
}

/** 内置默认价（只读），字段与覆盖表 per-token 一致 */
export interface ModelDefaultPrice {
  model_name: string
  input_price_per_token: number
  output_price_per_token: number
  cache_creation_price_per_token: number
  cache_read_price_per_token: number
}

/** 时间窗内用量汇总：组 / 密钥按请求计（重试只算一次），路由 / 直连渠道按尝试计 */
export interface GatewayUsageStat {
  requests: number
  success: number
  cost: number
  tokens: number
  avg_duration_ms: number
  avg_first_token_ms?: number | null
  last_at?: string | null
}

export interface GatewayUsageSummary {
  from: string
  to: string
  /** key 为实体 id（JSON 对象键是字符串） */
  groups: Record<string, GatewayUsageStat>
  keys: Record<string, GatewayUsageStat>
  routes: Record<string, GatewayUsageStat>
  providers: Record<string, GatewayUsageStat>
  /** 监控渠道；滚动发布期间旧后端没有这个字段 */
  channels?: Record<string, GatewayUsageStat>
}

// ---------- 快速导入 / 分组目录 ----------

/** 站点公开接口识别结果（POST /channels/detect） */
export interface ChannelSiteInfo {
  type: ChannelType
  site_name?: string
  version?: string
  turnstile_enabled: boolean
  registration_enabled: boolean
  password_login_enabled: boolean
  oauth_providers?: string[]
}

export interface ChannelDetectResult {
  site_url: string
  site?: ChannelSiteInfo | null
  /** 识别失败原因（仍会返回规范化后的 site_url） */
  error?: string
}

/** 分组下的一个模型。价格为分组倍率 = 1 时的基础价（USD）。 */
export interface CatalogModel {
  name: string
  platform?: string
  input_per_mtok?: number | null
  output_per_mtok?: number | null
  per_request?: number | null
}

/** 一个分组 = 上游的一个价格档 + 能用的模型。 */
export interface GroupCatalog {
  id?: number | null
  name: string
  description?: string
  ratio: number
  platform?: string
  subscription_type?: string
  models: CatalogModel[]
  /** false = 上游没公开分组模型清单（不是 0 个模型） */
  models_known: boolean
}

/** POST /channels/preview */
export interface ChannelPreviewResult {
  ticket: string
  ticket_expires_at: string
  site_url: string
  user_id?: string
  balance?: number | null
  balance_error?: string
  groups: GroupCatalog[]
  groups_error?: string
}

/** 你自己运营的 sub2api。管理员密钥只存在后端，不会返回。 */
export interface Sub2APISite {
  base_url: string
  created_at: string
  updated_at: string
}

export interface Sub2APIVendor {
  key: string
  label: string
  model_count: number
}

export interface Sub2APIGroup {
  id: number
  name: string
  platform: string
  active: boolean
  is_exclusive: boolean
  rate_multiplier: number
  accounts: number
  /** 其中没有限定模型的账号数 */
  open_accounts: number
  allowlist: boolean
  model_count: number
  unpriced_count: number
}

/** 模型在一个分组里的实付价（已乘倍率），单位是每 token；unit_price 是每次。 */
export interface Sub2APIOffer {
  group_id: number
  billing_mode?: string
  /** 在这个分组里能不能调用 */
  listed: boolean
  /** 有账号配置了这个模型 */
  supported: boolean
  priced: boolean
  override: boolean
  input_price: number | null
  output_price: number | null
  unit_price: number | null
  /** 分组自己定的缓存价；沿用默认价时为空 */
  cache_read_price?: number | null
  cache_write_price?: number | null
}

export interface Sub2APIModel {
  name: string
  vendor: string
  listed: boolean
  offers: Sub2APIOffer[]
}

export interface Sub2APIOverview {
  synced_at: string
  error?: string
  vendors: Sub2APIVendor[]
  groups: Sub2APIGroup[]
  models: Sub2APIModel[]
}

export interface Sub2APIPlanLine {
  title: string
  before?: string
  after: string
}

/** 写入 sub2api 之前的预览。 */
export interface Sub2APIPlan {
  fingerprint: string
  groups: { group_id: number; name: string; lines: Sub2APIPlanLine[]; warnings: string[] }[]
}

export interface Sub2APIChange {
  id: number
  status: "pending" | "applied" | "partial" | "failed" | "reverted"
  error?: string
  reverts_id?: number
  created_at: string
  groups: { group_id: number; name: string; lines: Sub2APIPlanLine[]; done: boolean }[]
}

/** 毛利率范围，0.2 表示 20%；low 对应最贵的线路。 */
export interface Sub2APIMargin {
  low: number
  high: number
  /** 没有官方价，按同系列的价格估的 */
  guess: boolean
}

/** 金额单位是元。利润 = revenue − unknown − cost。 */
export interface Sub2APIProfitLine {
  requests: number
  revenue: number
  /** 收入里不知道成本的部分，不算进利润 */
  unknown: number
  cost: number
  /** 成本里只能估算的部分 */
  guessed: number
  input_tokens: number
  output_tokens: number
  cache_read_tokens: number
  cache_creation_tokens: number
  /** 乘分组倍率之前的标准价，美元额度 */
  list_credits: number
  /** 实际扣用户的额度，美元 */
  paid_credits: number
}

export interface Sub2APIProfitModel extends Sub2APIProfitLine {
  name: string
  now: Sub2APIMargin | null
}

export interface Sub2APIProfitGroup extends Sub2APIProfitModel {
  id: number
  active: boolean
  models: Sub2APIProfitModel[]
}

export interface Sub2APIProfit {
  from: string
  to: string
  synced_at: string
  credit_price: number
  total: Sub2APIProfitLine
  groups: Sub2APIProfitGroup[]
}

export interface Sub2APICostSource {
  account_id: number
  kind: "gateway" | "upstream" | "rate"
  gateway_key_id?: number
  channel_id?: number
  source_group?: string
  rate?: number
}

export interface Sub2APICostSettings {
  credit_price: number
  sources: Sub2APICostSource[]
  accounts: { id: number; name: string; groups: string[] }[]
  keys: { id: number; name: string; group_name: string }[]
  upstreams: { channel_id: number; channel_name: string; group: string; ratio: number }[]
}
