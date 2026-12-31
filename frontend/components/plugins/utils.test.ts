import test from "node:test"
import assert from "node:assert/strict"

import { canBindUpstream, missingField, sameKeys, scopeKey, toConfig } from "./utils.ts"
import type { GatewayPluginConfigField } from "../../lib/api-types.ts"

const fields: GatewayPluginConfigField[] = [
  { key: "url", label: "地址", type: "string", required: true, secret: true },
  { key: "limit", label: "上限", type: "number" },
  { key: "note", label: "备注", type: "string" },
  { key: "on", label: "开关", type: "boolean" },
]

test("config form values become the payload", () => {
  assert.deepEqual(toConfig(fields, { url: "", limit: "5", note: "", on: false }), { limit: 5, note: "", on: false })
  assert.deepEqual(toConfig(fields, { url: "x", limit: "" }), { url: "x" })
})

test("a saved secret counts as filled", () => {
  assert.equal(missingField({ config: fields, secrets_set: [] }, { url: "" }), "地址")
  assert.equal(missingField({ config: fields, secrets_set: ["url"] }, { url: "" }), undefined)
  assert.equal(missingField({ config: undefined, secrets_set: [] }, {}), undefined)
})

test("scopes", () => {
  assert.equal(scopeKey({ kind: "all" }), "all")
  assert.equal(scopeKey({ kind: "group", id: 3 }), "group:3")
  assert.equal(canBindUpstream(["admit"]), false)
  assert.equal(canBindUpstream(["admit", "done"]), true)
  assert.equal(sameKeys(["a", "b"], ["b", "a"]), true)
  assert.equal(sameKeys(["a"], ["b"]), false)
})
