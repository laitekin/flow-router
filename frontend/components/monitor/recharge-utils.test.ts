import test from "node:test"
import assert from "node:assert/strict"

import type { ChannelRechargeInfo } from "@/lib/api-types"
import { classifyRechargeError, rechargeBlocker } from "./recharge-utils.ts"

const info = (patch: Partial<ChannelRechargeInfo> = {}) =>
  ({ amount_step: 0.01, min_amount: 0, max_amount: 0, methods: [{ type: "alipay", name: "支付宝", min_amount: 10, max_amount: 500 }], ...patch }) as ChannelRechargeInfo

test("only a clear upstream answer counts as unsupported", () => {
  assert.equal(classifyRechargeError("上游未配置可用的支付宝/微信支付方式").state, "unsupported")
  assert.equal(classifyRechargeError("sub2api checkout info: status 404: page not found").state, "unsupported")
  // 登录接口 404 是站点或配置问题，不能当成「不支持充值」
  assert.equal(classifyRechargeError("sub2api login: status 404").state, "error")
  assert.equal(classifyRechargeError("login: dial tcp i/o timeout").state, "error")
  assert.equal(classifyRechargeError("order 14045 failed").state, "error")
})

test("blocker explains the first reason a channel cannot take the amount", () => {
  assert.equal(rechargeBlocker(info(), 100, "alipay"), null)
  assert.equal(rechargeBlocker(info(), 100, "wxpay"), "不支持微信")
  assert.equal(rechargeBlocker(info(), 5, "alipay"), "最少充 10")
  assert.equal(rechargeBlocker(info({ min_amount: 20 }), 15, "alipay"), "最少充 20")
  assert.equal(rechargeBlocker(info({ max_amount: 300 }), 400, "alipay"), "最多充 300")
  assert.equal(rechargeBlocker(info({ amount_step: 1 }), 10.5, "alipay"), "只能充整数")
  assert.equal(rechargeBlocker(info(), Number.NaN, "alipay"), "先填写金额")
})

test("zero limits mean unlimited", () => {
  const open = info({ methods: [{ type: "alipay", name: "", min_amount: 0, max_amount: 0 }] })
  assert.equal(rechargeBlocker(open, 99999, "alipay"), null)
})
