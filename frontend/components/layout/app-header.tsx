import { useEffect, useMemo, useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { Bell, ChevronLeft, Menu, Plus, RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useAddChannel } from "@/lib/add-channel-context"
import type { Channel } from "@/lib/api-types"
import { relativeTime } from "@/lib/format"
import { resolveRouteMeta } from "@/lib/navigation"
import { useAppVersion } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

function latestSample(channels: Channel[]): string | null {
  let best: string | null = null
  for (const { last_balance_at: at } of channels) {
    if (at && (!best || new Date(at) > new Date(best))) best = at
  }
  return best
}

export function AppHeader({
  channels,
  attentionCount,
  mobileOpen,
  onOpenMobile,
}: {
  channels: Channel[]
  attentionCount: number
  mobileOpen: boolean
  onOpenMobile: () => void
}) {
  const meta = resolveRouteMeta(useLocation().pathname)
  const channelName = meta.channelID ? channels.find((c) => c.id === meta.channelID)?.name : undefined
  const title = channelName ?? meta.title
  const refresh = useTriggerRefresh()
  const { openAdd } = useAddChannel()
  const [spinning, setSpinning] = useState(false)
  const appTitle = useAppVersion().data?.title?.trim() || "Flow-Router"
  const sampledAt = useMemo(() => latestSample(channels), [channels])

  useEffect(() => {
    document.title = `${title} · ${appTitle}`
  }, [title, appTitle])

  return (
    <header className="sticky top-0 z-20 border-b border-border bg-background/85 backdrop-blur-md">
      <div className="mx-auto flex h-16 max-w-[100rem] items-center gap-3 px-4 sm:px-6 lg:px-8">
        <Button
          variant="ghost"
          size="icon"
          className="-ml-2 lg:hidden"
          onClick={onOpenMobile}
          aria-label="打开导航"
          aria-expanded={mobileOpen}
          aria-controls="mobile-nav"
        >
          <Menu className="size-5" />
        </Button>

        <div className="flex min-w-0 flex-1 items-baseline gap-3">
          {meta.activeNavPath === "/channels" && meta.title === "渠道详情" ? (
            <Link to="/channels" className="-ml-1 flex items-center gap-1 rounded-md text-sm text-muted-foreground transition-colors hover:text-foreground">
              <ChevronLeft className="size-4" />
              上游渠道
            </Link>
          ) : (
            <>
              <h1 className="shrink-0 text-lg font-semibold tracking-tight">{title}</h1>
              <p className="hidden truncate text-sm text-muted-foreground md:block">{meta.description}</p>
            </>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1">
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="text-muted-foreground"
                aria-label="刷新视图"
                onClick={() => {
                  setSpinning(true)
                  refresh()
                  window.setTimeout(() => setSpinning(false), 800)
                }}
              >
                <span className="hidden text-xs tabular-nums xl:inline">{sampledAt ? `${relativeTime(sampledAt)}采集` : "尚未采集"}</span>
                <RefreshCw className={cn("size-4", spinning && "animate-spin")} strokeWidth={1.75} />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="max-w-64">
              重新读取最新快照。要立即向上游采集，请在渠道上点「同步」。
            </TooltipContent>
          </Tooltip>
          <Button asChild variant="ghost" size="icon-sm" className="relative text-muted-foreground">
            <Link to="/alerts" aria-label={attentionCount > 0 ? `告警与公告，${attentionCount} 个渠道需要处理` : "告警与公告"}>
              <Bell className="size-4" strokeWidth={1.75} />
              {attentionCount > 0 ? <span className="absolute top-1.5 right-1.5 size-2 rounded-full border-2 border-background bg-danger" /> : null}
            </Link>
          </Button>
          <Button size="sm" className="ml-2" onClick={openAdd} aria-label="导入渠道">
            <Plus className="size-4" />
            <span className="hidden sm:inline">导入渠道</span>
          </Button>
        </div>
      </div>
    </header>
  )
}
