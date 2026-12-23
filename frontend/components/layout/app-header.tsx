import { useEffect, useMemo, useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { Bell, ChevronRight, Menu, Plus, RefreshCw, Search } from "lucide-react"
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
  onOpenCommand,
}: {
  channels: Channel[]
  attentionCount: number
  mobileOpen: boolean
  onOpenMobile: () => void
  onOpenCommand: () => void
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
    <header className="sticky top-0 z-20 border-b border-border/80 bg-background/80 backdrop-blur-md">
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

        <div className="flex min-w-0 flex-1 items-center gap-3">
          {meta.activeNavPath === "/channels" && meta.title === "渠道详情" ? (
            <nav aria-label="面包屑" className="flex min-w-0 items-center gap-1.5 text-sm">
              <Link to="/channels" className="shrink-0 text-muted-foreground transition-colors hover:text-brand">
                上游渠道
              </Link>
              <ChevronRight className="size-3.5 shrink-0 text-muted-foreground/60" />
              <span className="truncate font-semibold tracking-tight text-foreground">{channelName ?? "渠道详情"}</span>
            </nav>
          ) : (
            <div className="min-w-0">
              <h1 className="truncate text-[17px] leading-tight font-semibold tracking-tight">{title}</h1>
              {meta.description ? (
                <p className="mt-0.5 hidden truncate text-xs text-muted-foreground md:block">{meta.description}</p>
              ) : null}
            </div>
          )}
        </div>

        <button
          type="button"
          onClick={onOpenCommand}
          className="hidden h-9 w-64 items-center gap-2.5 rounded-xl border border-border bg-card/90 px-3 text-xs text-muted-foreground shadow-xs transition-all hover:border-brand/35 hover:text-foreground md:flex lg:w-76"
          aria-label="全局命令搜索 (⌘K)"
        >
          <Search className="size-3.5 shrink-0 opacity-75" />
          <span className="flex-1 truncate text-left">搜索渠道、网关组或操作…</span>
          <kbd className="rounded-md border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">
            ⌘K
          </kbd>
        </button>

        <div className="flex shrink-0 items-center gap-1">
          <Button
            variant="ghost"
            size="icon-sm"
            className="text-muted-foreground md:hidden"
            onClick={onOpenCommand}
            aria-label="搜索"
          >
            <Search className="size-4" strokeWidth={1.75} />
          </Button>
          <Tooltip delayDuration={200}>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                className="text-muted-foreground hover:text-foreground"
                aria-label="刷新视图"
                onClick={() => {
                  setSpinning(true)
                  refresh()
                  window.setTimeout(() => setSpinning(false), 800)
                }}
              >
                <span className="hidden font-mono text-xs tabular-nums xl:inline">
                  {sampledAt ? `${relativeTime(sampledAt)}采集` : "尚未采集"}
                </span>
                <RefreshCw className={cn("size-4", spinning && "animate-spin")} strokeWidth={1.75} />
              </Button>
            </TooltipTrigger>
            <TooltipContent side="bottom" className="max-w-64">
              重新读取最新快照。要立即向上游采集，请在渠道上点「同步」。
            </TooltipContent>
          </Tooltip>
          <Button asChild variant="ghost" size="icon-sm" className="relative text-muted-foreground hover:text-foreground">
            <Link to="/alerts" aria-label={attentionCount > 0 ? `告警与公告，${attentionCount} 个渠道需要处理` : "告警与公告"}>
              <Bell className="size-4" strokeWidth={1.75} />
              {attentionCount > 0 ? (
                <span className="absolute top-1.5 right-1.5 size-2 rounded-full border-2 border-background bg-danger" />
              ) : null}
            </Link>
          </Button>
          <Button size="sm" className="ml-1.5 rounded-xl" onClick={openAdd} aria-label="导入渠道">
            <Plus className="size-4" />
            <span className="hidden sm:inline">导入渠道</span>
          </Button>
        </div>
      </div>
    </header>
  )
}
