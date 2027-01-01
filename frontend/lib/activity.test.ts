import assert from "node:assert/strict"
import test from "node:test"
import { createActivity, HOLD_FOR, SHOW_AFTER } from "./activity.ts"
import { forgetAll, recall, remember, sameResource } from "./query-cache.ts"

test("quick work never shows, slow work does not flash", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] })
  const a = createActivity()
  let changes = 0
  a.subscribe(() => changes++)
  const quick = a.begin()
  t.mock.timers.tick(SHOW_AFTER - 1)
  quick()
  t.mock.timers.tick(1000)
  assert.equal(changes, 0)

  const slow = a.begin()
  t.mock.timers.tick(SHOW_AFTER)
  assert.equal(a.visible(), true)
  t.mock.timers.tick(50)
  slow()
  slow() // 多调一次也只算一次
  t.mock.timers.tick(HOLD_FOR - 51)
  assert.equal(a.visible(), true)
  t.mock.timers.tick(1)
  assert.equal(a.visible(), false)
})

test("one bar for several things at once", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout", "Date"] })
  const a = createActivity()
  const first = a.begin()
  t.mock.timers.tick(SHOW_AFTER)
  const second = a.begin()
  first()
  t.mock.timers.tick(5000)
  assert.equal(a.visible(), true)
  second()
  // 收起之前又有新的，就一直亮着
  const third = a.begin()
  t.mock.timers.tick(5000)
  assert.equal(a.visible(), true)
  third()
  t.mock.timers.tick(HOLD_FOR)
  assert.equal(a.visible(), false)
})

test("the cache forgets the oldest, and everything when told", () => {
  for (let i = 0; i < 100; i++) remember(`/p?i=${i}`, i)
  assert.equal(recall("/p?i=0"), undefined)
  assert.equal(recall("/p?i=99"), 99)
  forgetAll()
  assert.equal(recall("/p?i=99"), undefined)
  assert.equal(sameResource("/netq/users?hours=24", "/netq/users?hours=168"), true)
  assert.equal(sameResource("/channels/1/rates", "/channels/2/rates"), false)
})
