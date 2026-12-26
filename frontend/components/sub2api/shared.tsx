import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

export const errorText = (e: unknown) => (e instanceof Error ? e.message : "操作失败")

export function Chip({ active, onClick, children }: { active: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        "inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-sm outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
        active ? "border-foreground bg-foreground text-background" : "border-border hover:bg-accent",
      )}
    >
      {children}
    </button>
  )
}
