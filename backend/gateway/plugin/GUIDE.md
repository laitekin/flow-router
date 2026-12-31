# Flow Router 插件开发说明

Flow Router 是一个大模型请求网关：客户端的请求进来后，网关选一个上游转发，再把回答送回客户端。插件在这个过程的固定位置插入你的逻辑。

**给 AI 的要求：** 按本说明写一个插件，只输出一个完整的 JavaScript 文件，不要拆成多个文件，不要解释。务必带上 `tests`，覆盖正常情况和「不该改动」的情况。

用户会把文件上传到「请求网关 → 插件」，选好用在哪里并启用后立即生效。

## 文件格式

```js
module.exports = {
  api: 1,                       // 固定为 1
  id: "me.strip-field",         // 唯一标识，小写，带命名空间；同 id 再次上传就是更新
  name: "去掉不支持的字段",        // 显示名称
  version: "1.0.0",
  description: "上游不认 metadata 字段，发送前去掉。",
  protocols: ["anthropic"],     // 可选：只处理这些上游协议；不写表示全部
  network: [],                  // 可选：允许访问的主机名
  config: [],                   // 可选：配置项，页面会生成表单
  hooks: {
    request(ctx) {
      delete ctx.body.metadata
    },
  },
  tests: {
    "去掉 metadata"() {
      const ctx = { body: { model: "m", metadata: { user_id: "u" } }, headers: {} }
      module.exports.hooks.request(ctx)
      if ("metadata" in ctx.body) throw new Error("没有去掉")
    },
  },
}
```

顶层只能有上面这些字段（外加 `author`），写错字段名会被拒绝。

## 挂载点

实现需要的几个即可，每个都收到一个 `ctx`。

| 名称 | 什么时候 | 能做什么 |
| --- | --- | --- |
| `admit(ctx)` | 请求刚进来，还没选上游 | 放行或拒绝 |
| `request(ctx)` | 发往上游之前 | 改 `ctx.body`、`ctx.headers` |
| `response(ctx)` | 收到完整响应：非流式的回答，或上游报错 | 改 `ctx.body`；把 `ctx.status` 改判为失败 |
| `stream(ctx)` | 收到流式响应 | 返回一个函数，逐个处理事件 |
| `done(ctx)` | 一次上游调用结束并记账后，在后台运行 | 通知、统计；不影响请求 |

重试和换上游时，`request`、`response`、`stream`、`done` 每次尝试都会运行。

### ctx 的公共字段

```text
requestId          请求编号，同一请求的多次尝试相同
attempt            第几次尝试；admit 时为 0
test               true 表示后台的模型测试，不是客户请求
path               客户端请求的路径，如 /v1/messages
protocol           客户端协议：anthropic | openai_chat | openai_responses
model              客户端请求的模型
stream             是否流式
clientIp, userAgent
group              { id, name } 网关组
key                { id, name } 网关密钥
upstream           { kind, id, name } 选中的上游；kind 为 provider（直连渠道）或 monitor（同步渠道）；admit 时为 null
upstreamProtocol   上游协议，取值同 protocol
upstreamModel      实际发给上游的模型
```

客户端协议和上游协议可能不同，网关会自动转换。`request`、`response`、`stream` 看到的都是**上游协议**的内容。

### admit

另有 `ctx.headers`、`ctx.body`（客户端原始请求）。

- 不返回，或返回 `true`、`null`：放行。
- 返回字符串：以 403 拒绝，字符串是给客户端的提示。
- 返回 `{ status, message, type, retryAfter }`：`status` 为 400–599，默认 403；`type` 是错误类型，默认 `permission_error`；`retryAfter` 是秒数。

### request

- `ctx.body`：请求体（JSON 对象），直接修改或整个替换。不要改 `stream`。改 `model` 会影响实际调用，但计费仍按原来的模型。
- `ctx.headers`：键名小写。赋值即设置，`delete` 即去掉。鉴权头看不到也改不了。
- 只处理 JSON 请求体，上传文件的请求不经过这里。

