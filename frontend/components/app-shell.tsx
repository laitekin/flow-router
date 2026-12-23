"use client"

import { Suspense, useEffect, useMemo, useState } from "react"
import { Outlet, useLocation } from "react-router-dom"
import { AppHeader } from "@/components/layout/app-header"
import { AppSidebar } from "@/components/layout/app-sidebar"
import { CommandPalette } from "@/components/layout/command-palette"
import { LoadBoundary, LoadingPanel } from "@/components/load-boundary"
import { indexBalanceAlerts } from "@/components/monitor/balance-runway"
import { channelStatusOf, needsAttention } from "@/components/monitor/channel-list-utils"
import { AddChannelProvider } from "@/lib/add-channel-context"
import { SIDEBAR_COLLAPSED_STORAGE_KEY } from "@/lib/navigation"
import { useBalanceAlerts, useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

/** 所有路由共享的外壳：可折叠侧边栏 + 顶部标题栏 + ⌘K 命令面板 + 环境微光内容区。 */
export function AppShell() {
  const { pathname } = useLocation()
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY) === "1")
  const [mobileOpen, setMobileOpen] = useState(false)
  const [cmdOpen, setCmdOpen] = useState(false)
  const channels = useChannels().data ?? []
  const alerts = indexBalanceAlerts(useBalanceAlerts().data?.items)
  const attentionCount = channels.filter((channel) => needsAttention(channel, alerts)).length
  const healthyChannels = channels.filter(
    (channel) => channel.monitor_enabled && channelStatusOf(channel, alerts[`channel:${channel.id}`]?.level) === "healthy",
  ).length
  const lastSampledAt = useMemo(() => {
    let best: string | null = null
    for (const { last_balance_at: at } of channels) {
      if (at && (!best || new Date(at) > new Date(best))) best = at
    }
    return best
  }, [channels])

  useEffect(() => {
    setMobileOpen(false)
    window.scrollTo(0, 0)
  }, [pathname])

  function toggleCollapsed() {
    setCollapsed(!collapsed)
    localStorage.setItem(SIDEBAR_COLLAPSED_STORAGE_KEY, collapsed ? "0" : "1")
  }

  return (
    <AddChannelProvider>
      <div className="min-h-screen bg-background">
        <AppSidebar
          collapsed={collapsed}
          mobileOpen={mobileOpen}
          attentionCount={attentionCount}
          totalChannels={channels.length}
          healthyChannels={healthyChannels}
          lastSampledAt={lastSampledAt}
          onToggleCollapsed={toggleCollapsed}
          onCloseMobile={() => setMobileOpen(false)}
        />
        <div className={cn("app-ambient-canvas min-h-screen transition-[padding] duration-200 ease-out", collapsed ? "lg:pl-16" : "lg:pl-60")}>
          <AppHeader
            channels={channels}
            attentionCount={attentionCount}
            mobileOpen={mobileOpen}
            onOpenMobile={() => setMobileOpen(true)}
            onOpenCommand={() => setCmdOpen(true)}
          />
          <main className="mx-auto max-w-[100rem] space-y-6 px-4 py-6 sm:px-6 lg:px-8">
            <LoadBoundary key={pathname}>
              <Suspense fallback={<LoadingPanel />}>
                <Outlet />
              </Suspense>
            </LoadBoundary>
          </main>
        </div>
        <CommandPalette open={cmdOpen} onOpenChange={setCmdOpen} channels={channels} alerts={alerts} />
      </div>
    </AddChannelProvider>
  )
}
