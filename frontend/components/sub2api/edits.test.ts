import test from "node:test"
import assert from "node:assert/strict"

import { countEdits, EMPTY_DRAFT, isListed, modelEdit, parsePrice, setGroup, setListed, setPrice, toRequest } from "./edits.ts"

const offer = {
  group_id: 7, listed: true, supported: true, priced: true, override: false, input_price: 1e-6, output_price: 2e-6, unit_price: null,
}
const group = {
  id: 7, name: "A", platform: "openai", active: true, is_exclusive: false, rate_multiplier: 0.5, accounts: 1, open_accounts: 0,
  allowlist: true, model_count: 1, unpriced_count: 0,
}

test("switching a model off and on again leaves nothing to save", () => {
  const off = setListed(EMPTY_DRAFT, offer, "a/b", false)
  assert.equal(isListed(off, offer, "a/b"), false)
  assert.equal(countEdits(off), 1)
  assert.deepEqual(setListed(off, offer, "a/b", true), EMPTY_DRAFT)
  assert.deepEqual(EMPTY_DRAFT, { groups: {}, models: {} })
})

test("a price edit and a listing edit of one model are kept together", () => {
  let draft = setPrice(EMPTY_DRAFT, 7, "a/b", { input: 1, output: 2 })
  draft = setListed(draft, offer, "a/b", false)
  assert.equal(countEdits(draft), 2)
  draft = setPrice(draft, 7, "a/b", undefined, true)
  assert.deepEqual(modelEdit(draft, 7, "a/b"), { listed: false, price: undefined, reset_price: true })
  draft = setPrice(draft, 7, "a/b")
  assert.equal(countEdits(draft), 1)
})

test("only changed group settings are sent", () => {
  const draft = setGroup(EMPTY_DRAFT, group, { rate_multiplier: 0.6, active: true, is_exclusive: false })
  assert.deepEqual(toRequest(draft).groups, [{ id: 7, rate_multiplier: 0.6 }])
  assert.deepEqual(setGroup(draft, group, { rate_multiplier: 0.5, active: true, is_exclusive: false }), EMPTY_DRAFT)
})

test("model names may contain slashes", () => {
  const { models } = toRequest(setListed(EMPTY_DRAFT, offer, "openai/gpt-6", false))
  assert.equal(models[0].group_id, 7)
  assert.equal(models[0].model, "openai/gpt-6")
})

test("price fields", () => {
  assert.equal(parsePrice(" $0.5 "), 0.5)
  assert.equal(parsePrice(".25"), 0.25)
  assert.equal(parsePrice(""), undefined)
  for (const bad of ["1,5", "1.2.3", "-1", "abc", "1e9"]) assert.ok(Number.isNaN(parsePrice(bad)), bad)
})