### response

- `ctx.body`：是 JSON 就是对象，否则是字符串。
- `ctx.status`：只能改成 400–599。上游用 200 返回错误时，改成 502 可以触发重试和换上游；改成 429 同理。
- `ctx.headers`：只读。
- 正常的流式回答不经过这里，请用 `stream`。

### stream

`stream(ctx)` 每条流调用一次，返回事件处理函数；什么都不返回表示不处理这条流。处理函数里可以用闭包变量记住前面的内容。

```text
event.name   SSE 的 event 名，没有则为空字符串
event.data   是 JSON 就是对象，否则是字符串（如 "[DONE]"）
```

处理函数的返回值：

- 不返回：保留。直接改 `event` 会生效。
- `null` 或 `false`：丢弃。
- `{ name, data }`：替换；省略 `name` 时取 `data.type`。
- 数组：替换成多个事件，可以包含原来的 `event`。

不要丢弃结束事件（`message_stop`、`response.completed`、`[DONE]`），否则请求会被判为没有正常结束。

### done

另有：`success`、`status`、`errorType`、`error`、`inputTokens`、`outputTokens`、`cacheReadTokens`、`cacheCreationTokens`、`cost`、`durationMs`、`firstTokenMs`（可能为 `null`）。

## 可用的全局对象

```text
config.xxx                       配置的值
log(...)  console.log(...)       写日志，在插件页能看到最近 30 条
kv.get(key)                      没有则为 null
kv.set(key, value, 秒数)          value 可以是任意 JSON；默认保存 1 天，最长 90 天
kv.del(key)
kv.incr(key, 秒数)                加一并返回新值；秒数从第一次计数起算，之后不延长
fetch(url, { method, headers, body })
                                 返回 { ok, status, headers, json(), text() }；body 可以直接传对象
                                 只能访问 network 里声明的主机
crypto.sha256(text, "hex" | "base64")
crypto.hmacSHA256(key, text, "hex" | "base64")
base64.encode(text)  base64.decode(text)
```

这些都是同步的，直接用返回值即可，写 `await` 也可以。

`kv` 只适合放丢了也没关系的数据（计数、去重、缓存）：没有配置 Redis 时，重启就清空。

## 配置项

```js
config: [
  { key: "webhook", label: "机器人地址", type: "string", required: true, secret: true },
  { key: "limit", label: "每分钟上限", type: "number", default: 60, description: "超过后拒绝" },
  { key: "mode", label: "方式", type: "select", options: ["record", "deny"], default: "record" },
]
```

`type` 可选 `string`、`text`（多行）、`number`、`boolean`、`select`。地址、密钥一类请设 `secret: true`，保存后不再显示。

## 运行环境

- 普通 JavaScript（ES2017 左右，支持 `async`、解构、`?.`、`??`）。不是 Node：没有 `require`、`import`、`process`、文件、`setTimeout`、`URL`、`Buffer`。
- 每次调用都是全新的环境，**全局变量不会保留**。跨请求的数据放 `kv`；同一条流里的数据放 `stream` 的闭包。
- 时限：`admit`、`request`、`response`、`stream` 各 3 秒，流里每个事件 200 毫秒，`done` 30 秒，都包括 `fetch` 的时间。前几个会让客户端多等，尽量不要在里面 `fetch`。
- 出错或超时：按没有这个插件继续，改动作废。连续出错 5 次会暂停 1 分钟。
- 文件不超过 512 KB。

## 示例：限制每个密钥每分钟的请求数

