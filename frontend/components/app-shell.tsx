"use client"

import { Suspense, useEffect, useState } from "react"
import { Outlet, useLocation } from "react-router-dom"
import { AppHeader } from "@/components/layout/app-header"
import { AppSidebar } from "@/components/layout/app-sidebar"
import { CommandPalette } from "@/components/layout/command-palette"
import { LoadBoundary, LoadingPanel } from "@/components/load-boundary"
import { indexBalanceAlerts } from "@/components/monitor/balance-runway"
import { needsAttention } from "@/components/monitor/channel-list-utils"
import { useWebAlerts } from "@/components/monitor/use-web-alerts"
import { AddChannelProvider } from "@/lib/add-channel-context"
import { SIDEBAR_COLLAPSED_STORAGE_KEY } from "@/lib/navigation"
import { useBalanceAlerts, useCacheWriteSummary, useOpenIncidents, useChannels } from "@/lib/queries"
import { cn } from "@/lib/utils"

/** 所有路由共享的外壳：可折叠侧边栏 + 顶部标题栏 + 内容区。 */
export function AppShell() {
  const { pathname } = useLocation()
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY) === "1")
  const [mobileOpen, setMobileOpen] = useState(false)
  const [searchOpen, setSearchOpen] = useState(false)
  const channelsData = useChannels().data
  const channels = channelsData ?? []
  const balanceAlerts = useBalanceAlerts().data?.items
  const alerts = indexBalanceAlerts(balanceAlerts)
  const attentionCount = channels.filter((channel) => needsAttention(channel, alerts)).length
  const cacheWrites = useCacheWriteSummary().data
  useWebAlerts(channelsData ?? undefined, balanceAlerts, cacheWrites, useOpenIncidents().data)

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
          cacheWriteCount={cacheWrites?.count ?? 0}
          onToggleCollapsed={toggleCollapsed}
          onCloseMobile={() => setMobileOpen(false)}
        />
        <div className={cn("transition-[padding] duration-200 ease-out", collapsed ? "lg:pl-16" : "lg:pl-52")}>
          <AppHeader
            channels={channels}
            attentionCount={attentionCount}
            mobileOpen={mobileOpen}
            onOpenMobile={() => setMobileOpen(true)}
            onOpenSearch={() => setSearchOpen(true)}
          />
          <main className="mx-auto max-w-[100rem] px-4 py-6 sm:px-6 sm:py-7">
            <LoadBoundary key={pathname}>
              <Suspense fallback={<LoadingPanel />}>
                <div className="page-in space-y-6"><Outlet /></div>
              </Suspense>
            </LoadBoundary>
          </main>
        </div>
        <CommandPalette open={searchOpen} onOpenChange={setSearchOpen} channels={channels} alerts={alerts} />
      </div>
    </AddChannelProvider>
  )
}
