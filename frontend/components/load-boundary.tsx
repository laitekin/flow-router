import { Component, type ReactNode } from "react"
import { Skeleton } from "@/components/ui/skeleton"
import { useActivityVisible } from "@/lib/activity"
import { cn } from "@/lib/utils"

/**
 * 首次加载时的页面轮廓。等 200 毫秒还没好才淡入（见 globals.css 的 .wait-in），很快就好的不闪。
 * page 一般页面；table 只有一张表；block 弹窗或卡片里的一小块。
 */
export function LoadingPanel({ fullPage = false, shape = "page", label = "页面加载中…" }: {
  fullPage?: boolean
  shape?: "page" | "table" | "block"
  label?: string
}) {
  return (
    <div role="status" aria-live="polite" className={cn("wait-in", fullPage && "min-h-screen p-6")}>
      <span className="sr-only">{label}</span>
      <div aria-hidden className="space-y-4">
        {shape === "page" ? (
          <>
            <Skeleton className="h-9 w-56" />
            <div className="rounded-2xl border border-border bg-card p-5 shadow-card">
              <Skeleton className="h-5 w-2/5" />
              <Skeleton className="mt-4 h-44 w-full" />
            </div>
          </>
        ) : null}
        {shape === "block" ? <RowsSkeleton rows={3} /> : (
          <div className="overflow-hidden rounded-2xl border border-border bg-card shadow-card"><RowsSkeleton rows={shape === "table" ? 8 : 4} /></div>
        )}
      </div>
    </div>
  )
}

/** 列表或表格的几行轮廓，长短错开。放在已有的卡片里用。 */
export function RowsSkeleton({ rows = 4, className }: { rows?: number; className?: string }) {
  return (
    <div role="status" aria-label="加载中" className={cn("wait-in divide-y divide-border", className)}>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex items-center gap-4 px-5 py-4">
          <Skeleton className="size-8 shrink-0 rounded-lg" />
          <div className="min-w-0 flex-1 space-y-2">
            <Skeleton className={cn("h-3.5", ["w-2/5", "w-1/3", "w-1/2"][i % 3])} />
            <Skeleton className={cn("h-3", ["w-3/5", "w-2/3", "w-2/5"][i % 3])} />
          </div>
          <Skeleton className="h-3.5 w-16" />
        </div>
      ))}
    </div>
  )
}

/** 换了筛选、新数据还没到：旧内容留在原地，变淡一点，不能点。 */
export function Fresh({ stale, className, children }: { stale: boolean; className?: string; children: ReactNode }) {
  return <div aria-busy={stale} className={cn("transition-opacity duration-200", stale && "pointer-events-none opacity-55 delay-200", className)}>{children}</div>
}

/** 顶栏下沿的细进度条，任何页面在取新内容时都会出现。 */
export function TopProgress() {
  const on = useActivityVisible()
  return <div aria-hidden className={cn("top-progress absolute inset-x-0 -bottom-px h-0.5 overflow-hidden transition-opacity duration-200", on ? "opacity-100" : "opacity-0")} data-on={on} />
}

export function LoadFailed() {
  return <section role="alert" className="mx-auto my-6 max-w-xl space-y-3 rounded-2xl border border-border bg-card p-6 text-foreground">
    <h2 className="text-base font-semibold">页面暂时无法加载</h2>
    <p className="text-sm leading-6 text-muted-foreground">可能是网络中断或页面版本更新。请确认网络后刷新重试；刷新会丢弃尚未保存的输入。</p>
    <button type="button" onClick={() => window.location.reload()}
      className="min-h-11 cursor-pointer rounded-md bg-primary px-4 text-sm font-medium text-primary-foreground transition-transform duration-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring active:scale-[0.97]">
      刷新页面重试
    </button>
  </section>
}

// A stale deployment chunk or a temporary network failure must not leave a
// blank page. Refresh is explicit, never automatic while a form is being edited.
export class LoadBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() { return { failed: true } }
  render() {
    if (!this.state.failed) return this.props.children
    return <LoadFailed />
  }
}
