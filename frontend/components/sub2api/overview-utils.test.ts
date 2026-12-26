import test from "node:test"
import assert from "node:assert/strict"

import { cheapestOffer, groupVisibility, moveItem, offerPrice, pendingIssues } from "./overview-utils.ts"

const group = (over = {}) => ({
  id: 1, name: "A", platform: "openai", active: true, is_exclusive: false, rate_multiplier: 1, accounts: 1, open_accounts: 0,
  allowlist: false, model_count: 2, unpriced_count: 0, ...over,
})
const offer = (over = {}) => ({
  group_id: 1, listed: true, supported: true, priced: true, override: false, input_price: 0.000003, output_price: 0.000015, unit_price: null as number | null, ...over,
})

test("group visibility says why a group is held back", () => {
  assert.deepEqual(groupVisibility(group()), { shown: true, label: "公开" })
  assert.equal(groupVisibility(group({ is_exclusive: true })).label, "仅授权用户")
  assert.equal(groupVisibility(group({ active: false, accounts: 0 })).label, "已停用")
  assert.equal(groupVisibility(group({ accounts: 0 })).reason, "没有可用账号")
  assert.equal(groupVisibility(group({ unpriced_count: 2 })).reason, "模型都没有价格")
})

test("prices read per million tokens, or per call", () => {
  assert.equal(offerPrice(offer()), "$3.00 / $15.00")
  assert.equal(offerPrice(offer({ input_price: 0.0000000333333 })), "$0.0333 / $15.00")
  assert.equal(offerPrice(offer({ unit_price: 0.03 })), "$0.03 / 次")
  assert.equal(offerPrice(offer({ priced: false })), "没有价格")
})

test("the shown price is the cheapest one on public sale", () => {
  const groups = new Map([group(), group({ id: 2, is_exclusive: true }), group({ id: 3 })].map((g) => [g.id, g]))
  const offers = [offer(), offer({ group_id: 2, input_price: 1e-9 }), offer({ group_id: 3, input_price: 1e-6 })]
  assert.equal(cheapestOffer({ name: "m", vendor: "openai", listed: true, offers }, groups)?.group_id, 3)
  assert.equal(cheapestOffer({ name: "m", vendor: "openai", listed: false, offers: [offer({ priced: false })] }, groups), null)
})

test("pending issues only cover groups people can use", () => {
  const issues = pendingIssues({
    synced_at: "", vendors: [],
    groups: [group(), group({ id: 2, accounts: 0 }), group({ id: 3, active: false })],
    models: [{ name: "free", vendor: "other", listed: false, offers: [1, 2, 3].map((id) => offer({ group_id: id, priced: false })) }],
  })
  assert.deepEqual(issues.unpriced.map((x) => [x.group.id, x.models]), [[1, ["free"]]])
  assert.deepEqual(issues.noAccount.map((g) => g.id), [2])
  assert.deepEqual(issues.unsupported, [])
})

test("a listed model no account can serve is pending, an unlisted one is not", () => {
  const model = (name: string, over: object) => ({ name, vendor: "openai", listed: true, offers: [offer({ supported: false, ...over })] })
  const issues = pendingIssues({ synced_at: "", vendors: [], groups: [group()], models: [model("dead", {}), model("off", { listed: false, priced: false })] })
  assert.deepEqual(issues.unsupported.map((x) => x.models), [["dead"]])
  assert.deepEqual(issues.unpriced, [])
})

test("moving past either end changes nothing", () => {
  assert.deepEqual(moveItem(["a", "b", "c"], 2, 0), ["c", "a", "b"])
  assert.deepEqual(moveItem(["a", "b"], 0, -1), ["a", "b"])
})
