import test from "node:test"
import assert from "node:assert/strict"

import { parseUsageFilters, serializeUsageFilters } from "./usage-url.ts"

const now = new Date(2026, 11, 24, 12, 0, 0)
const parse = (query: string) => parseUsageFilters(new URLSearchParams(query), now)

test("defaults produce a clean url", () => {
  const filters = parse("")
  assert.equal(filters.range, "today")
  assert.equal(filters.from, "2026-12-24T00:00:00")
  assert.equal(serializeUsageFilters(filters).toString(), "")
})

test("filters survive a round trip", () => {
  const query = "usage_group=2&usage_key=9&usage_model=gpt-5&usage_request=abc&usage_result=fail&usage_range=7d&usage_page=3&usage_size=100"
  assert.equal(serializeUsageFilters(parse(query)).toString(), query)
})

test("preset ranges are recomputed on open, custom times are kept", () => {
  assert.equal(parse("usage_range=1h").from, "2026-12-24T11:00:00")
  const yesterday = parse("usage_range=yesterday")
  assert.deepEqual([yesterday.from, yesterday.to], ["2026-12-23T00:00:00", "2026-12-23T23:59:59"])
  const custom = parse("usage_from=2026-12-01T08:00&usage_to=2026-12-01T09:00")
  assert.deepEqual([custom.range, custom.from, custom.to], ["", "2026-12-01T08:00", "2026-12-01T09:00"])
  assert.equal(serializeUsageFilters(custom).get("usage_from"), "2026-12-01T08:00")
})

test("empty times from old links mean no limit, not today", () => {
  assert.equal(parse("usage_group=all&usage_from=&usage_to=").range, "all")
  assert.equal(serializeUsageFilters({ ...parse(""), range: "", from: "", to: "" }).get("usage_range"), "all")
})

test("bad values fall back", () => {
  const filters = parse("usage_page=-1&usage_size=9999&usage_range=nope")
  assert.deepEqual([filters.page, filters.pageSize, filters.range], [1, 50, "today"])
})
