import test from "node:test"
import assert from "node:assert/strict"

import { hitRate, isLosing, lostMoney, marginOf, marginRange, parseSource, percent, profitOf, sourceValue, tokensOf, yuan } from "./profit-utils.ts"

const line = (over = {}) => ({ name: "m", requests: 1, revenue: 10, unknown: 0, cost: 8, guessed: 0, input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_creation_tokens: 0, list_credits: 0, paid_credits: 0, now: null, ...over })

test("revenue without a known cost is left out of the profit", () => {
  assert.equal(profitOf(line({ unknown: 4, cost: 3 })), 3)
  assert.equal(marginOf(line({ unknown: 4, cost: 3 })), 0.5)
  assert.equal(marginOf(line({ unknown: 10, cost: 0 })), null)
})

test("fractions of a cent are not a loss, but a losing price is", () => {
  assert.equal(lostMoney(line({ revenue: 0.001, cost: 0.002 })), false)
  assert.equal(lostMoney(line({ cost: 12 })), true)
  assert.equal(isLosing(line({ now: { low: -0.1, high: 0.2, guess: false } })), true)
  assert.equal(isLosing(line({ now: { low: 0, high: 0.2, guess: false } })), false)
})

test("cache hits are a share of all input, output left out", () => {
  const used = line({ input_tokens: 10, output_tokens: 500, cache_read_tokens: 80, cache_creation_tokens: 10 })
  assert.equal(hitRate(used), 0.8)
  assert.equal(tokensOf(used), 600)
  assert.equal(hitRate(line()), null)
})

test("money and percentages", () => {
  assert.equal(yuan(-21.784), "−¥21.78")
  assert.equal(yuan(-0.001), "¥0.00")
  assert.equal(percent(-0.311), "−31%")
  assert.equal(marginRange({ low: -0.8, high: -0.6, guess: false }), "−80% ~ −60%")
  assert.equal(marginRange({ low: 0.6, high: 0.601, guess: false }), "60%")
})

test("cost sources survive the round trip through a select", () => {
  const settings = {
    credit_price: 1, sources: [], accounts: [], keys: [],
    upstreams: [{ channel_id: 3, channel_name: "A", group: "a:b/c", ratio: 0.1 }],
  }
  for (const source of [
    { account_id: 1, kind: "gateway" as const, gateway_key_id: 9 },
    { account_id: 1, kind: "upstream" as const, channel_id: 3, source_group: "a:b/c" },
  ]) assert.deepEqual(parseSource(sourceValue(source, settings), 1, settings), source)
  assert.equal(sourceValue(undefined, settings), "none")
  assert.equal(parseSource("none", 1, settings), undefined)
  assert.equal(sourceValue({ account_id: 1, kind: "upstream", channel_id: 3, source_group: "gone" }, settings), "missing")
})
