# Flow-Router 侧边栏布局重构与独立渠道详情页实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 将 `flow-router` 前端重构为对标 `sub2api` 的固定可折叠侧边栏布局，拆解首页与 `/gateway` 的多层嵌套，上线默认表格视图的 `/channels` 渠道列表页与全宽 5-Tab `/channels/:id` 渠道详情工作区，并打通渠道与网关组双向跳转。

**Architecture:** 纯前端重构（不改动后端）。以 `AppSidebar` + 动态 `AppHeader` 重建 `AppShell`，通过扁平化路由将原首页 4 块与 `/gateway` 4 大 Tab 拆分为独立页面；通过将既有重型弹窗组件（`ChannelAPIKeysDialog`、`ChannelRechargeDialog`、`ChannelRedeemDialog`、`ChannelFormDialog`、`ChannelGroupsDialog`）的核心内容抽离为可嵌入式 Panel（原 Dialog 降级为薄包装）实现零业务回归；新增单渠道余额趋势与网关路由反查视图。

**Tech Stack:** React 19、TypeScript 5.7、Vite 6、React Router DOM v7、Tailwind CSS v4、Radix UI / shadcn/ui（含已安装的 `components/ui/sidebar.tsx`）、Recharts、Lucide Icons、Sonner、Node `--test --experimental-strip-types`。

