import assert from "node:assert/strict"
import test from "node:test"
import { amountOf, byUser, explain, gap, tokens, type CacheWrite } from "./utils.ts"

const item = (over: Partial<CacheWrite>): CacheWrite => ({
  id: 1, usage_id: 1, group_name: "Claude Max", user_id: 7, user_email: "u@x.com", model: "claude-opus-5-6", occurred_at: "", write_tokens: 906_228,
  read_tokens: 0, previous_tokens: 711_139, gap_seconds: 59, lost_tokens: 711_139, charged: 7.25, suggested: 5.55, subscription: false,
  verdict: "switch", status: "pending", credited: 0, ...over,
})

test("numbers read naturally", () => {
  assert.deepEqual([0, 906_228, 1_200_000, 14_571].map(tokens), ["0", "90.6 万", "120 万", "1.5 万"])
  assert.deepEqual([8, 90, 5400, 200_000].map(gap), ["8 秒", "2 分钟", "1.5 小时", "2 天"])
})

test("every verdict says why", () => {
  assert.equal(explain(item({})), "59 秒前缓存里还有 71.1 万，这次一点没读到，重写了 90.6 万")
  assert.match(explain(item({ verdict: "changed", read_tokens: 14_571 })), /1\.5 万还读得到/)
  assert.match(explain(item({ verdict: "expired", gap_seconds: 14_867 })), /隔了 4\.1 小时/)
})

test("users who are owed more come first, unconfirmed ones keep their amount", () => {
  const got = byUser([item({}), item({ id: 2, user_id: 8, user_email: "", suggested: 1 }), item({ id: 3, status: "crediting", credited: 2, suggested: 9 })])
  assert.deepEqual(got.map((g) => [g.email, g.items.length, Number(g.total.toFixed(2))]), [["u@x.com", 2, 7.55], ["用户 8", 1, 1]])
  assert.equal(amountOf(item({ status: "crediting", credited: 2 })), 2)
})
