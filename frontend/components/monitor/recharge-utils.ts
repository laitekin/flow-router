import type { ChannelRechargeInfo, RechargePaymentMethod } from "@/lib/api-types"

/** 一个渠道的在线充值探测结果。unsupported = 上游明确没开；error = 这次没读到，可以重试。 */
export type RechargeProbe =
  | { state: "loading" }
  | { state: "ready"; info: ChannelRechargeInfo }
  | { state: "unsupported" }
  | { state: "error"; message: string }

/** 后端对「上游没开通支付宝 / 微信」返回固定文案；充值接口本身 404也说明这个站点没有充值功能。 */
export function classifyRechargeError(message: string): RechargeProbe {
  if (message.includes("未配置可用的支付宝/微信支付方式") || /(checkout|topup) info: status 404\b/.test(message)) return { state: "unsupported" }
  return { state: "error", message }
}

export const PAYMENT_LABEL: Record<RechargePaymentMethod, string> = { alipay: "支付宝", wxpay: "微信" }

/** 当前金额 + 支付方式下，这个渠道为什么不能充；能充返回 null。 */
export function rechargeBlocker(info: ChannelRechargeInfo, amount: number, method: RechargePaymentMethod): string | null {
  const option = info.methods.find((item) => item.type === method)
  if (!option) return `不支持${PAYMENT_LABEL[method]}`
  if (!Number.isFinite(amount) || amount <= 0) return "先填写金额"
  const min = Math.max(info.min_amount || 0, option.min_amount || 0)
  const limits = [info.max_amount, option.max_amount].filter((value): value is number => !!value && value > 0)
  const max = limits.length > 0 ? Math.min(...limits) : Infinity
  if (amount < min) return `最少充 ${min}`
  if (amount > max) return `最多充 ${max}`
  if (info.amount_step === 1 && !Number.isInteger(amount)) return "只能充整数"
  return null
}
