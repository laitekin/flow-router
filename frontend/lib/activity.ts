import { useEffect, useSyncExternalStore } from "react"

/** 很快就好的不提示；一旦提示了就至少停一会儿。不然都是一闪而过。 */
export const SHOW_AFTER = 200
export const HOLD_FOR = 400

/** 数有几件事在做，决定进度条什么时候出现、什么时候收起。 */
export function createActivity(now: () => number = Date.now) {
  let count = 0
  let shownAt: number | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  const listeners = new Set<() => void>()
  const show = (on: boolean) => {
    if (on === (shownAt !== null)) return
    shownAt = on ? now() : null
    listeners.forEach((l) => l())
  }
  const settle = () => {
    clearTimeout(timer)
    if (count > 0 && shownAt === null) timer = setTimeout(() => show(true), SHOW_AFTER)
    if (count === 0 && shownAt !== null) timer = setTimeout(() => show(false), Math.max(0, HOLD_FOR - (now() - shownAt)))
  }
  return {
    begin() {
      count++
      if (count === 1) settle()
      let done = false
      return () => {
        if (done) return
        done = true
        count--
        if (count === 0) settle()
      }
    },
    visible: () => shownAt !== null,
    subscribe(l: () => void) {
      listeners.add(l)
      return () => { listeners.delete(l) }
    },
  }
}

const activity = createActivity()

/** active 为真的时候算一件正在做的事。后台每 30 秒的静默刷新不要报进来。 */
export function useBusy(active: boolean) {
  useEffect(() => (active ? activity.begin() : undefined), [active])
}

export const useActivityVisible = () => useSyncExternalStore(activity.subscribe, activity.visible)