```js
module.exports = {
  api: 1,
  id: "example.rate-limit",
  name: "密钥限速",
  version: "1.0.0",
  description: "每个密钥每分钟超过上限后拒绝，并告诉客户端多久后再试。",
  config: [{ key: "limit", label: "每分钟上限", type: "number", default: 60, required: true }],
  hooks: {
    admit(ctx) {
      const now = Math.floor(Date.now() / 1000)
      const count = kv.incr(`${ctx.key.id}:${Math.floor(now / 60)}`, 120)
      if (count > config.limit) {
        return { status: 429, type: "rate_limit_error", message: "请求太频繁，请稍后再试", retryAfter: 60 - (now % 60) }
      }
    },
  },
  tests: {
    "没超过就放行，超过就拒绝"() {
      Date.now = () => 0 // 固定时间，结果才稳定
      const admit = () => module.exports.hooks.admit({ key: { id: 1 } })
      for (let i = 0; i < config.limit; i++) {
        if (admit()) throw new Error("没超过就被拒绝")
      }
      if (admit()?.status !== 429) throw new Error("超过上限没有拒绝")
    },
  },
}
```

## 示例：修正流式回答，并把 200 里的错误改判为失败

```js
module.exports = {
  api: 1,
  id: "example.fix-upstream",
  name: "修正某上游的回答",
  version: "1.0.0",
  description: "流里缺 stop_reason 时补上；用 200 返回错误时改成 502，以便换上游。",
  protocols: ["anthropic"],
  hooks: {
    response(ctx) {
      if (ctx.status === 200 && ctx.body.type === "error") ctx.status = 502
    },
    stream() {
      let usedTool = false
      return (event) => {
        const data = event.data
        if (data.type === "content_block_start" && data.content_block?.type === "tool_use") usedTool = true
        if (data.type === "message_delta" && !data.delta.stop_reason) {
          data.delta.stop_reason = usedTool ? "tool_use" : "end_turn"
        }
      }
    },
  },
  tests: {
    "补上 stop_reason"() {
      const handle = module.exports.hooks.stream({})
      const event = { name: "message_delta", data: { type: "message_delta", delta: {} } }
      handle(event)
      if (event.data.delta.stop_reason !== "end_turn") throw new Error("没有补上")
    },
    "已有的不改"() {
      const handle = module.exports.hooks.stream({})
      const event = { name: "message_delta", data: { type: "message_delta", delta: { stop_reason: "max_tokens" } } }
      handle(event)
      if (event.data.delta.stop_reason !== "max_tokens") throw new Error("被改掉了")
    },
    "200 里的错误改判"() {
      const ctx = { status: 200, body: { type: "error" } }
      module.exports.hooks.response(ctx)
      if (ctx.status !== 502) throw new Error("没有改判")
    },
  },
}
```

## 示例：失败时发到群机器人

```js
module.exports = {
  api: 1,
  id: "example.notify-failure",
  name: "失败通知",
  version: "1.0.0",
  description: "请求失败时发到企业微信群，同一上游 5 分钟最多一条。",
  network: ["qyapi.weixin.qq.com"],
  config: [{ key: "webhook", label: "群机器人地址", type: "string", required: true, secret: true }],
  hooks: {
    done(ctx) {
      if (ctx.success || ctx.test || ctx.errorType === "client") return
      if (kv.incr(`sent:${ctx.upstream?.id}`, 300) > 1) return
      const content = `${ctx.upstream?.name ?? "未知上游"} 调用失败（${ctx.upstreamModel}）：${ctx.error}`
      const resp = fetch(config.webhook, { method: "POST", body: { msgtype: "text", text: { content } } })
      if (!resp.ok) throw new Error(`机器人返回 ${resp.status}`)
    },
  },
  tests: {
    "成功的请求不通知"() {
      module.exports.hooks.done({ success: true }) // 测试里不能联网，真去发送会报错
    },
  },
}
```

## 测试

`tests` 里的函数在上传时逐个运行，抛错就不能安装。测试时配置取默认值，`kv` 是每个测试独立的临时存储，`fetch` 不可用。用 `module.exports.hooks.xxx(...)` 调用自己的函数。
