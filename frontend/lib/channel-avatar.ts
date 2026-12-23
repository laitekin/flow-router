/**
 * 渠道彩色首字母徽标（参考 OpenRouter 厂商徽标）：
 * 同名渠道在仪表盘、列表、详情与 ⌘K 面板里保持一致的渐变色与首字，扫读辨识度更高。
 */

const GRADIENTS = [
  "from-teal-600 to-cyan-600",
  "from-sky-600 to-indigo-600",
  "from-violet-600 to-purple-600",
  "from-emerald-600 to-teal-600",
  "from-amber-500 to-orange-600",
  "from-rose-500 to-pink-600",
  "from-blue-600 to-cyan-500",
  "from-indigo-600 to-violet-600",
] as const

export function channelMonogram(name: string): string {
  const trimmed = name.trim()
  if (!trimmed) return "?"
  // 跳过开头的符号/空格，取第一个有意义的中文或拉丁字母/数字
  const match = trimmed.match(/[\p{Script=Han}A-Za-z0-9]/u)
  const ch = match ? match[0] : Array.from(trimmed)[0]
  return /[a-z]/.test(ch) ? ch.toUpperCase() : ch
}

export function channelAvatarGradient(seed: string): string {
  const text = seed.trim().toLowerCase()
  let hash = 0
  for (let i = 0; i < text.length; i++) {
    hash = (hash * 31 + text.charCodeAt(i)) >>> 0
  }
  return GRADIENTS[hash % GRADIENTS.length]
}

export function channelHostLabel(siteURL: string): string {
  const raw = siteURL.trim()
  if (!raw) return ""
  try {
    return new URL(raw).host
  } catch {
    return raw.replace(/^https?:\/\//i, "").split("/")[0] || raw
  }
}
