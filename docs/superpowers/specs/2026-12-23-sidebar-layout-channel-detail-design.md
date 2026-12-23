# Flow-Router 侧边栏布局重构与独立渠道详情页设计

> 关联 Issue：[`laitekin/flow-router#20`](https://github.com/laitekin/flow-router/issues/20)
> 适用范围：纯前端改造（`frontend/`），不修改后端数据库 Schema 或 HTTP API 契约。

---

## 1. 背景与问题诊断

当前 `flow-router` 前端由顶栏 3 入口（`概览 /`、`请求网关 /gateway`、`系统设置 /settings`）与少量巨型页面组成，与配套的 `sub2api` 管理后台（固定可折叠左侧边栏 + 顶部动态标题栏 + 独立列表/工作区页面）差异明显，在日常多渠道运维中存在四个结构性痛点：

1. **首页过载（`frontend/app/page.tsx`）**：将 `OverviewPanel`（KPI + 7 日趋势 + 倍率变动）、`DispatchHealthPanel`（请求流向桑基图）、`ChannelCards`（9 张/页分页卡片）、`BottomPanels`（告警动态 + 上游公告）四类完全不同的运维域垂直堆叠在同一滚动页，首屏与定位效率低。
2. **网关页三层导航嵌套（`frontend/components/gateway/gateway-page.tsx`，2,170 行）**：单路由 `/gateway` 内依次嵌套「顶部 4 大 Tab（网关组 / 直连渠道 / 使用记录 / 价格覆盖）→ 左侧 `GroupsSidebar` → 右侧 6 个子 Tab」，主内容区可用高度被多层导航挤压，且各模块缺乏独立 URL。
3. **渠道管理严重「弹窗套弹窗」（`frontend/components/monitor/channel-cards.tsx`）**：
   - 渠道列表缺少搜索框、状态/类型筛选、排序与紧凑表格视图；超过 10 个渠道后排查低余额或登录失败需要翻页扫大卡片。
   - 单个渠道的高频重交互全被压缩在模态框中：`ChannelAPIKeysDialog`（1,172 行）、`ChannelFormDialog`（939 行）、`ChannelRechargeDialog`（816 行）、`ChannelCatalogDialog`、`ChannelRedeemDialog`，跨渠道比价弹窗 `ChannelGroupsDialog` 甚至会二次嵌套 Key/Catalog 弹窗（被迫维护 `nestedDialogOpen` 拦截外部关闭）。
4. **现成后端能力未充分利用**：
   - `GET /api/channels/:id`、`GET /api/channels/:id/balance-history?limit=100`（`BalanceSnapshot`）、`GET /api/rate-changes?channel_id=:id` 均已由后端提供，但因为没有独立渠道详情页，无法按单渠道查看余额趋势、倍率历史以及「正被哪些网关组路由引用」。

好消息是：`frontend/components/ui/sidebar.tsx`（724 行 shadcn/ui Sidebar 原语）、`frontend/app/globals.css` 中的 `--sidebar*` 语义变量、`react-router-dom` v7、`recharts` 均已内置于前端依赖，可在不引入新第三方包的前提下完成整套重构。

---

## 2. 设计目标与对齐原则

对标 `sub2api` 管理端（`AppLayout.vue` / `AppSidebar.vue` / `AppHeader.vue` / `TablePageLayout.vue` / `AccountsView.vue`）的布局框架与交互心智，同时保留 `flow-router` 既有的 Linear 柔和色板（`lib/soft-tone.ts`）和全部业务功能：

1. **统一外壳**：桌面固定可折叠左侧边栏（`240px` 展开 / `64px` 图标折叠，持久化至 `localStorage`）+ 移动端滑出抽屉 + 顶部吸顶毛玻璃 Header（动态标题/面包屑 + 全局状态工具栏）。
2. **扁平化信息架构**：将首页与 `/gateway` 拆解为 10 个职责单一的一级/二级路由，彻底消除 3 层导航嵌套，所有旧路由与深链接（`/gateway?tab=usage&...`、`/gateway?group=...&route=...`、`/captcha`、`/notifications`）100% 向后兼容。
3. **渠道工作区化**：
   - 列表页 `/channels` **默认采用紧凑表格视图**（支持一键切换卡片视图并记忆偏好），提供搜索、状态/类型筛选、排序、异常一键聚焦与多选批量操作。
   - 详情页 `/channels/:id` 将原 6 个重型弹窗解放为全宽 5-Tab 工作区（概览与趋势 / 分组与模型 / API 密钥 / 充值与订阅 / 连接与配置），内置顶部「渠道快速切换器」；仅「快速导入新渠道」保留弹窗向导，导入完成后可直接跳转至新渠道详情页。
4. **渠道 ↔ 网关组双向打通**：详情页反查「引用了本渠道的网关组与路由」并一键跳转高亮；网关组路由表点击渠道名直达 `/channels/:id`。

---

## 3. 全局布局与视觉规范

### 3.1 整体框架

```text
┌────────────────────┬───────────────────────────────────────────────────────┐
│ [Icon] Flow-Router │ [≡] 当前页标题 / 面包屑       上次采集 · 刷新 · 告警 · +导入 │
│        v0.0.x      │                                                       │
├────────────────────┼───────────────────────────────────────────────────────┤
│ 监控总览            │  主画布区域（浅色 bg-muted/30，深色 bg-background）      │
│  ● 仪表盘      /    │                                                       │
│  ○ 调度健康 /dispatch│  ┌─ 页面固定工具栏 / 渠道摘要头 ────────────────────┐  │
│                    │  └──────────────────────────────────────────────────┘  │
│ 上游管理            │                                                       │
│  ○ 上游渠道 /channels [2]  ← 异常/低余额渠道角标                              │
│  ○ 分组比价 /channels/rates                                                 │
│  ○ 直连渠道 /providers                                                      │
│                    │  主体内容（白底/卡片 bg-card border rounded-xl）         │
│ 请求网关            │                                                       │
│  ○ 网关组   /gateway/groups                                                 │
│  ○ 使用记录 /gateway/usage                                                  │
│  ○ 价格覆盖 /gateway/prices                                                 │
│                    │                                                       │
│ 系统                │                                                       │
│  ○ 告警与公告 /alerts                                                       │
│  ○ 系统设置 /settings                                                       │
├────────────────────┤                                                       │
│ ☀ 浅色 / 深色模式   │                                                       │
│ ◧ 收起侧边栏        │                                                       │
└────────────────────┴───────────────────────────────────────────────────────┘
```

### 3.2 侧边栏规格（`AppSidebar`）
- **宽度与动画**：桌面 `w-60`（`240px`）展开 / `w-16`（`64px`）收起，宽度过渡 `200ms ease`；断点 `< 1024px`（`lg`）改为固定抽屉 + 半透明遮罩（点击遮罩或菜单项自动关闭）。
- **状态持久化**：折叠状态读写 `localStorage["flow-router:sidebar-collapsed"]`（`"1"` / `"0"`）；折叠态下所有导航项显示 `Tooltip`（右侧弹出标签）。
- **分组与激活态**：
  - 4 个分组（`监控总览` / `上游管理` / `请求网关` / `系统`），收起态将分组标题替换为细分隔线（对齐 `sub2api` `AppSidebar.vue`）。
  - 激活项采用品牌柔和底色 `bg-brand/10 text-brand font-medium`（而非高对比纯黑块），在深浅色模式下与 `sub2api` 的 `bg-primary-50 text-primary-600` 保持视觉一致。
- **实时异常角标**：复用 `useChannels()` + `useBalanceAlerts()` 计算「登录失败 + 余额低于阈值/告警非 ok」的渠道总数，在「上游渠道」导航项右侧展示紧凑红/琥珀数字角标（数量为 `0` 时隐藏）。
- **底部工具区**：固定在侧边栏底部，包含「深浅色切换按钮」与「展开/收起侧边栏按钮」；桌面端保留版本点击检测更新与新版本提示在顶部 Brand 区。

### 3.3 顶部 Header 规格（`AppHeader`）
- 高度 `h-14`（`56px`），`sticky top-0 z-20 border-b border-border bg-background/90 backdrop-blur-md`。
- **左侧**：移动端菜单触发按钮（`< lg`）+ 当前路由动态标题与简短副标题；在 `/channels/:id` 详情页左侧渲染面包屑 `上游渠道 / {channel.name}`。
- **右侧**：
  - 「上次采集 `relativeTime(lastCollectedAt)`」（桌面显示）+ 刷新视图按钮（带 Tooltip 说明）
  - 快捷操作按钮：`+ 导入渠道`（直接调用 `useAddChannel().openAdd()`）
  - 告警入口图标按钮（带未处理异常提示点，点击跳 `/alerts`）
  - GitHub 外链 & 用户/退出按钮（遵循 `authDisabled` 逻辑）

### 3.4 画布与卡片视觉对齐（`globals.css`）
- 主内容区外层背景：浅色模式下使用 `bg-muted/30`（极浅灰），内容卡片保持 `bg-card border border-border rounded-xl`，避免原来纯白底贴纯白卡缺乏层级的问题；深色模式保持 `bg-background` + 微提亮卡片边框。
- 保留 `lib/soft-tone.ts` 的柔和状态色板与 `--font-sans` / `--font-mono` 变量字体配置。

---

## 4. 路由表与向后兼容契约

### 4.1 完整路由映射（`frontend/src/main.tsx`）

| 路由路径 | 页面组件 | 侧边栏分组 | 说明 |
| :--- | :--- | :--- | :--- |
| `/` | `DashboardPage` | 监控总览 → 仪表盘 | 精简仪表盘：KPI + 7日趋势 + 倍率变动 + 异常渠道摘要 + 最新告警/公告预览 |
| `/dispatch` | `DispatchPage` | 监控总览 → 调度健康 | 全宽 `DispatchHealthPanel` 请求流向桑基图（原首页第二块） |
| `/channels` | `ChannelsPage` | 上游管理 → 上游渠道 | 渠道列表（默认表格视图 + 卡片视图切换 + 筛选排序 + 批量操作） |
| `/channels/rates` | `ChannelRatesPage` | 上游管理 → 分组比价 | 跨渠道分组与倍率比价独立页（原 `ChannelGroupsDialog` 升级） |
| `/channels/:id` | `ChannelDetailPage` | 上游管理 → 上游渠道（高亮父项） | 单渠道 5-Tab 详情工作区，支持 `?tab=overview\|catalog\|keys\|billing\|config` |
| `/providers` | `ProvidersPage` | 上游管理 → 直连渠道 | 原 `/gateway` 的 `直连渠道` Tab 独立成页（`GatewayProvidersPanel`） |
| `/gateway/groups` | `GatewayGroupsPage` | 请求网关 → 网关组 | 左侧 `GroupsSidebar` + 右侧单组 6 子 Tab（支持 `?group=&tab=&route=`） |
| `/gateway/usage` | `GatewayUsagePage` | 请求网关 → 使用记录 | 原 `/gateway` 的 `使用记录` Tab 独立成页（支持 `?usage_group=&usage_result=&usage_from=&usage_to=`） |
| `/gateway/prices` | `GatewayPricesPage` | 请求网关 → 价格覆盖 | 原 `/gateway` 的 `价格覆盖` Tab 独立成页（`PricesPanel`） |
| `/alerts` | `AlertsPage` | 系统 → 告警与公告 | `AlertFeed` + `UpstreamAnnouncements` 独立双栏/切换全屏页 |
| `/settings` | `SettingsPage` | 系统 → 系统设置 | 系统配置 / 通知渠道 / 打码平台（支持 `?tab=system\|notifications\|captcha`） |

> 路由注册顺序注意：`/channels/rates` 必须定义在 `/channels/:id` 之前（虽然 React Router v7 静态段优先于动态段，仍建议显式前置以保证可读性）。

### 4.2 旧路由与深链接兼容策略

| 旧路径 | 重定向目标（`replace`） | 说明 |
| :--- | :--- | :--- |
| `/gateway`（无 `tab` 或 `tab=gateway`） | `/gateway/groups`（透传 `group` / `route` 等 query） | 兼容原 `dispatchRoutePath` 与书签 |
| `/gateway?tab=providers` | `/providers` | 兼容旧 Tab 链接 |
| `/gateway?tab=usage&...` | `/gateway/usage?...`（透传全部 `usage_*` 参数） | 兼容原 `dispatchUsagePath` 深链接 |
| `/gateway?tab=prices` | `/gateway/prices` | 兼容旧 Tab 链接 |
| `/captcha` | `/settings?tab=captcha` | 兼容原 DockBar 路径 |
| `/notifications` | `/settings?tab=notifications` | 兼容原 DockBar 路径 |

同时更新 `frontend/components/monitor/dispatch-health-utils.ts`：
- `dispatchRoutePath(groupID, routeID)` 输出 `/gateway/groups?group=${groupID}&route=${routeID}&tab=routes`
- `dispatchUsagePath(options)` 输出 `/gateway/usage?usage_group=...&usage_result=...&usage_from=...&usage_to=...`
- 同步更新 `dispatch-health-utils.test.ts` 断言，并新增 `gateway-redirect` 纯函数测试覆盖全部旧链接映射。

---

## 5. 核心页面详细设计

### 5.1 仪表盘 `/`（`DashboardPage`）
- 移除原首页中占满多屏的 `DispatchHealthPanel` 与全量 `ChannelCards`，回归真正「一屏总览」：
  1. `OverviewPanel`（保留现有 6 指标瓦片 + 7 日余额消费趋势图 + 最近倍率变动）。
  2. **异常与低余额聚焦条**（仅当存在登录失败或低余额/临界告警渠道时展示）：列出前 5 条问题渠道，提供「进入渠道详情 `/channels/:id`」与「查看全部异常 `/channels?status=attention`」入口。
  3. **快捷入口与近期动态**：精简 `BottomPanels`（告警动态 + 上游公告各显示最近 5–8 条，头部「查看全部」跳转 `/alerts`）。

### 5.2 上游渠道列表 `/channels`（`ChannelsPage`）
借鉴 `sub2api` 的 `TablePageLayout.vue` + `AccountsView.vue` 结构：

- **顶部工具栏（单行自适应换行）**：
  - 搜索框：实时按 `name`、`site_url`、`username`、`last_error` 过滤（客户端全量过滤，因 `/api/channels` 已通过 `useChannels()` 返回全部渠道，过滤零延迟且可准确计数）。
  - 状态快捷 Chips（带数量统计）：
    - `全部`
    - `异常/低余额`（`status === "failed" || status === "low"`，有异常时高亮提示）
    - `健康`
    - `已暂停`（`!monitor_enabled`）
  - 类型下拉：`全部类型` / `Sub2API` / `NewAPI`。
  - 排序下拉：`默认排序（sort_order）` / `余额从低到高` / `今日消费从高到低` / `预计可用天数从短到长` / `名称 A-Z`。
  - 右侧动作组：
    - 视图切换分段按钮：`表格`（默认） / `卡片`，持久化至 `localStorage["flow-router:channels-view"]`
    - `批量同步`（复用 `syncAllChannelsStream`）
    - `导入渠道`（主按钮，打开 `ChannelImportDialog`，单渠道导入成功后支持 Toast 附带「查看详情」按钮或直接跳转 `/channels/:id`）
- **批量操作浮条**（当选中 `selectedIds.length > 0` 时出现在列表上方）：
  - 显示「已选 N 个渠道 · 清空选择」
  - 操作：`批量同步选中`（顺序调用 `syncChannelStream`）、`批量暂停监控`、`批量恢复监控`
- **表格视图列设计**（默认）：
  1. 勾选框
  2. **渠道**：名称（点击进入 `/channels/:id`）+ 类型徽章（`Sub2API`/`NewAPI`）+ 外链图标 + 若有 `last_error` 则展示可悬停错误摘要行
  3. **状态**：健康 / 低余额 / 登录失败 / 尚未采集 / 已暂停徽章
  4. **余额 / 可用天数**：主数字 `money(last_balance)`（悬停展示充值倍率说明）+ 次行 `RunwayValue` + 阈值提示
  5. **今日 / 累计消费**：主数字 `money(today_cost)` + 次行 `累计 money(total_cost)`
  6. **分组倍率**：最低倍率徽章 + 总分组数（点击跳 `/channels/:id?tab=catalog`）
  7. **关联网关**：当前被几个网关组路由引用（如 `6 组 · 6 启用`，悬停列出组名，点击跳 `/channels/:id?tab=overview#routes`）
  8. **最近采集**：`relativeTime(last_balance_at ?? updated_at)`
  9. **操作**：`详情`（主入口）、`同步`（行内进度图标）、`更多` 下拉菜单（测试登录 / 密钥 / 充值 / 启停监控 / 删除）
- **卡片视图**：复用重构后的渠道卡片组件，卡片标题可点击进入 `/channels/:id`，同步进度条保留内联展示，去除原 6 个冗余弹窗（点击「密钥」「充值」「编辑」等直接跳转到 `/channels/:id?tab=...`）。
- **底部分页栏**：对筛选排序后的列表执行前端分页（`每页 15 / 30 / 50 / 全部`，表格默认 `30`，卡片默认 `12`），避免筛选状态与后端分页互相打架。

### 5.3 独立渠道详情页 `/channels/:id`（`ChannelDetailPage`）

> 这是本次重构的核心增量页面，彻底终结「弹窗套弹窗」。

#### A. 顶部渠道摘要头（Header Card）
- **第一行（定位与快捷切换）**：
  - 返回按钮 `← 上游渠道`（`/channels`）
  - **渠道快速切换器（Select / Popover）**：展示全部渠道列表（含状态圆点 + 名称 + 余额），切换时保持当前 `?tab=` 并导航至 `/channels/:nextId?tab=<currentTab>`，方便运维连续巡检多个渠道。
  - 渠道类型徽章、监控启用状态徽章、原始站点外链按钮（`site_url`）。
  - 右侧高频动作：`同步`、`测试登录`、`暂停/恢复监控`、`更多`（清空登录信息、删除渠道，删除成功后跳回 `/channels`）。
- **实时同步反馈**：执行 `同步` 或 `测试登录` 时，在摘要头下方平滑展开 `SyncProgressStrip`；若存在 `channel.last_error` 且未在同步，显示紧凑错误提示条（带「重新测试登录」「去配置检查凭据」快捷按钮）。
- **第二行（5 列核心指标条）**：
  1. `当前余额`（`money(last_balance)` + 副文案充值倍率与换算方向）
  2. `今日消费`（`money(today_cost)` + 副文案累计消费）
  3. `预计可用（Runway）`（复用 `RunwayValue` + 余额告警操作 `BalanceAlertActions`）
  4. `预警阈值 / 状态`（阈值金额 + 状态徽章）
  5. `关联网关路由`（`启用数 / 总路由数`，点击平滑滚动或切至概览关联表）

#### B. 5 个全宽工作区 Tab（URL 同步 `?tab=overview|catalog|keys|billing|config`）

| Tab Key | 中文标题 | 核心内容与数据源 | 复用/抽取策略 |
| :--- | :--- | :--- | :--- |
| `overview`（默认） | 概览与趋势 | 1. **单渠道余额历史折线图**：调用 `GET /api/channels/:id/balance-history?limit=100`，使用 `recharts` 渲染（与 `BalanceOverview` 同样式、支持自适应 Y 轴与空态）。<br>2. **关联网关组与路由表**：展示所有引用该 `source_channel_id` 的网关组路由（网关组名、源分组、计费倍率、权重、状态/冷却、24h 健康），点击直达 `/gateway/groups?group={gid}&route={rid}&tab=routes`。<br>3. **单渠道倍率变动记录**：调用现有 `useRateChanges(1, 20, channel.id)`，展示该渠道历史倍率变动。<br>4. 若开启订阅且为 `sub2api`，一并展示 `ChannelSubscriptionUsageSummary` 卡片。 | 新增 `ChannelOverviewTab` + `ChannelBalanceChart` + `ChannelGatewayRoutesCard` |
| `catalog` | 分组与模型 | 实时读取 `GET /api/channels/:id/catalog`，全宽平铺 `GroupCatalogView`（去掉 `max-h-[55vh]` 弹窗限高，顶部带搜索框、刷新按钮及「去建密钥」快捷跳转 `/channels/:id?tab=keys&action=create&group=...`）。 | 复用 `GroupCatalogView`，新建薄封装 `ChannelCatalogTab` |
| `keys` | API 密钥 | 把 `ChannelAPIKeysDialog`（1,172 行）核心视图抽离为 `ChannelAPIKeysPanel`：全宽展示上游密钥表格（搜索、按分组筛选、状态、配额、一键 reveal 复制、编辑、删除、新建与迁移分组）。通过 URL 参数或 props 支持从 `catalog` / `rates` 跳入并预填目标分组。 | 抽取 `ChannelAPIKeysPanel`；原 `ChannelAPIKeysDialog` 保留为薄弹窗包装（确保兼容） |
| `billing` | 充值与订阅 | 双栏布局（桌面 `lg:grid-cols-12`）：<br>- 左侧（7 列）：将 `ChannelRechargeDialog` 核心抽离为 `ChannelRechargePanel`（在线余额充值 + 二维码 + 订阅套餐购买 + 订阅额度进度）。<br>- 右侧（5 列）：将 `ChannelRedeemDialog` 核心抽离为 `ChannelRedeemPanel`（卡密在线兑换）+ 充值网址外链与充值倍率提示卡。 | 抽取 `ChannelRechargePanel`、`ChannelRedeemPanel`；原 Dialog 保留薄包装 |
| `config` | 连接与配置 | 将 `ChannelFormDialog`（939 行）的核心表单逻辑抽离为 `ChannelConfigForm`：在详情页按 4 张逻辑卡片全宽排布（基本信息与站点、登录凭据与认证模式、代理与人机打码、监控阈值与充值倍率），底部带「保存更改 / 重置未保存修改」动作条与 dirty 提示。 | 抽取 `ChannelConfigForm`；新建手动渠道时 `ChannelFormDialog` 复用同一表单组件 |

### 5.4 跨渠道分组比价页 `/channels/rates`（`ChannelRatesPage`）
- 将 `ChannelGroupsDialog` 的核心内容抽离为 `ChannelRatesBrowser`，以全宽独立页面呈现（去除 `max-h-[58vh]` 弹窗裁剪与 `nestedDialogOpen` 嵌套弹窗 hack）。
- 点击任意行上的「建密钥」「迁入」直接导航至 `/channels/${channel.id}?tab=keys&action=create|migrate&group_id=${remoteGroupId}&group_name=${modelName}`；点击渠道名或「模型与价格」导航至 `/channels/${channel.id}?tab=catalog`。

### 5.5 请求网关模块拆分（`/gateway/groups`、`/gateway/usage`、`/gateway/prices`、`/providers`）
当前 `frontend/components/gateway/gateway-page.tsx`（2,170 行）承载了 4 个互不耦合的模块状态。拆分原则：**解耦视图层，保留全部现有业务 hooks 与子面板逻辑**：

1. **`/providers`（`ProvidersPage`）**：直接挂载已有的 `GatewayProvidersPanel`，通过轻量的 `useGatewayUsageSummary()` 传入 `stats={summary?.providers}`，拥有独立页头与「刷新」按钮。
2. **`/gateway/prices`（`GatewayPricesPage`）**：独立承载 `PricesPanel` + `DefaultsPriceDialog` 及价格 CRUD 状态，不再与网关组或使用记录状态耦合。
3. **`/gateway/usage`（`GatewayUsagePage`）**：独立承载 `UsagePanel` 与全部筛选状态（`usageGroupFilter`、`usageKeyFilter`、`usageModelFilter`、`usageSuccessFilter`、`usageFrom`/`usageTo`、`usagePage`），直接从 `useSearchParams()` 初始化深链接筛选条件。
4. **`/gateway/groups`（`GatewayGroupsPage`）**：
   - 去掉最外层 4 大 Tab，直接呈现「左侧 `GroupsSidebar` + 右侧选中组摘要与 6 个子 Tab（密钥 / 渠道路由 / 调度 / 模型映射 / 请求策略 / 提示词注入）」。
   - 将当前 `group` 与 `tab` 同步到 URL query（`?group={id}&tab={configTab}`），刷新浏览器不丢失当前位置。
   - **渠道联动增强**：在 `RoutesPanel` 中，当路由来源为监控渠道（`source_channel_id > 0`）时，在渠道选择器旁增加紧凑直达链接按钮（图标 `<ExternalLink />` / 悬浮显示渠道实时余额与状态），点击新开或跳往 `/channels/${chId}`。

### 5.6 调度健康 `/dispatch` 与 告警公告 `/alerts`
- **`/dispatch`（`DispatchPage`）**：全宽挂载懒加载的 `DispatchHealthPanel`，给予桑基图充足的横向与纵向视口空间。
- **`/alerts`（`AlertsPage`）**：顶部提供 Tab 或并排双栏展示 `AlertFeed` 与 `UpstreamAnnouncements`，去掉 `lg:h-100` 固定截断高度限制，支持直接分页/无限滚动浏览。

---

## 6. 数据查询与状态契约

### 6.1 新增查询 Hooks（`frontend/lib/queries.ts`）
均复用现有 `useApi` + `fetchShared` 请求去重与 `useRefreshTick()` 联动机制：

1. `useChannel(channelID: number | null)` → `GET /api/channels/${channelID}`（供 `/channels/:id` 兜底及单条刷新，配合 `useChannels()` 列表缓存实现秒开）。
2. `useChannelBalanceHistory(channelID: number | null, limit = 100)` → `GET /api/channels/${channelID}/balance-history?limit=${limit}`（返回 `BalanceSnapshot[]`）。
3. `useGatewayGroups()` → `GET /api/gateway/groups`（返回 `GatewayGroup[]`）。
4. `useGatewayUsageSummary()` → `GET /api/gateway/stats/summary`（返回 `GatewayUsageSummary`，供 `/providers`、`/gateway/groups`、`/channels/:id` 共享）。
5. `useChannelGatewayReferences()`：基于 `useGatewayGroups()` 并行拉取各组 `GET /api/gateway/groups/${group.id}/routes`（通过 `fetchShared` 去重，且仅在 `/channels` 或 `/channels/:id` 挂载时按需拉取），在内存中构建 `Map<channelId, ChannelRouteRef[]>` 索引。
   - **重要后端事实提醒**：`GET /api/gateway/groups` 与 `GET /api/gateway/groups/:id` 均**不内嵌** `routes` 数组，必须调用 `GET /api/gateway/groups/:id/routes` 获取路由列表。
   - 若未来网关组数量增长至 50+，可平滑升级为后端聚合接口 `GET /api/channels/:id/routes`，本次保持零后端改动。

### 6.2 `localStorage` 持久化键

| Key | 允许值 | 默认值 | 用途 |
| :--- | :--- | :--- | :--- |
| `flow-router:sidebar-collapsed` | `"1"` \| `"0"` | `"0"` | 桌面侧边栏折叠状态 |
| `flow-router:channels-view` | `"table"` \| `"card"` | `"table"` | `/channels` 列表视图模式 |

### 6.3 纯函数抽离（便于 Node 单元测试）
- `frontend/lib/navigation.ts`：侧边栏菜单声明、路由元信息匹配（标题/副标题/激活父项）、旧路由重定向映射纯函数 `resolveLegacyGatewayRedirect(search: string)`。
- `frontend/components/monitor/channel-list-utils.ts`：渠道状态判定 `statusOf`、异常渠道计数 `countAttentionChannels`、筛选与排序纯函数 `filterAndSortChannels`、关联路由聚合索引 `buildChannelRouteRefMap`。
- `frontend/components/monitor/channel-detail-utils.ts`：渠道详情 Tab 白名单校验 `parseChannelDetailTab`、余额历史点排序与 Y 轴刻度辅助。

---

## 7. 边界条件与兼容性

1. **不存在的渠道 ID（`/channels/99999` 或非法字符串）**：展示友好的空状态卡片与「返回渠道列表」按钮，不抛未捕获异常。
2. **渠道被删除**：在 `/channels/:id` 删除当前渠道后立即 `navigate("/channels", { replace: true })` 并触发全局刷新。
3. **无网关组 / 无余额快照**：折线图与关联路由表展示清晰的空状态占位文案，不出现 `NaN` 刻度或空表报错。
4. **未保存表单保护**：在 `/channels/:id?tab=config` 编辑但未保存时，顶部/底部明确展示「有未保存修改」徽章；切换 Tab 或刷新前给出轻提示或确认。
5. **移动端（375px）适配**：
   - 侧边栏变为全高滑出抽屉 + 遮罩；
   - `/channels` 在 `< 768px` 窄屏下表格容器允许横向平滑滚动（或自动保留卡片视图切换），工具栏控件合理折行不溢出；
   - `/channels/:id` 顶部 5 列 KPI 在移动端变为 2 列网格，5 个 Tab 栏支持 `overflow-x-auto whitespace-nowrap` 横向滑动。
6. **深浅色模式**：全部新增组件严格使用语义 token（`bg-background` / `bg-card` / `bg-muted` / `text-foreground` / `text-muted-foreground` / `border-border` / `lib/soft-tone.ts`），禁止硬编码 `bg-white` / `text-gray-900` 导致暗色模式失效。

---

## 8. 测试与验证策略

1. **单元测试（Node 原生测试运行器）**：
   - 新增 `frontend/lib/navigation.test.ts`（路由元信息解析、旧 `/gateway?tab=...` 重定向规则）
   - 新增 `frontend/components/monitor/channel-list-utils.test.ts`（异常计数、关键词搜索、状态/类型过滤、4 种排序口径、网关路由反查映射）
   - 新增 `frontend/components/monitor/channel-detail-utils.test.ts`（Tab 参数解析、余额历史排序与空值防御）
   - 更新 `frontend/components/monitor/dispatch-health-utils.test.ts`（新路由深链接路径）
   - 执行命令：
     ```bash
     cd frontend && node --test --experimental-strip-types \
       lib/*.test.ts components/monitor/*.test.ts components/gateway/*.test.ts
     ```
2. **静态检查与构建（与 GitHub Actions `.github/workflows/test.yml` 一致）**：
   ```bash
   pnpm --dir frontend lint
   pnpm --dir frontend build
   ```
   *(注：仓库现有 `tsconfig.json` 未启用 `allowImportingTsExtensions`，单独跑 `npx tsc --noEmit` 会在已有 `*.test.ts` 的 `.ts` 后缀导入处报错 TS5097；CI 与生产构建以 `pnpm --dir frontend build` 和 `pnpm --dir frontend lint` 为准，验证非测试源码类型时确保新增源码零 TS 错误。)*
3. **视觉与交互人工/Playwright 验收矩阵**：
   - 桌面（`1440×900`）与手机（`375×812`）分别检查亮色与暗色模式；
   - 侧边栏展开/收起 + 刷新持久化 + 移动端抽屉开关；
   - `/channels` 表格/卡片切换、搜索筛选排序、批量操作；
   - `/channels/:id` 5 个 Tab 完整切换、渠道快速切换器、余额折线图与关联路由跳转；
   - `/gateway/groups`、`/gateway/usage`、`/gateway/prices`、`/providers`、`/channels/rates`、`/dispatch`、`/alerts` 全部路由以及旧 `/gateway?tab=usage` 重定向链路。

---

## 9. 非目标（Out of Scope）

- 不修改任何 Go 后端代码、数据库表结构、Redis 缓存结构或 API 路径（包括暂不新增 `GET /api/channels/:id/routes` 后端聚合端点）。
- 不重做 `sub2api` 前端，仅借鉴其侧边栏/列表页布局与视觉层次。
- 不改变网关实际调度算法、倍率排序逻辑、冷却机制、模型测试台或邮件通知模板。
- 不在本 PR 中直接操作线上 `/opt/flow-router` 生产容器部署。
