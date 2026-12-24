import test from "node:test"
import assert from "node:assert/strict"

import type { BalanceAlertStatus, Channel, GatewayGroup, GatewayRoute } from "@/lib/api-types"
import {
  buildChannelRouteRefs,
  channelHost,
  channelInitial,
  channelStatusOf,
  countByStatus,
  filterAndSortChannels,
  normalizeBalanceHistory,
  parseChannelDetailTab,
  runwaySegments,
} from "./channel-list-utils.ts"

const channel = (id: number, patch: Partial<Channel> = {}) =>
  ({
    id, name: `c${id}`, type: "sub2api", site_url: `https://s${id}.test`, username: "", balance_threshold: 0,
    monitor_enabled: true, last_balance: 100, today_cost: 0, last_error: "", ...patch,
  }) as Channel
const alert = (level: string, runway_hours?: number) => ({ level, runway_hours }) as BalanceAlertStatus
const base = { query: "", status: "all", type: "all", sort: "default" } as const
const ids = (list: Channel[]) => list.map((c) => c.id)

test("status prefers login failure, then missing data, then balance", () => {
  assert.equal(channelStatusOf(channel(1, { last_error: "401", last_balance: null })), "failed")
  assert.equal(channelStatusOf(channel(1, { last_balance: null })), "idle")
  assert.equal(channelStatusOf(channel(1, { balance_threshold: 200 })), "low")
  assert.equal(channelStatusOf(channel(1), "warn"), "low")
  assert.equal(channelStatusOf(channel(1), "ok"), "healthy")
})

test("paused channels never count as needing attention", () => {
  const list = [channel(1), channel(2, { last_error: "x" }), channel(3, { last_error: "x", monitor_enabled: false }), channel(4)]
  assert.deepEqual(countByStatus(list, { "channel:4": alert("critical") }), { all: 4, attention: 2, healthy: 1, paused: 1 })
})

test("search is case-insensitive and covers name, site and error", () => {
  const list = [channel(1, { name: "Orbit" }), channel(2, { site_url: "https://ORBIT.test" }), channel(3, { last_error: "orbit down" }), channel(4)]
  assert.deepEqual(ids(filterAndSortChannels(list, {}, { ...base, query: " orbit " })), [1, 2, 3])
})

test("sorting keeps empty values last in either direction and does not mutate input", () => {
  const list = [channel(1, { last_balance: null, today_cost: null }), channel(2, { last_balance: 50, today_cost: 1 }), channel(3, { last_balance: 5, today_cost: 9 })]
  assert.deepEqual(ids(filterAndSortChannels(list, {}, { ...base, sort: "balance_asc" })), [3, 2, 1])
  assert.deepEqual(ids(filterAndSortChannels(list, {}, { ...base, sort: "today_cost_desc" })), [3, 2, 1])
  assert.deepEqual(ids(filterAndSortChannels(list, { "channel:2": alert("ok", 9), "channel:1": alert("ok", 3) }, { ...base, sort: "runway_asc" })), [1, 2, 3])
  assert.deepEqual(ids(list), [1, 2, 3])
})

test("route references ignore direct providers", () => {
  const group = { id: 1 } as GatewayGroup
  const routes = [{ id: 1, source_channel_id: 7 }, { id: 2, source_channel_id: 7, gateway_provider_id: 3 }, { id: 3, source_channel_id: 0 }] as GatewayRoute[]
  const refs = buildChannelRouteRefs([{ group, routes }])
  assert.deepEqual([...refs.keys()], [7])
  assert.equal(refs.get(7)?.length, 1)
})

test("detail helpers survive bad input", () => {
  assert.equal(parseChannelDetailTab("keys"), "keys")
  assert.equal(parseChannelDetailTab("<x>"), "overview")
  const at = (sampled_at: string, balance: number) => ({ id: 1, channel_id: 1, sampled_at, balance })
  assert.deepEqual(
    normalizeBalanceHistory([at("2026-01-02T00:00:00Z", 2), at("nope", 9), at("2026-01-01T00:00:00Z", 1), at("2026-01-03T00:00:00Z", Number.NaN)]).map((p) => p.balance),
    [1, 2],
  )
})

test("runway segments show one lit cell until truly empty", () => {
  assert.equal(runwaySegments(null), 0)
  assert.equal(runwaySegments(0), 0)
  assert.equal(runwaySegments(0.3), 1)
  assert.equal(runwaySegments(50), 2)
  assert.equal(runwaySegments(9999), 7)
})

test("host and initial handle odd names and addresses", () => {
  assert.equal(channelHost("https://a.example.com:8443/x"), "a.example.com:8443")
  assert.equal(channelHost("not a url"), "not a url")
  assert.equal(channelInitial(" orbit"), "O")
  assert.equal(channelInitial("星云"), "星")
  assert.equal(channelInitial(""), "?")
})

test("frequently used channels come first and unused ones keep their order", () => {
  const list = [channel(1), channel(2), channel(3), channel(4)]
  assert.deepEqual(ids(filterAndSortChannels(list, {}, { ...base, sort: "usage_desc", requests: { 3: 50, 4: 900 } })), [4, 3, 1, 2])
  assert.deepEqual(ids(filterAndSortChannels(list, {}, { ...base, sort: "usage_desc" })), [1, 2, 3, 4])
})
