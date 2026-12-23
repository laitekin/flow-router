import test from "node:test"
import assert from "node:assert/strict"

import { resolveLegacyGatewayRedirect, resolveRouteMeta } from "./navigation.ts"

test("route meta highlights the right sidebar item", () => {
  assert.equal(resolveRouteMeta("/").title, "仪表盘")
  assert.equal(resolveRouteMeta("/channels/").activeNavPath, "/channels")
  // 静态子页不能被当成渠道 ID
  assert.equal(resolveRouteMeta("/channels/rates").activeNavPath, "/channels/rates")
  const detail = resolveRouteMeta("/channels/17")
  assert.equal(detail.activeNavPath, "/channels")
  assert.equal(detail.channelID, 17)
  assert.equal(resolveRouteMeta("/channels/abc").channelID, undefined)
  assert.equal(resolveRouteMeta("/nope").activeNavPath, "")
})

test("legacy gateway links land on the split pages", () => {
  assert.equal(resolveLegacyGatewayRedirect(""), "/gateway/groups")
  assert.equal(resolveLegacyGatewayRedirect("?tab=gateway"), "/gateway/groups")
  assert.equal(resolveLegacyGatewayRedirect("?group=2&route=11"), "/gateway/groups?group=2&route=11&tab=routes")
  assert.equal(
    resolveLegacyGatewayRedirect("?tab=usage&usage_group=2&usage_result=chain_failed"),
    "/gateway/usage?usage_group=2&usage_result=chain_failed",
  )
  assert.equal(resolveLegacyGatewayRedirect("?tab=providers"), "/providers")
  assert.equal(resolveLegacyGatewayRedirect("?tab=prices"), "/gateway/prices")
})
