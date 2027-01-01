import { useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import {
  Activity, Bell, Boxes, ChevronDown, ChevronsLeft, ChevronsRight, CircleDollarSign, CreditCard, Github, LayoutDashboard,
  Cable, Gauge, HandCoins, LogOut, Moon, Plug, Puzzle, Scale, ScrollText, Server, Settings, Store, Sun, Users, Waypoints, type LucideIcon,
} from "lucide-react"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { apiFetch } from "@/lib/api"
import type { AppVersion } from "@/lib/api-types"
import { useAuth } from "@/lib/auth-context"
import { NAV_FOLDED_STORAGE_KEY, NAV_GROUPS, parseFolded, resolveRouteMeta, type NavIcon, type NavItem } from "@/lib/navigation"
import { useAppVersion } from "@/lib/queries"
import { cn } from "@/lib/utils"

export const NAV_ICONS: Record<NavIcon, LucideIcon> = {
  dashboard: LayoutDashboard,
  dispatch: Waypoints,
  netq: Gauge,
  channels: Server,
  recharge: CreditCard,
  rates: Scale,
  providers: Plug,
  switchboard: Cable,
  groups: Boxes,
  usage: ScrollText,
  prices: CircleDollarSign,
  plugins: Puzzle,
  store: Store,
  users: Users,
  refund: HandCoins,
  alerts: Bell,
  settings: Settings,
}

const REPO_URL = "https://github.com/little-greenbean/flow-router"

interface AppSidebarProps {
  collapsed: boolean
  mobileOpen: boolean
  attentionCount: number
  /** 还没处理的大缓存写 */
  cacheWriteCount: number
  onToggleCollapsed: () => void
  onCloseMobile: () => void
}

export function AppSidebar({ collapsed, mobileOpen, attentionCount, cacheWriteCount, onToggleCollapsed, onCloseMobile }: AppSidebarProps) {
  return (
    <>
      <aside
        className={cn(
          "fixed inset-y-0 left-0 z-30 hidden border-r border-sidebar-border bg-sidebar transition-[width] duration-200 ease-out lg:block",
          collapsed ? "w-16" : "w-52",
        )}
      >
        <SidebarBody collapsed={collapsed} attentionCount={attentionCount} cacheWriteCount={cacheWriteCount} onToggleCollapsed={onToggleCollapsed} />
      </aside>

      <div
        className={cn(
          "fixed inset-0 z-40 bg-black/40 transition-opacity duration-200 lg:hidden",
          mobileOpen ? "opacity-100" : "pointer-events-none opacity-0",
        )}
        onClick={onCloseMobile}
        aria-hidden
      />
      <aside
        id="mobile-nav"
        inert={!mobileOpen}
        onKeyDown={(event) => event.key === "Escape" && onCloseMobile()}
        className={cn(
          "fixed inset-y-0 left-0 z-50 w-64 border-r border-sidebar-border bg-sidebar transition-transform duration-200 ease-out lg:hidden",
          mobileOpen ? "translate-x-0 shadow-2xl" : "-translate-x-full",
        )}
      >
        <SidebarBody collapsed={false} attentionCount={attentionCount} cacheWriteCount={cacheWriteCount} onNavigate={onCloseMobile} />
      </aside>
    </>
  )
}

function SidebarBody({
  collapsed,
  attentionCount,
  cacheWriteCount,
  onToggleCollapsed,
  onNavigate,
}: {
  collapsed: boolean
  attentionCount: number
  /** 还没处理的大缓存写 */
  cacheWriteCount: number
  onToggleCollapsed?: () => void
  onNavigate?: () => void
}) {
  const active = resolveRouteMeta(useLocation().pathname).activeNavPath
  const [folded, setFolded] = useState(() => parseFolded(localStorage.getItem(NAV_FOLDED_STORAGE_KEY)))
  // 正在看的页面所在的那组总是展开的
  const isFolded = (group: (typeof NAV_GROUPS)[number]) => folded.includes(group.label) && !group.items.some((i) => i.to === active)
  const badgeOf = (item: NavItem) => (item.badge === "channelAlerts" ? attentionCount : item.badge === "cacheWrites" ? cacheWriteCount : 0)
  function toggle(label: string) {
    const next = folded.includes(label) ? folded.filter((l) => l !== label) : [...folded, label]
    setFolded(next)
    localStorage.setItem(NAV_FOLDED_STORAGE_KEY, JSON.stringify(next))
  }
  const { resolvedTheme, setTheme } = useTheme()
  const { authDisabled, logout, username } = useAuth()
  const isDark = resolvedTheme === "dark"

  return (
    <div className="flex h-full flex-col">
      <Brand collapsed={collapsed} />

      <nav className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-2.5 pt-3 pb-4" aria-label="主导航">
        {NAV_GROUPS.map((group, index) => (
          <div key={group.label} className={cn(index > 0 && (collapsed ? "mt-2 border-t border-sidebar-border pt-2" : "mt-4"))}>
            {collapsed ? null : (
              <button type="button" aria-expanded={!isFolded(group)} onClick={() => toggle(group.label)}
                className="group/fold mb-0.5 flex w-full cursor-pointer items-center gap-1 rounded-md px-2.5 py-0.5 text-left text-xs text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring">
                {group.label}
                <ChevronDown aria-hidden className={cn("size-3.5 opacity-0 transition-[rotate,opacity] duration-200 group-hover/fold:opacity-100 group-focus-visible/fold:opacity-100", isFolded(group) && "-rotate-90 opacity-100")} />
                {isFolded(group) && group.items.some((i) => badgeOf(i) > 0) ? <span className="ml-auto size-1.5 rounded-full bg-danger" /> : null}
              </button>
            )}
            <div inert={!collapsed && isFolded(group)} className={cn("grid transition-[grid-template-rows,opacity] duration-200", !collapsed && isFolded(group) ? "grid-rows-[0fr] opacity-0" : "grid-rows-[1fr]")}>
            <ul className="-mx-0.5 min-h-0 space-y-0.5 overflow-hidden p-0.5">
              {group.items.map((item) => {
                const Icon = NAV_ICONS[item.icon]
                const isActive = active === item.to
                const badge = badgeOf(item)
                const link = (
                  <Link
                    to={item.to}
                    onClick={onNavigate}
                    aria-current={isActive ? "page" : undefined}
                    aria-label={collapsed ? item.label : undefined}
                    className={cn(
                      "relative flex h-9 items-center gap-2.5 rounded-lg px-2.5 text-sm font-medium outline-none transition-colors duration-150 focus-visible:ring-2 focus-visible:ring-ring",
                      isActive
                        ? "bg-primary/8 text-brand dark:bg-primary/12"
                        : "text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                    )}
                  >
                    <Icon className={cn("size-[18px] shrink-0", !isActive && "opacity-75")} strokeWidth={1.75} />
                    {collapsed ? null : <span className="truncate">{item.label}</span>}
                    {badge > 0 ? (
                      collapsed ? (
                        <span className="absolute top-2 right-2 size-1.5 rounded-full bg-danger" />
                      ) : (
                        <span
                          className="ml-auto min-w-5 rounded-full bg-danger/10 px-1.5 text-center text-xs font-medium leading-5 tabular-nums text-danger"
                          title={item.badge === "cacheWrites" ? `${badge} 笔待处理` : `${badge} 个渠道需要处理`}
                        >
                          {badge}
                        </span>
                      )
                    ) : null}
                  </Link>
                )
                return <li key={item.to}>{collapsed ? <SideTip label={item.label}>{link}</SideTip> : link}</li>
              })}
            </ul>
            </div>
          </div>
        ))}
      </nav>

      <div className={cn("flex gap-0.5 border-t border-sidebar-border px-2.5 py-2", collapsed ? "flex-col items-center" : "items-center")}>
        <FooterButton
          label={isDark ? "切换到浅色" : "切换到深色"}
          collapsed={collapsed}
          onClick={() => setTheme(isDark ? "light" : "dark")}
        >
          {isDark ? <Sun /> : <Moon />}
        </FooterButton>
        <FooterButton label="GitHub 仓库" collapsed={collapsed} href={REPO_URL}>
          <Github />
        </FooterButton>
        {authDisabled ? null : (
          <FooterButton label={username ? `退出 ${username}` : "退出登录"} collapsed={collapsed} onClick={logout}>
            <LogOut />
          </FooterButton>
        )}
        {onToggleCollapsed ? (
          <FooterButton
            label={collapsed ? "展开侧边栏" : "收起侧边栏"}
            collapsed={collapsed}
            onClick={onToggleCollapsed}
            className={collapsed ? undefined : "ml-auto"}
          >
            {collapsed ? <ChevronsRight /> : <ChevronsLeft />}
          </FooterButton>
        ) : null}
      </div>
    </div>
  )
}

function SideTip({ label, side = "right", children }: { label: string; side?: "right" | "top"; children: React.ReactNode }) {
  return (
    <Tooltip delayDuration={150}>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side={side} sideOffset={6}>{label}</TooltipContent>
    </Tooltip>
  )
}

function FooterButton({
  label, collapsed, href, onClick, className, children,
}: {
  label: string
  collapsed: boolean
  href?: string
  onClick?: () => void
  className?: string
  children: React.ReactNode
}) {
  const cls = cn(
    "flex size-8 items-center justify-center rounded-lg text-muted-foreground outline-none transition-colors hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-4 [&_svg]:stroke-[1.75]",
    className,
  )
  return (
    <SideTip label={label} side={collapsed ? "right" : "top"}>
      {href ? (
        <a href={href} target="_blank" rel="noopener noreferrer" aria-label={label} className={cls}>{children}</a>
      ) : (
        <button type="button" onClick={onClick} aria-label={label} className={cls}>{children}</button>
      )}
    </SideTip>
  )
}

function Brand({ collapsed }: { collapsed: boolean }) {
  const query = useAppVersion()
  const [checking, setChecking] = useState(false)
  const info = query.data
  const version = info?.version?.trim()
  const title = info?.title?.trim() || "Flow-Router"
  const hasUpdate = !!info?.update_available && !!info.latest_version

  async function check() {
    setChecking(true)
    try {
      const result = await apiFetch<AppVersion>("/version?force=1")
      query.setData(result)
      if (result.update_error) toast.error(result.update_error)
      else if (result.update_available && result.latest_version) toast.warning(`发现新版本 ${result.latest_version}`)
      else toast.success("当前已是最新版本")
    } catch (error) {
      toast.error(error instanceof Error ? error.message : "检测更新失败")
    } finally {
      setChecking(false)
    }
  }

  return (
    <div className={cn("flex h-16 shrink-0 items-center gap-2.5 border-b border-sidebar-border", collapsed ? "justify-center" : "px-4")}>
      <Link
        to="/"
        aria-label={title}
        className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
      >
        <Activity className="size-[18px]" strokeWidth={2.25} />
      </Link>
      {collapsed ? null : (
        <div className="min-w-0 leading-tight">
          <p className="truncate text-base font-bold tracking-tight">{title}</p>
          {version ? (
            <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <button type="button" className="tabular-nums hover:text-foreground" onClick={check} disabled={checking} title="点击检测更新">
                {checking ? "检测中…" : `v${version}`}
              </button>
              {hasUpdate ? (
                <a
                  href={info?.release_url?.trim() || info?.repo_url?.trim() || REPO_URL}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="font-medium text-brand underline-offset-2 hover:underline"
                  title={`可更新至 ${info?.latest_version}`}
                >
                  有新版
                </a>
              ) : null}
            </p>
          ) : null}
        </div>
      )}
    </div>
  )
}
