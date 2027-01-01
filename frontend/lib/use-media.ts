import { useSyncExternalStore } from "react"

export function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (notify) => {
      const m = window.matchMedia(query)
      m.addEventListener("change", notify)
      return () => m.removeEventListener("change", notify)
    },
    () => window.matchMedia(query).matches,
  )
}

/** CSS 动效由 globals.css 统一关；用 JS 做的要自己看这个。 */
export const useCalm = () => useMedia("(prefers-reduced-motion: reduce)")
