// 侧边栏结构、页面标题与旧链接映射。纯数据 + 纯函数，不依赖 React，便于用 node --test 覆盖。

export type NavIcon =
  | "dashboard" | "dispatch" | "netq" | "channels" | "rates" | "providers"
  | "recharge" | "switchboard" | "groups" | "usage" | "prices" | "plugins" | "store" | "users" | "refund" | "alerts" | "settings"

export interface NavItem {
  to: string
  label: string
  description: string
  icon: NavIcon
  badge?: "channelAlerts" | "cacheWrites"
}

export const NAV_GROUPS: { label: string; items: NavItem[] }[] = [
  {
    label: "监控总览",
    items: [
      { to: "/", label: "仪表盘", description: "余额、消费与待处理渠道", icon: "dashboard" },
      { to: "/dispatch", label: "调度健康", description: "请求如何流经各网关与路由", icon: "dispatch" },
      { to: "/line-quality", label: "线路质量", description: "国内用户到服务器要多久，慢在哪一段", icon: "netq" },
    ],
  },
  {
    label: "上游管理",
    items: [
      { to: "/channels", label: "上游渠道", description: "账号余额、状态与同步", icon: "channels", badge: "channelAlerts" },
      { to: "/recharge", label: "快捷充值", description: "选金额和渠道，直接生成付款码", icon: "recharge" },
      { to: "/channels/rates", label: "分组比价", description: "跨渠道比较分组倍率", icon: "rates" },
      { to: "/providers", label: "直连渠道", description: "直接填写地址与密钥的上游", icon: "providers" },
    ],
  },
  {
    label: "请求网关",
    items: [
      { to: "/gateway/switchboard", label: "接线台", description: "拖动上游，决定每个分组先用谁、谁做备用", icon: "switchboard" },
      { to: "/gateway/groups", label: "网关组", description: "密钥、路由与模型映射", icon: "groups" },
      { to: "/gateway/usage", label: "使用记录", description: "每次请求的用量、费用与结果", icon: "usage" },
      { to: "/gateway/prices", label: "价格覆盖", description: "自定义模型计费价格", icon: "prices" },
      { to: "/gateway/plugins", label: "插件", description: "修补上游、限流、通知，上传代码即可生效", icon: "plugins" },
    ],
  },
  {
    label: "站点运营",
    items: [
      { to: "/sub2api", label: "商品与价格", description: "你的 sub2api 在卖哪些模型、什么价格", icon: "store" },
      { to: "/sub2api/users", label: "用户管理", description: "你的 sub2api 的用户、余额和权限", icon: "users" },
      { to: "/sub2api/cache-writes", label: "大缓存写", description: "上游换号池时，哪些用户被多扣了钱、该补多少", icon: "refund", badge: "cacheWrites" },
    ],
  },
  {
    label: "系统",
    items: [
      { to: "/alerts", label: "告警与公告", description: "通知记录与上游公告", icon: "alerts" },
      { to: "/settings", label: "系统设置", description: "运行参数、通知与打码平台", icon: "settings" },
    ],
  },
]

export const SIDEBAR_COLLAPSED_STORAGE_KEY = "flow-router:sidebar-collapsed"

export interface RouteMeta {
  title: string
  description: string
  activeNavPath: string
  channelID?: number
}

/** 顶栏的「导入渠道」只在和渠道有关的页面出现；别的页面有自己的主要按钮。⌘K 里随时都能找到。 */
export function showsImport(pathname: string): boolean {
  return pathname === "/" || pathname === "/recharge" || pathname.startsWith("/channels")
}

export const NAV_FOLDED_STORAGE_KEY = "flow-router:nav-folded"

/** 存坏了就当都没收起。 */
export function parseFolded(raw: string | null): string[] {
  try {
    const value: unknown = JSON.parse(raw ?? "[]")
    return Array.isArray(value) ? NAV_GROUPS.map((g) => g.label).filter((label) => value.includes(label)) : []
  } catch {
    return []
  }
}

const ALL_ITEMS = NAV_GROUPS.flatMap((group) => group.items)

export function resolveRouteMeta(pathname: string): RouteMeta {
  const path = pathname.replace(/\/+$/, "") || "/"
  const item = ALL_ITEMS.find((candidate) => candidate.to === path)
  if (item) return { title: item.label, description: item.description, activeNavPath: item.to }
  if (path.startsWith("/channels/")) {
    const id = Number(path.slice("/channels/".length))
    return {
      title: "渠道详情",
      description: "",
      activeNavPath: "/channels",
      channelID: Number.isInteger(id) && id > 0 ? id : undefined,
    }
  }
  return { title: "页面不存在", description: "", activeNavPath: "" }
}

/** 旧版 /gateway?tab=… 映射到拆分后的独立页面，其余参数原样透传。 */
export function resolveLegacyGatewayRedirect(search: string): string {
  const params = new URLSearchParams(search)
  const tab = params.get("tab")
  params.delete("tab")
  let path = "/gateway/groups"
  if (tab === "usage") path = "/gateway/usage"
  else if (tab === "providers") path = "/providers"
  else if (tab === "prices") path = "/gateway/prices"
  // 旧链接带 group 时总是打开「渠道路由」，这里显式写出来保持原行为
  else if (params.has("group")) params.set("tab", "routes")
  const query = params.toString()
  return query ? `${path}?${query}` : path
}
