import assert from "node:assert/strict"
import test from "node:test"
import { channelAvatarGradient, channelHostLabel, channelMonogram } from "./channel-avatar.ts"

test("channelMonogram picks leading CJK or uppercase Latin initial", () => {
  assert.equal(channelMonogram("lulu AI"), "L")
  assert.equal(channelMonogram("超稳站"), "超")
  assert.equal(channelMonogram("  [备] 河图"), "备")
  assert.equal(channelMonogram(""), "?")
})

test("channelAvatarGradient is deterministic and returns Tailwind gradient classes", () => {
  const a = channelAvatarGradient("lulu AI")
  const b = channelAvatarGradient("LULU AI")
  assert.equal(a, b)
  assert.match(a, /^from-\w+-\d+ to-\w+-\d+$/)
})

test("channelHostLabel extracts clean hostname without scheme or path", () => {
  assert.equal(channelHostLabel("https://luluai.win/console"), "luluai.win")
  assert.equal(channelHostLabel("http://127.0.0.1:8080/api"), "127.0.0.1:8080")
  assert.equal(channelHostLabel("invalid-host/foo"), "invalid-host")
  assert.equal(channelHostLabel(""), "")
})
