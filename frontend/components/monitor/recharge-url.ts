import type { Channel } from "@/lib/api-types"

/** 未单独配置充值链接时：NewAPI 有固定的充值页，其余回到站点首页。 */
export function rechargeURLOf(channel: Channel): string {
  if (channel.recharge_url) return channel.recharge_url
  return channel.type === "newapi" ? `${channel.site_url.replace(/\/+$/, "")}/console/topup` : channel.site_url
}