**Design Spec:** [`docs/superpowers/specs/2026-12-23-sidebar-layout-channel-detail-design.md`](../specs/2026-12-23-sidebar-layout-channel-detail-design.md)
**Issue:** [`laitekin/flow-router#20`](https://github.com/laitekin/flow-router/issues/20)

---

### Task 1: 导航配置、旧路由重定向纯函数与测试

**Files:**
- Create: `frontend/lib/navigation.ts`
- Create: `frontend/lib/navigation.test.ts`

- [ ] **Step 1: Write failing tests for navigation & legacy redirects**

  在 `frontend/lib/navigation.test.ts` 编写单元测试，覆盖：
  - `resolveRouteMeta("/")`、`resolveRouteMeta("/channels")`、`resolveRouteMeta("/channels/17")`、`resolveRouteMeta("/channels/rates")`、`resolveRouteMeta("/gateway/groups")`、`resolveRouteMeta("/providers")` 返回准确的 `title`、`description` 与 `activeNavPath`（注意 `/channels/17` 的 `activeNavPath` 应为 `/channels`，而 `/channels/rates` 的 `activeNavPath` 应为 `/channels/rates`）。
  - `resolveLegacyGatewayRedirect("")` → `"/gateway/groups"`。
  - `resolveLegacyGatewayRedirect("?group=2&route=11")` → `"/gateway/groups?group=2&route=11"`。
  - `resolveLegacyGatewayRedirect("?tab=usage&usage_group=2&usage_result=chain_failed")` → `"/gateway/usage?usage_group=2&usage_result=chain_failed"`（去掉 `tab`）。
  - `resolveLegacyGatewayRedirect("?tab=providers")` → `"/providers"`。
  - `resolveLegacyGatewayRedirect("?tab=prices")` → `"/gateway/prices"`。

- [ ] **Step 2: Run the focused test and verify it fails**

  ```bash
  cd frontend && node --test --experimental-strip-types lib/navigation.test.ts
  ```
  Expected: 失败，提示 `navigation.ts` 不存在。

- [ ] **Step 3: Implement `frontend/lib/navigation.ts`**

  定义：
  - `NAV_GROUPS`：4 个侧边栏分组常量（`监控总览` / `上游管理` / `请求网关` / `系统`），每项含 `to`、`label`、`icon`（或图标 key）、`badgeKey?: "channelAlerts"`。
  - `resolveRouteMeta(pathname: string): { title: string; description: string; activeNavPath: string; isChannelDetail?: boolean }`。
  - `resolveLegacyGatewayRedirect(search: string): string`。
  - `SIDEBAR_COLLAPSED_STORAGE_KEY = "flow-router:sidebar-collapsed"`。

- [ ] **Step 4: Run test and verify it passes**

  ```bash
  cd frontend && node --test --experimental-strip-types lib/navigation.test.ts
  ```
  Expected: PASS。

- [ ] **Step 5: Commit**

  ```bash
  git add frontend/lib/navigation.ts frontend/lib/navigation.test.ts
  git commit -m "feat(ui): add sidebar navigation schema and legacy route resolver"
  ```

---

### Task 2: 渠道筛选/排序/路由反查纯函数与新增查询 Hooks

**Files:**
- Create: `frontend/components/monitor/channel-list-utils.ts`
- Create: `frontend/components/monitor/channel-list-utils.test.ts`
- Create: `frontend/components/monitor/channel-detail-utils.ts`
- Create: `frontend/components/monitor/channel-detail-utils.test.ts`
- Modify: `frontend/lib/queries.ts`

- [ ] **Step 1: Write failing tests for channel list & detail utilities**

  - `channel-list-utils.test.ts` 覆盖：
    - `channelStatusOf(channel, alertLevel)`：`last_error` → `"failed"`，`last_balance == null` → `"idle"`，低于 `balance_threshold` 或 `alertLevel !== "ok"` → `"low"`，其余 `"healthy"`。
    - `countAttentionChannels(channels, alertsByKey)`：准确统计 `failed` + `low` 渠道数量（已暂停监控且无告警的渠道不误计）。
    - `filterAndSortChannels(channels, opts)`：关键词搜索（不区分大小写匹配 `name`/`site_url`/`username`/`last_error`）、状态筛选（`all`/`attention`/`healthy`/`paused`）、类型筛选（`all`/`sub2api`/`newapi`）、排序（`default`/`balance_asc`/`today_cost_desc`/`runway_asc`/`name_asc`，空值始终沉底）。
    - `buildChannelRouteRefMap(groups, routesByGroup)`：正确按 `source_channel_id` 聚合路由引用，忽略直连渠道（`gateway_provider_id > 0`），返回各渠道被哪些网关组引用以及启用/总数。
  - `channel-detail-utils.test.ts` 覆盖：
    - `parseChannelDetailTab(raw)`：白名单 `overview | catalog | keys | billing | config`，非法或空值回退 `"overview"`。
    - `normalizeBalanceHistory(items)`：按 `sampled_at` 升序排列、过滤非法时间或 `NaN` 余额、保留合理顺序。

- [ ] **Step 2: Run the focused tests and verify they fail**

  ```bash
  cd frontend && node --test --experimental-strip-types \
    components/monitor/channel-list-utils.test.ts \
    components/monitor/channel-detail-utils.test.ts
  ```
  Expected: 失败（文件未创建）。

- [ ] **Step 3: Implement `channel-list-utils.ts` and `channel-detail-utils.ts`**

  按测试契约实现纯函数；统一导出 `CHANNELS_VIEW_STORAGE_KEY = "flow-router:channels-view"`、`ChannelDetailTab`、`ChannelRouteRef` 等类型，避免与 `channel-cards.tsx` 重复定义 `statusOf`。

- [ ] **Step 4: Add missing query hooks in `frontend/lib/queries.ts`**

  复用现有 `useApi` 与 `fetchShared` 新增：
  - `useChannel(channelID: number | null)` → `/channels/${channelID}`
  - `useChannelBalanceHistory(channelID: number | null, limit = 100)` → `/channels/${channelID}/balance-history?limit=${limit}`
  - `useGatewayGroups()` → `/gateway/groups`
  - `useGatewayUsageSummary()` → `/gateway/stats/summary`
  - `useChannelGatewayReferences(enabled = true)`：基于 `useGatewayGroups()` 并行调用 `fetchShared<GatewayRoute[]>("/gateway/groups/${g.id}/routes", ...)` 并用 `buildChannelRouteRefMap` 返回 `{ byChannel, loading, refetch }`。
    - 注意：不要调用 `/gateway/groups/${g.id}` 取 routes，后端仅 `/gateway/groups/${g.id}/routes` 返回路由列表。

- [ ] **Step 5: Run tests and verify they pass**

  ```bash
  cd frontend && node --test --experimental-strip-types \
    components/monitor/channel-list-utils.test.ts \
    components/monitor/channel-detail-utils.test.ts
  ```
  Expected: PASS。

- [ ] **Step 6: Commit**

  ```bash
  git add frontend/components/monitor/channel-list-utils.ts \
    frontend/components/monitor/channel-list-utils.test.ts \
    frontend/components/monitor/channel-detail-utils.ts \
    frontend/components/monitor/channel-detail-utils.test.ts \
    frontend/lib/queries.ts
  git commit -m "feat(monitor): add channel list/detail utilities and query hooks"
  ```

---

### Task 3: 重建 `AppSidebar` + `AppHeader` + `AppShell` 全局侧边栏外壳

**Files:**
- Create: `frontend/components/layout/app-sidebar.tsx`
- Create: `frontend/components/layout/app-header.tsx`
- Modify: `frontend/components/app-shell.tsx`
- Modify: `frontend/app/globals.css`
- Modify: `frontend/lib/add-channel-context.tsx`

- [ ] **Step 1: Implement `AppSidebar` aligned with `sub2api`**

  在 `frontend/components/layout/app-sidebar.tsx` 实现：
  - 桌面端固定左侧边栏（`fixed inset-y-0 left-0 z-30`），宽度在 `w-60` 与 `w-16` 之间平滑切换；移动端 `< lg` 默认 `-translate-x-full`，打开时滑入并配 `bg-black/50` 遮罩。
  - 顶部 Brand 区：复用 `Activity` 品牌图标 + `appTitle` + 可点击检测更新的版本号及新版本外链（从原 `MonitorHeader` 迁入）。
  - 导航区：渲染 `NAV_GROUPS` 4 个分组；使用 `resolveRouteMeta(location.pathname).activeNavPath` 判断高亮（`bg-brand/10 text-brand font-medium`）；在「上游渠道」项旁通过 `useChannels()` + `useBalanceAlerts()` + `countAttentionChannels` 展示异常数字角标；折叠态下包裹 `Tooltip` 显示标题。
  - 底部固定区：主题切换按钮（`useTheme()`）+ 展开/收起按钮。

- [ ] **Step 2: Implement dynamic `AppHeader`**

  在 `frontend/components/layout/app-header.tsx` 实现：
  - `sticky top-0 z-20 h-14 border-b border-border bg-background/90 backdrop-blur-md`。
  - 左侧：移动端汉堡菜单按钮（触发 `onOpenMobile`）+ 动态页面标题/副标题（在 `/channels/:id` 展示面包屑 `上游渠道 / {channelName}`，可从 `useChannels()` 匹配名称）。
  - 右侧：上次采集时间 + 全局刷新按钮（复用原 `MonitorHeader` 的 `lastCollectedAt` 逻辑）+ `+ 导入渠道` 快捷按钮 + 告警图标按钮（带异常红点，跳 `/alerts`）+ GitHub 链接 + 退出登录按钮。

- [ ] **Step 3: Refactor `AppShell` and refine canvas surface in `globals.css`**

  - `AppShell` 维护 `collapsed`（读/写 `localStorage["flow-router:sidebar-collapsed"]`）与 `mobileOpen`（路由切换时自动关闭）。
  - 右侧主容器 `lg:pl-60` / `lg:pl-16` 过渡，浅色画布背景采用 `bg-muted/30 dark:bg-background`，`<main>` 保留 `mx-auto max-w-[120rem] space-y-4 px-3 py-4 sm:px-6 sm:py-5 lg:px-8`。
  - 移除 `AppShell` 中废弃的 `DockBar` 引用（若不再被其他位置引用可保留文件或清理死代码，先 grep 确认）。
  - 在 `AddChannelProvider` 中允许 `ChannelImportDialog` 单渠道导入成功后接收可选回调（例如 Toast 带「查看详情」按钮跳转 `/channels/${created.id}`）。

- [ ] **Step 4: Lint & build sanity check**

  ```bash
  pnpm --dir frontend lint && pnpm --dir frontend build
  ```
  Expected: 零 lint 错误，构建成功。

- [ ] **Step 5: Commit**

  ```bash
  git add frontend/components/layout/app-sidebar.tsx \
    frontend/components/layout/app-header.tsx \
    frontend/components/app-shell.tsx \
    frontend/app/globals.css \
    frontend/lib/add-channel-context.tsx
  git commit -m "feat(ui): introduce collapsible sidebar shell and dynamic app header"
  ```

---

### Task 4: 抽取可复用渠道面板（解除 5 个重型弹窗耦合）

**Files:**
- Modify: `frontend/components/monitor/channel-api-keys-dialog.tsx`
- Modify: `frontend/components/monitor/channel-recharge-dialog.tsx`
- Modify: `frontend/components/monitor/channel-redeem-dialog.tsx`
- Modify: `frontend/components/monitor/channel-form-dialog.tsx`
- Modify: `frontend/components/monitor/channel-groups-dialog.tsx`

> 核心策略：每个文件导出一个无 `Dialog` 外壳的独立 `*Panel` / `*Form` 组件供页面全宽挂载，原有 `*Dialog` 保持原有 Props 签名并通过调用该 Panel 作为薄包装，确保不破坏任何已有引用点。

- [ ] **Step 1: Export `ChannelAPIKeysPanel` from `channel-api-keys-dialog.tsx`**

  抽取 `ChannelAPIKeysPanel({ channel, initialAction, embedded })`：
  - `embedded = true` 时去除 `DialogHeader`/`DialogContent` 限宽与 `max-h` 裁剪，列表表格全宽展示；新建/编辑/迁移子表单仍可使用内联卡片或局部抽屉/弹窗。
  - `ChannelAPIKeysDialog` 直接包一层 `<Dialog>` 渲染 `<ChannelAPIKeysPanel />`。

- [ ] **Step 2: Export `ChannelRechargePanel` & `ChannelRedeemPanel`**

  - `channel-recharge-dialog.tsx` 导出 `ChannelRechargePanel({ channel, embedded })`，全宽平铺充值金额、支付方式、二维码区域、订阅套餐与订阅额度进度。
  - `channel-redeem-dialog.tsx` 导出 `ChannelRedeemPanel({ channel, onSuccess })`，可在详情页右侧卡片内直接提交兑换码。

- [ ] **Step 3: Export `ChannelConfigForm` from `channel-form-dialog.tsx`**

  - 抽取 `ChannelConfigForm({ channel, onSaved, embedded })`：
    - `embedded = true` 时以 4 个清晰分段卡片排布（基本信息与站点、登录凭据与模式、代理与人机打码、监控阈值与充值倍率），追踪 `isDirty`，底部展示「保存配置 / 还原修改」按钮条，保存成功触发 `toast.success("已保存渠道配置")` + `refresh()`。
    - `ChannelFormDialog`（新增手动渠道向导）继续复用该表单，零逻辑重复。

- [ ] **Step 4: Export `ChannelRatesBrowser` from `channel-groups-dialog.tsx`**

  - 抽取 `ChannelRatesBrowser({ channels, embedded, onOpenChannel, onOpenCatalog, onAPIKeyAction })`：
    - `embedded = true` 时取消 `max-h-[58vh]` 滚动盒限制，列表自然跟随页面滚动；渠道标题可点击触发 `onOpenChannel(channel)`。

- [ ] **Step 5: Verify lint & build**

  ```bash
  pnpm --dir frontend lint && pnpm --dir frontend build
  ```
  Expected: PASS。

- [ ] **Step 6: Commit**

  ```bash
  git add frontend/components/monitor/channel-api-keys-dialog.tsx \
    frontend/components/monitor/channel-recharge-dialog.tsx \
    frontend/components/monitor/channel-redeem-dialog.tsx \
    frontend/components/monitor/channel-form-dialog.tsx \
    frontend/components/monitor/channel-groups-dialog.tsx
  git commit -m "refactor(monitor): extract embeddable panels from channel dialogs"
  ```

---

### Task 5: 实现上游渠道列表页 `/channels` 与跨渠道比价页 `/channels/rates`

**Files:**
- Create: `frontend/app/channels-page.tsx`
- Create: `frontend/app/channel-rates-page.tsx`
- Create: `frontend/components/monitor/channel-table.tsx`
- Modify: `frontend/components/monitor/channel-cards.tsx`（增强支持受控筛选数据、点击标题进详情、移除冗余弹窗）

- [ ] **Step 1: Implement `ChannelTable` (`frontend/components/monitor/channel-table.tsx`)**

  对标 `sub2api` `AccountsView.vue` 的高密度表格：
  - 列：勾选框、渠道（名称链接 `/channels/:id` + 类型徽章 + 外链 + 错误摘要）、状态徽章、余额 & 可用天数、今日/累计消费、分组倍率（最低倍率 + 分组数）、关联网关数（悬停展示组名）、最近采集、操作（`详情`、`同步`、`更多` 下拉菜单含测试登录/密钥/充值/启停监控/清空登录/删除）。
  - 表格外层提供 `overflow-x-auto` 容器，行内支持展开 `SyncProgressStrip`（仅同步中或失败时显示）。

- [ ] **Step 2: Implement `ChannelsPage` (`frontend/app/channels-page.tsx`)**

  - 读取 `useChannels()`、`useBalanceAlerts()`、`useChannelGatewayReferences()`，支持 URL 初始筛选（如 `/channels?status=attention`）。
  - 工具栏：搜索框、状态快捷 Chips（带计数）、类型筛选、排序下拉、视图切换（`表格` 默认 / `卡片`，同步 `localStorage["flow-router:channels-view"]`）、`全量同步`、`导入渠道`。
  - 批量操作条：勾选多行后浮现，支持批量同步选中、批量暂停监控、批量恢复监控、清空选择。
  - 前端分页栏（基于筛选排序后结果，表格默认每页 30，卡片默认每页 12）。

- [ ] **Step 3: Implement `ChannelRatesPage` (`frontend/app/channel-rates-page.tsx`)**

  - 全宽渲染 `<ChannelRatesBrowser embedded />`。
  - `onOpenChannel` → `navigate(\`/channels/${channel.id}\`)`
  - `onOpenCatalog` → `navigate(\`/channels/${channel.id}?tab=catalog\`)`
  - `onAPIKeyAction(channel, rate, type)` → `navigate(\`/channels/${channel.id}?tab=keys&action=${type}&group_id=${rate.remote_group_id ?? ""}&group_name=${encodeURIComponent(rate.model_name)}\`)`

- [ ] **Step 4: Lint & build check**

  ```bash
  pnpm --dir frontend lint && pnpm --dir frontend build
  ```
  Expected: PASS。

- [ ] **Step 5: Commit**

  ```bash
  git add frontend/app/channels-page.tsx \
    frontend/app/channel-rates-page.tsx \
    frontend/components/monitor/channel-table.tsx \
    frontend/components/monitor/channel-cards.tsx
  git commit -m "feat(monitor): build channels list page with table/card toggle and rates page"
  ```

---

### Task 6: 实现独立渠道详情工作区 `/channels/:id`

**Files:**
- Create: `frontend/app/channel-detail-page.tsx`
- Create: `frontend/components/monitor/channel-balance-chart.tsx`
- Create: `frontend/components/monitor/channel-gateway-routes-card.tsx`
- Create: `frontend/components/monitor/channel-overview-tab.tsx`
- Create: `frontend/components/monitor/channel-catalog-tab.tsx`

- [ ] **Step 1: Build `ChannelBalanceChart` (`channel-balance-chart.tsx`)**

  - 接收 `channelID: number`，调用 `useChannelBalanceHistory(channelID, 100)` 与 `normalizeBalanceHistory`。
  - 使用 `recharts` `<ResponsiveContainer>` + `<LineChart>` 渲染余额走势，复用 `BalanceOverview` 的语义色与 Tooltip 风格；无快照时显示清晰空状态。

- [ ] **Step 2: Build `ChannelGatewayRoutesCard` (`channel-gateway-routes-card.tsx`)**

  - 展示该渠道被哪些网关组引用（网关组名 + 状态、上游分组名、计费倍率、权重、路由启用/冷却态、24h 用量摘要）。
  - 点击每行按钮直达 `/gateway/groups?group=${ref.group.id}&route=${ref.route.id}&tab=routes`；若未被任何网关组引用，显示空状态 + 「去网关组配置」链接。

- [ ] **Step 3: Build `ChannelOverviewTab` and `ChannelCatalogTab`**

  - `ChannelOverviewTab`：上方 2 列布局（左：余额趋势折线图；右：单渠道倍率变动 `useRateChanges(1, 20, channel.id)`），下方全宽渲染 `ChannelGatewayRoutesCard`；若 `channel.type === "sub2api" && channel.subscription_enabled`，叠加渲染 `ChannelSubscriptionUsageSummary`。
  - `ChannelCatalogTab`：调用 `GET /api/channels/${channel.id}/catalog`，全宽展示 `GroupCatalogView`（不设弹窗高度上限），顶部带刷新按钮，行内提供「去此分组建密钥」快捷跳转到 `?tab=keys&action=create&...`。

- [ ] **Step 4: Build `ChannelDetailPage` (`frontend/app/channel-detail-page.tsx`)**

  - 解析 `:id` 与 `?tab=`（`parseChannelDetailTab`）；非法或不存在的 ID 渲染友好 404 卡片并返回 `/channels`。
  - **顶部摘要头**：
    - 渠道快速切换器（下拉选择其他渠道并保持当前 `?tab=`）；
    - 状态/类型徽章、站点外链、`同步`、`测试登录`、`暂停/恢复监控`、`更多`（清空登录信息、删除并跳回 `/channels`）；
    - 内联 `SyncProgressStrip` 与 `last_error` 提示条；
    - 5 列 KPI 条（当前余额、今日/累计消费、预计可用 Runway + `BalanceAlertActions`、阈值/状态、关联网关数）。
  - **5 个全宽 Tab**：
    - `overview` → `<ChannelOverviewTab />`
    - `catalog` → `<ChannelCatalogTab />`
    - `keys` → `<ChannelAPIKeysPanel embedded initialAction={...从 URL query 解析} />`
    - `billing` → 左右双栏 `<ChannelRechargePanel embedded />` + `<ChannelRedeemPanel />`
    - `config` → `<ChannelConfigForm embedded channel={channel} />`

- [ ] **Step 5: Lint & build check**

  ```bash
  pnpm --dir frontend lint && pnpm --dir frontend build
  ```
  Expected: PASS。

- [ ] **Step 6: Commit**

  ```bash
  git add frontend/app/channel-detail-page.tsx \
    frontend/components/monitor/channel-balance-chart.tsx \
    frontend/components/monitor/channel-gateway-routes-card.tsx \
    frontend/components/monitor/channel-overview-tab.tsx \
    frontend/components/monitor/channel-catalog-tab.tsx
  git commit -m "feat(monitor): add dedicated channel detail workspace (/channels/:id)"
  ```

---

### Task 7: 拆分请求网关 4 大模块、更新首页与调度/告警页并接入双向跳转

**Files:**
- Modify: `frontend/components/gateway/gateway-page.tsx`（支持 `section?: "groups" | "providers" | "usage" | "prices"` 独立挂载模式或拆分为 4 个独立页面组件）
- Modify: `frontend/components/gateway/routes-panel.tsx`（路由行增加渠道直达链接 `/channels/:id` + 余额悬浮提示）
- Create: `frontend/app/dispatch-page.tsx`
- Create: `frontend/app/alerts-page.tsx`
- Create: `frontend/app/providers-page.tsx`
- Create: `frontend/app/gateway-groups-page.tsx`
- Create: `frontend/app/gateway-usage-page.tsx`
- Create: `frontend/app/gateway-prices-page.tsx`
- Modify: `frontend/app/page.tsx`（精简为纯仪表盘）
- Modify: `frontend/app/settings-page.tsx`（支持 `?tab=system|notifications|captcha` URL 同步）
- Modify: `frontend/components/monitor/dispatch-health-utils.ts`
- Modify: `frontend/components/monitor/dispatch-health-utils.test.ts`
- Modify: `frontend/src/main.tsx`

- [ ] **Step 1: Decouple gateway views cleanly**

  - `GatewayPage` 拆解或支持按独立模块渲染，去掉最外层 `TabsList`（`网关组 / 直连渠道 / 使用记录 / 价格覆盖`）：
    - `GatewayGroupsPage`（`/gateway/groups`）：只保留左侧 `GroupsSidebar` + 右侧单组 6 子 Tab，并将 `selectedGroupID` 和 `configTab` 双向同步到 URL query（`?group=&tab=`）。
    - `ProvidersPage`（`/providers`）：独立挂载 `GatewayProvidersPanel` + `useGatewayUsageSummary()`。
    - `GatewayUsagePage`（`/gateway/usage`）：独立挂载 `UsagePanel` 与全部筛选逻辑，直接读取 `?usage_group=&usage_result=&usage_from=&usage_to=`。
    - `GatewayPricesPage`（`/gateway/prices`）：独立挂载 `PricesPanel` + `DefaultsPriceDialog`。
  - 注意检查原 `GatewayPage` 中的 `useEffect` 按需加载逻辑，确保进入 `/gateway/usage` 时不拉取无用的组路由数据，进入 `/gateway/groups` 时不拉取重型使用记录表。

- [ ] **Step 2: Wire clickable channel link in `RoutesPanel`**

  在 `frontend/components/gateway/routes-panel.tsx` 中，当路由类型为监控渠道且 `chId > 0` 时，在来源列渠道选择框右侧增加紧凑 `<Link to={\`/channels/${chId}\`}>` 图标按钮（Tooltip 展示「打开渠道详情」与当前余额/状态，若列表已传 `channelList` 含余额信息可直接展示）。

- [ ] **Step 3: Create `DispatchPage`, `AlertsPage`, and slim down `DashboardPage`**

  - `DispatchPage`（`/dispatch`）：全宽渲染 `<DispatchHealthPanel />`。
  - `AlertsPage`（`/alerts`）：全屏并排或分段切换展示 `<AlertFeed />` 与 `<UpstreamAnnouncements />`（传 `fullHeight` 取消固定 `lg:h-100` 裁剪）。
  - `DashboardPage`（`/`）：渲染 `<OverviewPanel />` + 异常/低余额渠道快捷聚焦卡片（有异常时显示，点击跳 `/channels/:id` 或 `/channels?status=attention`）+ `<BottomPanels />`（头部「查看更多」支持跳 `/alerts`）。

- [ ] **Step 4: Update `dispatch-health-utils.ts`, tests, and `frontend/src/main.tsx`**

  - 更新 `dispatchRoutePath` → `/gateway/groups?group=...&route=...&tab=routes`，`dispatchUsagePath` → `/gateway/usage?...`，同步更新 `dispatch-health-utils.test.ts`。
  - 在 `frontend/src/main.tsx` 注册全部新路由及兼容旧路由重定向（`/gateway` 使用 `resolveLegacyGatewayRedirect(location.search)` 重定向；`/captcha` → `/settings?tab=captcha`；`/notifications` → `/settings?tab=notifications`）。

- [ ] **Step 5: Run all unit tests, lint, and build**

  ```bash
  cd frontend && node --test --experimental-strip-types \
    lib/*.test.ts components/monitor/*.test.ts components/gateway/*.test.ts
  pnpm --dir frontend lint && pnpm --dir frontend build
  ```
  Expected: 全部单元测试 PASS，零 lint 错误，Vite 生产构建成功。

- [ ] **Step 6: Commit**

  ```bash
  git add frontend/
  git commit -m "feat(ui): split gateway/dashboard routes and link channels with gateway routes"
  ```

---

### Task 8: 全量验收与视觉检查

**Files:**
- Optional polish fixes only.

- [ ] **Step 1: Full automated check suite**

  ```bash
  cd frontend && node --test --experimental-strip-types \
    lib/*.test.ts components/monitor/*.test.ts components/gateway/*.test.ts
  pnpm --dir frontend lint
  pnpm --dir frontend build
  ```

- [ ] **Step 2: Visual & responsive verification (Desktop 1440px + Mobile 375px, Light + Dark)**

  启动本地前端开发服务器（可连本地 mock 或后端），逐项验证：
  1. 侧边栏桌面展开/折叠（刷新后保持状态）与 375px 移动端抽屉。
  2. `/` 仪表盘、` /dispatch` 桑基图点击节点跳转 `/gateway/groups` 与 `/gateway/usage` 正常生效。
  3. `/channels` 默认表格视图与卡片视图切换（刷新保留）、搜索/状态/类型/排序与批量操作。
  4. `/channels/:id` 顶部渠道快速切换器 + 5 个 Tab（概览余额折线图与关联路由跳转、分组与模型、API 密钥全宽表、充值二维码与兑换双栏、连接与配置表单）。
  5. `/channels/rates` 比价页点击「建密钥」「迁入」自动跳入对应 `/channels/:id?tab=keys&...`。
  6. 旧链接 `/gateway?tab=usage&...`、`/gateway?group=1&route=2`、`/captcha`、`/notifications` 均正确重定向。
  7. 亮色与暗色模式无硬编码白底/黑字、无横向溢出。

- [ ] **Step 3: Polish commit & open implementation PR**

  如视觉检查发现细节问题，提交 `fix(ui): polish sidebar layout and channel detail spacing`，并在 PR 描述中附上桌面/移动端亮暗色截图与 `Closes #20`。
