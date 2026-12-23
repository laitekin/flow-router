import { useEffect } from "react"
import { useNavigate } from "react-router-dom"
import { useTheme } from "next-themes"
import { Moon, Plus, RefreshCw, Sun } from "lucide-react"
import { NAV_ICONS } from "@/components/layout/app-sidebar"
import {
  CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandSeparator,
} from "@/components/ui/command"
import { Amount } from "@/components/ui/amount"
import { ChannelAvatar } from "@/components/monitor/channel-bits"
import { channelHost, channelStatusOf, type AlertIndex } from "@/components/monitor/channel-list-utils"
import { useAddChannel } from "@/lib/add-channel-context"
import type { Channel } from "@/lib/api-types"
import { NAV_GROUPS } from "@/lib/navigation"
import { useGatewayGroups } from "@/lib/queries"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { cn } from "@/lib/utils"

const ALL_NAV_ITEMS = NAV_GROUPS.flatMap((group) => group.items)

interface CommandPaletteProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channels: Channel[]
  alerts: AlertIndex
}

export function CommandPalette({ open, onOpenChange, channels, alerts }: CommandPaletteProps) {
  const navigate = useNavigate()
  const { resolvedTheme, setTheme } = useTheme()
  const { openAdd } = useAddChannel()
  const refresh = useTriggerRefresh()
  const groupsQuery = useGatewayGroups(open)
  const groups = groupsQuery.data?.items ?? []
  const isDark = resolvedTheme === "dark"

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault()
        onOpenChange(!open)
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [open, onOpenChange])

  function run(fn: () => void) {
    onOpenChange(false)
    fn()
  }

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title="搜索"
      description="快速搜索并跳转到上游渠道、网关组、页面或执行常用操作"
      className="sm:max-w-xl"
    >
      <CommandInput placeholder="搜索渠道、网关组、页面或操作…" />
      <CommandList className="max-h-[380px] pb-2">
        <CommandEmpty className="py-10 text-center text-sm text-muted-foreground">没有匹配的结果</CommandEmpty>

        {channels.length > 0 ? (
          <CommandGroup heading="上游渠道">
            {channels.map((channel) => {
              const alert = alerts[`channel:${channel.id}`]
              const status = channelStatusOf(channel, alert?.level)
              const host = channelHost(channel.site_url)
              return (
                <CommandItem
                  key={channel.id}
                  value={`channel ${channel.name} ${host} ${channel.username}`}
                  onSelect={() => run(() => navigate(`/channels/${channel.id}`))}
                  className="gap-3 rounded-lg"
                >
                  <ChannelAvatar name={channel.name} />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="truncate font-medium">{channel.name}</span>
                      {!channel.monitor_enabled ? (
                        <span className="text-xs text-muted-foreground">已暂停</span>
                      ) : status === "failed" ? (
                        <span className="text-xs text-danger">登录失败</span>
                      ) : status === "low" ? (
                        <span className="text-xs text-warning">余额偏低</span>
                      ) : null}
                    </div>
                    {host ? <p className="truncate text-xs text-muted-foreground">{host}</p> : null}
                  </div>
                  <span
                    className={cn(
                      "text-sm font-medium",
                      status === "failed" || alert?.level === "exhausted" || alert?.level === "critical"
                        ? "text-danger"
                        : status === "low"
                          ? "text-warning"
                          : "text-foreground",
                    )}
                  >
                    <Amount value={channel.last_balance} />
                  </span>
                </CommandItem>
              )
            })}
          </CommandGroup>
        ) : null}

        {groups.length > 0 ? (
          <>
            <CommandSeparator />
            <CommandGroup heading="网关组">
              {groups.map((group) => (
                <CommandItem
                  key={group.id}
                  value={`group ${group.name} ${group.description ?? ""}`}
                  onSelect={() => run(() => navigate(`/gateway/groups?group=${group.id}&tab=routes`))}
                  className="gap-3 rounded-lg"
                >
                  <span
                    className={cn(
                      "size-2 shrink-0 rounded-full",
                      group.status === "active" ? "bg-success" : "bg-muted-foreground/40",
                    )}
                  />
                  <span className="truncate font-medium">{group.name}</span>
                  {group.description ? (
                    <span className="truncate text-xs text-muted-foreground">{group.description}</span>
                  ) : null}
                                  </CommandItem>
              ))}
            </CommandGroup>
          </>
        ) : null}

        <CommandSeparator />
        <CommandGroup heading="页面导航">
          {ALL_NAV_ITEMS.map((item) => {
            const Icon = NAV_ICONS[item.icon]
            return (
              <CommandItem
                key={item.to}
                value={`page ${item.label} ${item.description} ${item.to}`}
                onSelect={() => run(() => navigate(item.to))}
                className="gap-3 rounded-lg"
              >
                <Icon className="size-4 text-muted-foreground" strokeWidth={1.75} />
                <span>{item.label}</span>
                <span className="truncate text-xs text-muted-foreground">{item.description}</span>
              </CommandItem>
            )
          })}
        </CommandGroup>

        <CommandSeparator />
        <CommandGroup heading="快捷操作">
          <CommandItem
            value="action 导入渠道 add import channel"
            onSelect={() => run(openAdd)}
            className="gap-3 rounded-lg"
          >
            <Plus className="size-4 text-brand" />
            <span>导入新渠道</span>
          </CommandItem>
          <CommandItem
            value="action 刷新数据 refresh reload"
            onSelect={() => run(refresh)}
            className="gap-3 rounded-lg"
          >
            <RefreshCw className="size-4 text-muted-foreground" />
            <span>刷新数据</span>
          </CommandItem>
          <CommandItem
            value="action 切换主题 dark light theme 深色 浅色"
            onSelect={() => run(() => setTheme(isDark ? "light" : "dark"))}
            className="gap-3 rounded-lg"
          >
            {isDark ? <Sun className="size-4 text-warning" /> : <Moon className="size-4 text-muted-foreground" />}
            <span>{isDark ? "切换到浅色模式" : "切换到深色模式"}</span>
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  )
}
