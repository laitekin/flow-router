import type { ChannelRedeemResult, ChannelShop } from "@/lib/api-types"

/** 地址指回后台自己时不能嵌：同源的页面不受 iframe 沙箱约束。 */
export function canEmbed(shop: ChannelShop, ownOrigin: string): boolean {
  try {
    return shop.embeddable && new URL(shop.url).origin !== ownOrigin
  } catch {
    return false
  }
}

export function redeemText(result: ChannelRedeemResult): string {
  if (result.type === "subscription" || result.validity_days) {
    return `已开通${result.group_name ? ` ${result.group_name}` : "订阅"}${result.validity_days ? ` ${result.validity_days} 天` : ""}`
  }
  if (result.type === "concurrency") return `并发 +${result.value}`
  return result.value > 0 ? `已到账 ${Number(result.value.toFixed(4))}` : result.message || "兑换成功"
}
