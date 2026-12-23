import { useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { useTheme } from "next-themes"
import { toast } from "sonner"
import {
  Activity, Bell, Boxes, ChevronsLeft, ChevronsRight, CircleDollarSign, Github, LayoutDashboard,
  LogOut, Moon, Plug, Scale, ScrollText, Server, Settings, Sun, Waypoints, type LucideIcon,
} from "lucide-react"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { apiFetch } from "@/lib/api"
import type { AppVersion } from "@/lib/api-types"
import { useAuth } from "@/lib/auth-context"
import { relativeTime } from "@/lib/format"
import { NAV_GROUPS, resolveRouteMeta, type NavIcon } from "@/lib/navigation"
import { useAppVersion } from "@/lib/queries"
import { cn } from "@/lib/utils"

const ICONS: Record<NavIcon, LucideIcon> = {
  dashboard: LayoutDashboard,
  dispatch: Waypoints,
  channels: Server,
  rates: Scale,
  providers: Plug,
  groups: Boxes,
  usage: ScrollText,
  prices: CircleDollarSign,
  alerts: Bell,
  settings: Settings,
}

const REPO_URL = "https://github.com/little-greenbean/flow-router"

interface AppSidebarProps {
  collapsed: boolean
  mobileOpen: boolean
  attentionCount: number
  totalChannels: number
  healthyChannels: number
  lastSampledAt: string | null
  onToggleCollapsed: () => void
  onCloseMobile: () => void
}

export function AppSidebar({
  collapsed,
  mobileOpen,
  attentionCount,
  totalChannels,
  healthyChannels,
  lastSampledAt,
  onToggleCollapsed,
  onCloseMobile,
}: AppSidebarProps) {
  return (
    <>
      <aside
        className={cn(
          "fixed inset-y-0 left-0 z-30 hidden border-r border-sidebar-border bg-sidebar transition-[width] duration-200 ease-out lg:block",
          collapsed ? "w-16" : "w-60",
        )}
      >
        <SidebarBody
          collapsed={collapsed}
          attentionCount={attentionCount}
          totalChannels={totalChannels}
          healthyChannels={healthyChannels}
          lastSampledAt={lastSampledAt}
          onToggleCollapsed={onToggleCollapsed}
        />
      </aside>

      <div
        className={cn(
          "fixed inset-0 z-40 bg-slate-950/50 backdrop-blur-[2px] transition-opacity duration-200 lg:hidden",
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
        <SidebarBody
          collapsed={false}
          attentionCount={attentionCount}
          totalChannels={totalChannels}
          healthyChannels={healthyChannels}
          lastSampledAt={lastSampledAt}
          onNavigate={onCloseMobile}
        />
      </aside>
    </>
  )
}

function SidebarBody({
  collapsed,
  attentionCount,
  totalChannels,
  healthyChannels,
  lastSampledAt,
  onToggleCollapsed,
  onNavigate,
}: {
  collapsed: boolean
  attentionCount: number
  totalChannels: number
  healthyChannels: number
  lastSampledAt: string | null
  onToggleCollapsed?: () => void
  onNavigate?: () => void
}) {
  const active = resolveRouteMeta(useLocation().pathname).activeNavPath
  const { resolvedTheme, setTheme } = useTheme()
  const { authDisabled, logout, username } = useAuth()
  const isDark = resolvedTheme === "dark"

  return (
    <div className="flex h-full flex-col">
      <Brand collapsed={collapsed} />

      <nav className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-3 pt-3 pb-4" aria-label="主导航">
        {NAV_GROUPS.map((group, index) => (
          <div key={group.label} className={cn(index > 0 && (collapsed ? "mt-2.5 border-t border-sidebar-border pt-2.5" : "mt-5"))}>
            {collapsed ? null : (
              <p className="px-2.5 pb-1.5 text-[11px] font-medium tracking-wider uppercase text-muted-foreground/75">
                {group.label}
              </p>
            )}
            <ul className="space-y-0.5">
              {group.items.map((item) => {
                const Icon = ICONS[item.icon]
                const isActive = active === item.to
                const badge = item.badge === "channelAlerts" ? attentionCount : 0
                const link = (
                  <Link
                    to={item.to}
                    onClick={onNavigate}
                    aria-current={isActive ? "page" : undefined}
                    aria-label={collapsed ? item.label : undefined}
                    className={cn(
                      "relative flex h-9 items-center gap-2.5 rounded-lg px-2.5 text-[13.5px] outline-none transition-all duration-150 focus-visible:ring-2 focus-visible:ring-ring",
                      isActive
                        ? "bg-brand/10 font-medium text-brand before:absolute before:top-1.5 before:bottom-1.5 before:left-0 before:w-[3px] before:rounded-r-full before:bg-brand dark:bg-brand/15"
                        : "text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                    )}
                  >
                    <Icon className={cn("size-4 shrink-0", isActive ? "text-brand" : "opacity-70")} strokeWidth={1.8} />
                    {collapsed ? null : <span className="truncate">{item.label}</span>}
                    {badge > 0 ? (
                      collapsed ? (
                        <span className="absolute top-1.5 right-1.5 size-1.5 rounded-full bg-danger" />
                      ) : (
                        <span
                          className="ml-auto min-w-5 rounded-full bg-danger/12 px-1.5 text-center font-mono text-[11px] font-semibold leading-5 tabular-nums text-danger"
                          title={`${badge} 个渠道需要处理`}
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
        ))}
      </nav>

      {collapsed ? null : (
        <div className="px-3 pb-2.5">
          <Link
            to={attentionCount > 0 ? "/channels?status=attention" : "/channels"}
            onClick={onNavigate}
            className="flex items-center gap-2.5 rounded-xl border border-sidebar-border bg-card/80 px-3 py-2 text-xs shadow-xs transition-colors hover:border-brand/30 hover:bg-card"
          >
            <span
              className={cn(
                "size-2 shrink-0 rounded-full",
                attentionCount > 0 ? "bg-warning" : "status-pulse-dot bg-success",
              )}
            />
            <div className="min-w-0 flex-1">
              <p className="truncate font-medium text-foreground">
                {attentionCount > 0 ? `${attentionCount} 个渠道待处理` : "上游监控运行中"}
              </p>
              <p className="truncate font-mono text-[11px] tabular-nums text-muted-foreground">
                {totalChannels > 0
                  ? `${healthyChannels}/${totalChannels} 健康 · ${lastSampledAt ? `${relativeTime(lastSampledAt)}采集` : "待采集"}`
                  : "等待导入上游渠道"}
              </p>
            </div>
          </Link>
        </div>
      )}

      <div className={cn("flex gap-1 border-t border-sidebar-border p-3", collapsed ? "flex-col items-center" : "items-center")}>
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
    <div className={cn("flex h-16 shrink-0 items-center gap-3 border-b border-sidebar-border/70", collapsed ? "justify-center" : "px-4")}>
      <Link
        to="/"
        aria-label={title}
        className="flex size-8 shrink-0 items-center justify-center rounded-[10px] border border-teal-400/30 bg-linear-to-br from-slate-900 to-slate-800 text-teal-300 shadow-sm outline-none transition-transform duration-150 hover:scale-[1.03] focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
      >
        <Activity className="size-4" strokeWidth={2.35} />
      </Link>
      {collapsed ? null : (
        <div className="min-w-0 flex-1 leading-tight">
          <div className="flex items-center gap-1.5">
            <p className="truncate text-[14.5px] font-semibold tracking-tight text-foreground">{title}</p>
            {version ? (
              <button
                type="button"
                className="shrink-0 rounded-md bg-brand/10 px-1.5 py-0.5 font-mono text-[10.5px] font-medium tabular-nums text-brand transition-colors hover:bg-brand/15"
                onClick={check}
                disabled={checking}
                title="点击检测更新"
              >
                {checking ? "…" : `v${version}`}
              </button>
            ) : null}
          </div>
          {hasUpdate ? (
            <a
              href={info?.release_url?.trim() || info?.repo_url?.trim() || REPO_URL}
              target="_blank"
              rel="noopener noreferrer"
              className="mt-0.5 block truncate text-[11px] font-medium text-brand hover:underline"
            >
              可更新至 {info?.latest_version}
            </a>
          ) : (
            <p className="mt-0.5 truncate text-[11px] text-muted-foreground">上游调度控制台</p>
          )}
        </div>
      )}
    </div>
  )
}
