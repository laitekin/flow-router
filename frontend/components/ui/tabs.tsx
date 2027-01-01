import * as React from 'react'
import * as TabsPrimitive from '@radix-ui/react-tabs'

import { cn } from '@/lib/utils'

function Tabs({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Root>) {
  return (
    <TabsPrimitive.Root
      data-slot="tabs"
      className={cn('flex flex-col gap-2', className)}
      {...props}
    />
  )
}

/** 选中的底色（或下划线）是一个滑块，切换时滑过去。位置跟着选中项量，量好之前用选中项自己的样式。 */
function useSlider(list: React.RefObject<HTMLDivElement | null>) {
  const [box, setBox] = React.useState<{ left: number; width: number } | null>(null)
  const [moving, setMoving] = React.useState(false)
  React.useLayoutEffect(() => {
    const el = list.current
    if (!el) return
    const measure = () => {
      const on = el.querySelector<HTMLElement>(':scope > [data-slot="tabs-trigger"][data-state="active"]')
      setBox((old) => {
        const next = on ? { left: on.offsetLeft, width: on.offsetWidth } : null
        return old?.left === next?.left && old?.width === next?.width ? old : next
      })
    }
    measure()
    const size = new ResizeObserver(measure)
    size.observe(el)
    const state = new MutationObserver((list) => {
      // 只有换了选中项才滑；文字变长之类的直接到位
      if (list.some((m) => m.attributeName === 'data-state')) setMoving(true)
      measure()
    })
    state.observe(el, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['data-state'] })
    return () => { size.disconnect(); state.disconnect() }
  }, [list])
  return { box, moving, stop: () => setMoving(false) }
}

function TabsList({
  className,
  children,
  variant = 'pill',
  ...props
}: React.ComponentProps<typeof TabsPrimitive.List> & { variant?: 'pill' | 'underline' }) {
  const ref = React.useRef<HTMLDivElement>(null)
  const { box, moving, stop } = useSlider(ref)
  return (
    <TabsPrimitive.List
      ref={ref}
      data-slot="tabs-list"
      data-slider={box ? '' : undefined}
      className={cn(
        'group/tabs bg-muted text-muted-foreground relative inline-flex h-9 w-fit max-w-full items-center justify-start overflow-x-auto rounded-lg p-[3px]',
        className,
      )}
      {...props}
    >
      {box ? (
        <span
          aria-hidden
          data-slot="tabs-slider"
          onTransitionEnd={stop}
          style={{ width: box.width, transform: `translateX(${box.left}px)` }}
          className={cn(
            'absolute left-0',
            variant === 'pill' ? 'bg-card dark:border-input dark:bg-input/30 top-[3px] bottom-[3px] rounded-md border border-transparent shadow-sm' : 'bg-brand bottom-0 h-0.5',
            moving && 'transition-[transform,width] duration-200')}
        />
      ) : null}
      {children}
    </TabsPrimitive.List>
  )
}

function TabsTrigger({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      className={cn(
        "data-[state=active]:bg-card dark:data-[state=active]:text-foreground focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:outline-ring dark:data-[state=active]:border-input dark:data-[state=active]:bg-input/30 group-data-slider/tabs:data-[state=active]:border-transparent group-data-slider/tabs:data-[state=active]:bg-transparent group-data-slider/tabs:data-[state=active]:shadow-none relative text-foreground dark:text-muted-foreground inline-flex h-[calc(100%-1px)] min-w-max flex-1 items-center justify-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 disabled:pointer-events-none disabled:opacity-50 data-[state=active]:shadow-sm [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        className,
      )}
      {...props}
    />
  )
}

function TabsContent({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Content>) {
  return (
    <TabsPrimitive.Content
      data-slot="tabs-content"
      className={cn('flex-1 outline-none', className)}
      {...props}
    />
  )
}

export { Tabs, TabsList, TabsTrigger, TabsContent }
