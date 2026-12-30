import test from "node:test"
import assert from "node:assert/strict"

import { canEmbed, redeemText } from "./shop-utils.ts"

test("only foreign shops that allow it are embedded", () => {
  const shop = { title: "", url: "https://catfk.com/shop/A", embeddable: true }
  assert.equal(canEmbed(shop, "https://flow.example.com"), true)
  assert.equal(canEmbed({ ...shop, embeddable: false }, "https://flow.example.com"), false)
  assert.equal(canEmbed({ ...shop, url: "https://flow.example.com/x" }, "https://flow.example.com"), false)
  assert.equal(canEmbed({ ...shop, url: "nope" }, "https://flow.example.com"), false)
})

test("the result says what was credited", () => {
  assert.equal(redeemText({ message: "ok", type: "balance", value: 10 }), "已到账 10")
  assert.equal(redeemText({ message: "ok", type: "subscription", value: 0, group_name: "Pro", validity_days: 30 }), "已开通 Pro 30 天")
  assert.equal(redeemText({ message: "成功", type: "balance", value: 0 }), "成功")
})
