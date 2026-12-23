/**
 * 柔和色板（Linear 式彩色标签）：淡色底 + 同色系文字 + 低透明度描边，不用实心填充。
 * 界面是黑白灰：blue / sky / violet 用来区分类别而不是表达状态，所以落到由深到浅的灰阶；
 * 只有 emerald / amber / orange / rose 这些状态色保留颜色。
 * 类名必须写全，Tailwind 才能扫描到。
 */
export type SoftColor = "emerald" | "sky" | "violet" | "amber" | "rose" | "orange" | "blue" | "slate"

export interface SoftTone {
  /** 小标签：淡底 + 彩字 + 淡描边 */
  badge: string
  /** 大块表面（卡片 / chip）：极淡底 + 彩色描边 */
  surface: string
  /** 仅文字 */
  text: string
  /** 实心小点 / 竖条 */
  dot: string
}

export const SOFT: Record<SoftColor, SoftTone> = {
  emerald: {
    badge: "border-emerald-200 dark:border-emerald-800 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
    surface: "border-emerald-200 dark:border-emerald-800 bg-emerald-500/[0.04] dark:bg-emerald-400/[0.06]",
    text: "text-emerald-700 dark:text-emerald-300",
    dot: "bg-emerald-500 dark:bg-emerald-400",
  },
  sky: {
    badge: "border-border bg-foreground/5 text-foreground/80",
    surface: "border-border bg-foreground/[0.02]",
    text: "text-foreground/80",
    dot: "bg-zinc-500 dark:bg-zinc-400",
  },
  violet: {
    badge: "border-border bg-foreground/[0.03] text-muted-foreground",
    surface: "border-border bg-foreground/[0.02]",
    text: "text-muted-foreground",
    dot: "bg-zinc-400 dark:bg-zinc-500",
  },
  amber: {
    badge: "border-amber-200 dark:border-amber-800 bg-amber-500/10 text-amber-800 dark:text-amber-300",
    surface: "border-amber-200 dark:border-amber-800 bg-amber-500/[0.05] dark:bg-amber-400/[0.06]",
    text: "text-amber-700 dark:text-amber-300",
    dot: "bg-amber-500 dark:bg-amber-400",
  },
  rose: {
    badge: "border-rose-200 dark:border-rose-800 bg-rose-500/10 text-rose-700 dark:text-rose-300",
    surface: "border-rose-200 dark:border-rose-800 bg-rose-500/[0.04] dark:bg-rose-400/[0.06]",
    text: "text-rose-700 dark:text-rose-300",
    dot: "bg-rose-500 dark:bg-rose-400",
  },
  orange: {
    badge: "border-orange-200 dark:border-orange-800 bg-orange-500/10 text-orange-700 dark:text-orange-300",
    surface: "border-orange-200 dark:border-orange-800 bg-orange-500/[0.04] dark:bg-orange-400/[0.06]",
    text: "text-orange-700 dark:text-orange-300",
    dot: "bg-orange-500 dark:bg-orange-400",
  },
  blue: {
    badge: "border-border bg-foreground/8 text-foreground",
    surface: "border-border bg-foreground/[0.02]",
    text: "text-foreground",
    dot: "bg-zinc-800 dark:bg-zinc-200",
  },
  slate: {
    badge: "border-slate-200 dark:border-slate-800 bg-slate-500/10 text-slate-700 dark:text-slate-300",
    surface: "border-slate-200 dark:border-slate-800 bg-slate-500/[0.04] dark:bg-slate-400/[0.06]",
    text: "text-slate-700 dark:text-slate-300",
    dot: "bg-slate-400 dark:bg-slate-500",
  },
}
