import test from "node:test"
import assert from "node:assert/strict"

import { defaultVisibility, parseVisibility, withColumn } from "./column-visibility.ts"

const columns = [{ id: "a", label: "A" }, { id: "b", label: "B" }, { id: "c", label: "C", hidden: true }] as const

test("saved choices win, new columns use their default", () => {
  assert.deepEqual(parseVisibility('{"a":false,"gone":true}', columns), { a: false, b: true, c: false })
  assert.deepEqual(parseVisibility(null, columns), defaultVisibility(columns))
})

test("broken or empty choices fall back to the default", () => {
  for (const raw of ["{", "3", '{"a":false,"b":false}']) assert.deepEqual(parseVisibility(raw, columns), { a: true, b: true, c: false })
})

test("the last column stays", () => {
  const one = { a: true, b: false, c: false }
  assert.equal(withColumn(one, "a", false), one)
  assert.deepEqual(withColumn(one, "c", true), { a: true, b: false, c: true })
})
