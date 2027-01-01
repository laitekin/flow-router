import { useEffect, useRef, type KeyboardEvent, type ReactNode } from "react"
import { ArrowLeft, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { useMedia } from "@/lib/use-media"

/** 点这些会打开详情；方向键在它们上面或详情里时换条目。 */
export const DETAIL_TRIGGER = { "data-detail-trigger": "" }

/**
 * 列表和详情同屏。宽屏时详情在右边，列表照样能点；窄屏时是从右边滑出来的抽屉。
 * ↑ ↓ 换一条，Esc 关闭，关闭后焦点回到原来那一条。
 */
export function SplitDetail({ open, title, badge, onClose, onMove, onBack, detail, children }: {
  open: boolean
  title: ReactNode
  badge?: ReactNode
  onClose: () => void
  /** 没有上一条下一条就不传 */
  onMove?: (step: 1 | -1) => void
  /** 从一条详情点进了另一条时，退回去 */
  onBack?: () => void
  detail: ReactNode
  children: ReactNode
}) {
  const wide = useMedia("(min-width: 1280px)")
  const aside = useRef<HTMLElement>(null)
  const opener = useRef<HTMLElement | null>(null)

  useEffect(() => {
    if (!open || !wide) return
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    aside.current?.focus({ preventScroll: true })
    return () => { if (opener.current?.isConnected) opener.current.focus({ preventScroll: true }) }
  }, [open, wide])

  // 详情里点的按钮会随着换条目消失，焦点掉了就接回来，方向键才一直能用
  useEffect(() => {
    if (open && wide && document.activeElement === document.body) aside.current?.focus({ preventScroll: true })
  })

  // 焦点在页面哪里都能用 Esc 关；上面盖着弹窗或下拉时归它们
  const close = useRef(onClose)
  useEffect(() => { close.current = onClose })
  useEffect(() => {
    if (!open || !wide) return
    const onEsc = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape" && !e.defaultPrevented && !document.querySelector("[role=dialog], [role=alertdialog], [role=listbox], [role=menu]")) close.current()
    }
    window.addEventListener("keydown", onEsc)
    return () => window.removeEventListener("keydown", onEsc)
  }, [open, wide])

  function onKeyDown(e: KeyboardEvent) {
    if (!open || e.defaultPrevented) return
    const el = e.target as HTMLElement
    if (!onMove || (e.key !== "ArrowDown" && e.key !== "ArrowUp") || el.closest("input, textarea, [role=tab], [role=combobox], [role=listbox]")) return
    if (!el.closest("[data-split-detail], [data-detail-trigger]")) return
    e.preventDefault()
    onMove(e.key === "ArrowDown" ? 1 : -1)
  }

  const back = onBack ? <Button variant="ghost" size="icon-sm" className="-ml-2" aria-label="返回上一条" onClick={onBack}><ArrowLeft className="size-4" /></Button> : null
  const hint = onMove ? <p className="px-5 pb-5 text-xs text-muted-foreground max-xl:hidden">↑ ↓ 换一条，Esc 关闭</p> : null
  return (
    <div onKeyDown={onKeyDown} className={open && wide ? "grid grid-cols-[minmax(0,1fr)_25rem] items-start gap-4" : undefined}>
      <div className="min-w-0 space-y-4">{children}</div>
      {open && wide ? (
        <aside ref={aside} tabIndex={-1} data-split-detail aria-label="详情"
          className="sticky top-20 max-h-[calc(100dvh-6rem)] overflow-y-auto overscroll-contain rounded-2xl border border-border bg-card shadow-lg outline-none animate-in fade-in-0 slide-in-from-right-6 duration-[250ms]">
          <header className="sticky top-0 z-10 flex items-center gap-2 bg-card/90 px-5 pt-4 pb-3 backdrop-blur">
            {back}
            <h2 className="min-w-0 flex-1 text-[15px] font-semibold break-words">{title}</h2>
            {badge}
            <Button variant="ghost" size="icon-sm" className="-mr-2" aria-label="关闭详情" onClick={onClose}><X className="size-4" /></Button>
          </header>
          {detail}
          {hint}
        </aside>
      ) : null}
      {wide ? null : (
        <Sheet open={open} onOpenChange={(v) => { if (!v) onClose() }}>
          <SheetContent side="right" data-split-detail className="w-full gap-0 overflow-y-auto bg-card data-[state=closed]:duration-200 data-[state=open]:duration-[250ms] sm:max-w-md">
            <SheetHeader className="flex-row items-center gap-2 px-5 pt-4 pr-12 pb-3">
              {back}
              <SheetTitle className="min-w-0 text-[15px] break-words">{title}</SheetTitle>{badge}
              <SheetDescription className="sr-only">详情</SheetDescription>
            </SheetHeader>
            {detail}
          </SheetContent>
        </Sheet>
      )}
    </div>
  )
}
