import test from "node:test"
import assert from "node:assert/strict"

import { fromDay, presetRange, rangeText, toDay } from "./date-range.ts"

const saturday = new Date(2026, 11, 26, 23, 30)

test("presets cover whole days up to today", () => {
  const cases = {
    today: ["2026-12-26", "2026-12-26"], yesterday: ["2026-12-25", "2026-12-25"], "before-yesterday": ["2026-12-24", "2026-12-24"],
    "7d": ["2026-12-20", "2026-12-26"], "30d": ["2026-11-27", "2026-12-26"],
    week: ["2026-12-21", "2026-12-26"], "last-week": ["2026-12-14", "2026-12-20"],
    month: ["2026-12-01", "2026-12-26"], "last-month": ["2026-11-01", "2026-11-30"],
  } as const
  for (const [id, [from, to]] of Object.entries(cases)) assert.deepEqual(presetRange(id as keyof typeof cases, saturday), { from, to }, id)
})

test("weeks start on Monday and months cross the year", () => {
  assert.equal(presetRange("week", new Date(2026, 11, 27)).from, "2026-12-21")
  assert.equal(presetRange("week", new Date(2026, 11, 28)).from, "2026-12-28")
  assert.deepEqual(presetRange("last-month", new Date(2027, 0, 31)), { from: "2026-12-01", to: "2026-12-31" })
})

test("days survive the round trip", () => {
  assert.equal(toDay(fromDay("2026-03-01")), "2026-03-01")
  assert.equal(rangeText({ from: "2026-12-01", to: "2026-12-01" }), "2026/12/01")
  assert.equal(rangeText({ from: "2026-12-01", to: "2026-12-02" }), "2026/12/01 – 2026/12/02")
})
