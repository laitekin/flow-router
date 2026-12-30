import test from "node:test"
import assert from "node:assert/strict"

import type { GatewayUsageLog } from "@/lib/api-types"
import { cacheHitRate, cacheLifetimes, formatHitRate, pricePerMillion, shortRequestID, tierLabel, usageToCSV } from "./usage-metrics.ts"

const tokens = (input_tokens: number, cache_read_tokens: number, cache_creation_tokens: number) => ({ input_tokens, cache_read_tokens, cache_creation_tokens })

test("hit rate counts every kind of input and separates 0% from no data", () => {
  assert.equal(cacheHitRate(tokens(100, 300, 100)), 0.6)
  assert.equal(cacheHitRate(tokens(100, 0, 0)), 0)
  assert.equal(cacheHitRate(tokens(0, 0, 0)), null)
})

test("hit rate never rounds up to a full or down to an empty hit", () => {
  assert.equal(formatHitRate(null), "—")
  assert.equal(formatHitRate(0), "0%")
  assert.equal(formatHitRate(0.00001), "0.1%")
  assert.equal(formatHitRate(0.6667), "66.7%")
  assert.equal(formatHitRate(0.9999), "99.9%")
  assert.equal(formatHitRate(1), "100%")
})

test("request ids are shortened only when long", () => {
  assert.equal(shortRequestID("e0c9af24e6b6c62f455d3cc0"), "e0c9af…3cc0")
  assert.equal(shortRequestID("req-1"), "req-1")
})

test("csv quotes separators and defuses spreadsheet formulas", () => {
  const row = { ...tokens(1, 1, 0), request_id: "=1+1", error_message: 'bad, "x"\nline', success: false, actual_cost: 0.5 } as GatewayUsageLog
  const csv = usageToCSV([row])
  assert.equal(csv.split("\r\n").length, 2)
  assert.ok(csv.includes(",'=1+1,"))
  assert.ok(csv.endsWith('"bad, ""x""\nline"'))
  assert.ok(csv.includes(",50.0%,"))
})

test("cache writes are split by how long they are kept", () => {
  assert.deepEqual(cacheLifetimes({ cache_creation_5m_tokens: 0, cache_creation_1h_tokens: 7 }), [["1h", 7]])
  assert.deepEqual(cacheLifetimes({}), [])
})

test("unit prices and tiers", () => {
  assert.equal(pricePerMillion(0.0003, 100), "$3")
  assert.equal(pricePerMillion(0, 100), null)
  assert.deepEqual([undefined, "default", "priority", "flex"].map(tierLabel), ["Standard", "Standard", "Fast", "Flex"])
})
