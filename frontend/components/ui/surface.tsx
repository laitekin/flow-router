"use client"

import { createContext, useContext, type ComponentProps } from "react"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { cn } from "@/lib/utils"

/**
 * Surface 让同一份业务组件既能作为弹窗打开，也能平铺在页面里（embedded）。
 * 平铺时不渲染遮罩、焦点陷阱和标题区：页面自己已经有标题了。
 */
const EmbeddedContext = createContext(false)

export function Surface({ embedded = false, children, ...props }: ComponentProps<typeof Dialog> & { embedded?: boolean }) {
  return (
    <EmbeddedContext.Provider value={embedded}>
      {embedded ? children : <Dialog {...props}>{children}</Dialog>}
    </EmbeddedContext.Provider>
  )
}

export function SurfaceContent({ children, className, ...props }: ComponentProps<typeof DialogContent>) {
  if (useContext(EmbeddedContext)) return <div className="grid min-w-0 grid-cols-1 gap-4 [&>*]:min-w-0">{children}</div>
  return (
    <DialogContent className={className} {...props}>
      {children}
    </DialogContent>
  )
}

export function SurfaceHeader(props: ComponentProps<typeof DialogHeader>) {
  return useContext(EmbeddedContext) ? null : <DialogHeader {...props} />
}

export function SurfaceTitle(props: ComponentProps<typeof DialogTitle>) {
  return useContext(EmbeddedContext) ? null : <DialogTitle {...props} />
}

export function SurfaceDescription(props: ComponentProps<typeof DialogDescription>) {
  return useContext(EmbeddedContext) ? null : <DialogDescription {...props} />
}

export function SurfaceFooter({ className, ...props }: ComponentProps<typeof DialogFooter>) {
  return <DialogFooter className={cn(className)} {...props} />
}
