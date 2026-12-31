// 接线台的纯逻辑：草稿怎么改、协议怎么走、有什么问题、改了什么。不依赖 React，用 node --test 覆盖。

export type Proto = "auto" | "openai_chat" | "openai_responses" | "anthropic"
export type Wire = Exclude<Proto, "auto">

export interface Line { key: string; name: string; rate?: number; gone?: boolean; protocol?: Proto }
export interface Upstream { channel_id: number; name: string; balance?: number; lines: Line[] }
export interface BoardRoute { id?: number; line: string; protocol: Proto }
export interface Settings { failover: boolean; failover_on_4xx: boolean; balance_failover: boolean; retry_count: number }
export interface GroupState { routes: BoardRoute[]; settings: Settings }
export interface BoardGroup extends GroupState {
  id: number
  name: string
  version: string
  shared?: boolean
  requests: number
  demand: Partial<Record<string, number>>
  models: string[]
}
export interface RouteStat { total: number; ok: number; first_token_ms?: number; missing_models?: string[]; web_page?: boolean }
export interface LineFact { line: string; protocol: Wire; reasoning_kept: boolean; model: string; tested_at: string }
export interface HistoryRecord {
  id: number
  created_at: string
  groups: { group_id: number; name: string; before: GroupState; after: GroupState }[]
}
export interface Board {
  upstreams: Upstream[]
  groups: BoardGroup[]
  stats: Record<string, RouteStat>
  facts: LineFact[]
  history: HistoryRecord[]
  at: string
}

export interface LineTest { name: string; status: "ok" | "warn" | "fail" | "skip"; detail?: string }

/** 组 ID → 草稿；没有改过的组不在里面也可以 */
export type Draft = Record<number, GroupState>

export const PROTO_LABEL: Record<Proto, string> = {
  auto: "自动", openai_chat: "Chat", openai_responses: "Responses", anthropic: "Messages",
}
export const WIRES: Wire[] = ["openai_chat", "openai_responses", "anthropic"]
const PROTOS: Proto[] = ["auto", ...WIRES]

export type Kind = "claude" | "gpt" | "cn" | "image" | "gemini" | "other"
export const KIND_LABEL: Record<Kind, string> = { claude: "Claude", gpt: "GPT", cn: "国模", image: "生图", gemini: "Gemini", other: "其他" }

const KIND_RULES: [Kind, RegExp][] = [
  ["image", /生图|绘图|image|banana|seedream|imagine|sora|video|视频/i],
  ["claude", /claude|kiro|cc ?max|ccmax|^cc\b|opus|sonnet|haiku|fable/i],
  ["gemini", /gemini/i],
  ["cn", /国模|国产|deepseek|kimi|moonshot|glm|qwen|minimax|豆包|doubao/i],
  ["gpt", /gpt|codex|astra|openai|\bo[134]\b/i],
]

/** 看名字猜是哪一类；只用来筛选和提示，不拦人。 */
export function kindOf(...texts: string[]): Kind {
  for (const text of texts) {
    for (const [kind, rule] of KIND_RULES) if (rule.test(text)) return kind
  }
  return "other"
}

/** 组的类型以用户真正在用的模型为准，没人用才看组名。 */
export const groupKind = (g: BoardGroup): Kind => kindOf(g.models[0] ?? "", g.name)

export interface LineInfo extends Line {
  upstream: string
  /** 左栏里归在哪一项下；直连渠道都归在一起 */
  pool: string
  balance?: number
  kind: Kind
}

export function lineIndex(board: Board): Map<string, LineInfo> {
  const out = new Map<string, LineInfo>()
  for (const up of board.upstreams) {
    for (const line of up.lines) {
      // 直连渠道自己就是上游，不再重复一遍总称
      const upstream = up.channel_id === 0 ? line.name : up.name
      out.set(line.key, { ...line, upstream, pool: up.name, balance: up.balance, kind: kindOf(line.name, up.name) })
    }
  }
  return out
}

/** 草稿里还引用着、但列表里已经没有的线路，也要有个名字可显示。 */
export function lineOf(lines: Map<string, LineInfo>, key: string): LineInfo {
  return lines.get(key) ?? { key, name: "已不存在的线路", upstream: "未知上游", pool: "", kind: "other", gone: true }
}

export const stateOf = (g: BoardGroup, draft: Draft): GroupState => draft[g.id] ?? { routes: g.routes, settings: g.settings }

const sameSettings = (a: Settings, b: Settings) =>
  a.failover === b.failover && a.failover_on_4xx === b.failover_on_4xx && a.balance_failover === b.balance_failover && a.retry_count === b.retry_count
const sameRoutes = (a: BoardRoute[], b: BoardRoute[]) =>
  a.length === b.length && a.every((r, i) => r.line === b[i].line && r.protocol === b[i].protocol)
export const sameState = (a: GroupState, b: GroupState) => sameSettings(a.settings, b.settings) && sameRoutes(a.routes, b.routes)

/** 改一个组；改回原样就从草稿里去掉。 */
export function edit(draft: Draft, g: BoardGroup, next: Partial<GroupState>): Draft {
  const state = { ...stateOf(g, draft), ...next }
  const out = { ...draft }
  if (sameState(state, g)) delete out[g.id]
  else out[g.id] = state
  return out
}

/** 把线路放到第 index 个位置；已经在组里就是移动。index 按放下之前的顺序算。 */
export function place(routes: BoardRoute[], route: BoardRoute, index: number): BoardRoute[] {
  const at = routes.findIndex((r) => r.line === route.line)
  const out = routes.slice()
  const [row] = at >= 0 ? out.splice(at, 1) : [route]
  out.splice(at >= 0 && at < index ? index - 1 : index, 0, row)
  return out
}

export interface Path { to: Wire; level: 0 | 1 | 2 | 3; text: string }

/**
 * 用户用 inbound 协议走这条线路会怎样。level：0 没问题，1 有转换，2 没测过，3 会丢东西。
 * 和后端 protocol.ResolveUpstream 的选法一致：明确指定的优先，自动时 Claude 走 Messages，其余跟随用户。
 */
export function pathOf(kind: Kind, line: LineInfo, proto: Proto, inbound: Wire, facts: LineFact[]): Path {
  const chosen = proto === "auto" ? (line.protocol ?? "auto") : proto
  const to: Wire = chosen !== "auto" ? chosen : kind === "claude" ? "anthropic" : inbound
  const converted = to !== inbound
  const path = (level: Path["level"], text: string): Path => ({ to, level, text })
  if (kind === "claude") {
    if (to !== "anthropic") return path(3, "Claude 要走 Messages，否则思考和缓存会丢")
    return converted ? path(1, "转换，思考签名带不回去") : path(0, "直通")
  }
  if (kind === "gpt") {
    if (to === "anthropic") return path(3, "GPT 不走 Messages")
    if (to === "openai_chat" && inbound === "openai_responses") return path(3, "加密思考转不成 Chat，会丢")
    return converted ? path(1, "转换，历史思考带不过去") : path(0, "直通")
  }
  if (kind !== "cn") return path(converted ? 1 : 0, converted ? "转换" : "直通")
  const fact = facts.find((f) => f.line === line.key && f.protocol === to)
  if (fact && !fact.reasoning_kept) return path(3, `这条线路的 ${PROTO_LABEL[to]} 会丢历史思考（已实测）`)
  if (converted && to !== "openai_chat") return path(3, "转换，历史思考带不过去")
  const how = converted ? "转换" : "直通"
  if (fact) return path(0, `${how}，思考保留（已实测）`)
  if (to === "openai_responses") return path(2, `${how}，没测过会不会丢思考`)
  return path(0, converted ? "转换，会带上历史思考" : "直通")
}

/** 用户各协议的占比（%），从多到少；没人用过就按这一类最常见的协议算。 */
export function demandShare(g: BoardGroup): { wire: Wire; percent: number }[] {
  const total = WIRES.reduce((sum, w) => sum + (g.demand[w] ?? 0), 0)
  if (!total) return [{ wire: groupKind(g) === "claude" ? "anthropic" : groupKind(g) === "gpt" ? "openai_responses" : "openai_chat", percent: 100 }]
  return WIRES.filter((w) => g.demand[w]).map((w) => ({ wire: w, percent: (g.demand[w]! / total) * 100 })).sort((a, b) => b.percent - a.percent)
}

/** 占比写成字：很少但不是没有的，不能写成 0%。 */
export const percentText = (p: number) => (p > 0 && p < 1 ? "不到 1%" : `${Math.round(p)}%`)

export function worstPath(g: BoardGroup, line: LineInfo, proto: Proto, facts: LineFact[]) {
  return demandShare(g)
    .map((d) => ({ ...d, path: pathOf(groupKind(g), line, proto, d.wire, facts) }))
    .reduce((a, b) => (b.path.level > a.path.level ? b : a))
}

/** 对这个组的用户来说损失最小的协议；一样好就不动。 */
export function bestProto(g: BoardGroup, line: LineInfo, proto: Proto, facts: LineFact[]): Proto {
  const cost = (p: Proto) => demandShare(g).reduce((sum, d) => {
    const path = pathOf(groupKind(g), line, p, d.wire, facts)
    return sum + d.percent * path.level + (path.to !== d.wire ? 0.01 : 0)
  }, 0)
  return PROTOS.reduce((best, p) => (cost(p) < cost(best) ? p : best), proto)
}

export const successRate = (s?: RouteStat) => (s && s.total > 0 ? (s.ok / s.total) * 100 : null)

const LOW_BALANCE = 1
export const balanceLow = (line: { balance?: number }) => line.balance != null && line.balance < LOW_BALANCE

/** 这条线路放在这个组里已知的毛病，最要紧的一条；没有就是空串。 */
export function riskOf(g: BoardGroup, line: LineInfo, route: BoardRoute, board: Board): string {
  if (line.gone) return "上游已没有这个分组"
  if (balanceLow(line)) return "余额不足"
  const stat = route.id ? board.stats[route.id] : undefined
  if (stat?.web_page) return "返回网页，不可用"
  if (stat?.missing_models?.length) return `缺 ${stat.missing_models.length} 个模型`
  const worst = worstPath(g, line, route.protocol, board.facts)
  if (worst.path.level >= 3) return `${PROTO_LABEL[worst.wire]} 用户会丢思考`
  const rate = successRate(stat)
  if (rate !== null && stat!.total > 20 && rate < 50) return "大量失败"
  return ""
}

export interface GroupHealth { risks: string[]; warnings: string[] }

export function groupHealth(g: BoardGroup, state: GroupState, board: Board, lines: Map<string, LineInfo>): GroupHealth {
  const rows = state.routes.map((r) => ({ route: r, line: lineOf(lines, r.line) }))
  const risks = rows.map(({ route, line }) => riskOf(g, line, route, board))
  const warnings: string[] = []
  if (!rows.length) warnings.push("没有线路，请求会全部失败")
  else if (rows.length === 1) warnings.push("没有备用")
  else {
    const names = new Set(rows.map((r) => r.line.upstream))
    if (names.size === 1) warnings.push(`主备都是 ${rows[0].line.upstream}`)
    if (!state.settings.failover) warnings.push("没开自动切换，备用不会生效")
    else if (risks.slice(1).every(Boolean)) warnings.push("备用都不可靠")
  }
  const main = rows[0]?.route.id ? board.stats[rows[0].route.id] : undefined
  const rate = successRate(main)
  if (rate !== null && main!.total > 20 && rate < 95) warnings.push(`主线路成功率 ${Math.floor(rate)}%`)
  return { risks, warnings }
}

export type Tone = "plain" | "good" | "warn" | "bad"
export interface Change { text: string; tone: Tone }

const lineLabel = (line: LineInfo) => (line.upstream === line.name ? line.name : `${line.upstream}「${line.name}」`)
export { lineLabel }

export function diffGroup(g: BoardGroup, state: GroupState, lines: Map<string, LineInfo>): Change[] {
  const out: Change[] = []
  const name = (key: string) => lineLabel(lineOf(lines, key))
  const before = g.routes.map((r) => r.line)
  const after = state.routes.map((r) => r.line)
  if (after[0] !== before[0]) {
    out.push(after.length ? { text: `主线路换成 ${name(after[0])}`, tone: "plain" } : { text: "没有线路了，请求会全部失败", tone: "bad" })
  }
  for (const key of after.slice(1)) if (!before.includes(key)) out.push({ text: `加入备用 ${name(key)}`, tone: "good" })
  for (const key of before) if (!after.includes(key)) out.push({ text: `撤下 ${name(key)}`, tone: "bad" })
  const stayed = before.filter((k) => after.includes(k)).join()
  if (after[0] === before[0] && stayed !== after.filter((k) => before.includes(k)).join()) out.push({ text: "备用顺序有变", tone: "plain" })
  for (const r of state.routes) {
    const old = g.routes.find((x) => x.line === r.line)
    if (old && old.protocol !== r.protocol) {
      out.push({ text: `${name(r.line)} 协议 ${PROTO_LABEL[old.protocol]} → ${PROTO_LABEL[r.protocol]}`, tone: "plain" })
    }
  }
  const flips: [keyof Settings, string][] = [["failover", "失败自动切备用"], ["failover_on_4xx", "遇到 4xx 也切"], ["balance_failover", "余额不足自动切"]]
  for (const [key, label] of flips) {
    if (state.settings[key] !== g.settings[key]) out.push({ text: `${state.settings[key] ? "打开" : "关闭"}「${label}」`, tone: "plain" })
  }
  if (state.settings.retry_count !== g.settings.retry_count) {
    out.push({ text: `同一条上重试 ${g.settings.retry_count} 次 → ${state.settings.retry_count} 次`, tone: "plain" })
  }
  if (out.length && g.shared) out.push({ text: "这个组有同价线路在按比例分流，应用后改成固定先后", tone: "warn" })
  return out
}

export interface CheckTarget { group: BoardGroup; route: BoardRoute; line: LineInfo; inbound: Wire; model: string }

/** 要检查的线路：新加的、换了协议的、从备用提成主线路的。没动过的不重复测。 */
export function checkTargets(board: Board, draft: Draft, lines: Map<string, LineInfo>): CheckTarget[] {
  return board.groups.flatMap((g) => {
    const state = stateOf(g, draft)
    return state.routes.flatMap((route, i) => {
      const old = g.routes.findIndex((r) => r.line === route.line)
      if (old >= 0 && g.routes[old].protocol === route.protocol && !(i === 0 && old > 0)) return []
      return [{ group: g, route, line: lineOf(lines, route.line), inbound: demandShare(g)[0].wire, model: g.models[0] ?? "" }]
    })
  })
}

export const targetKey = (t: { group: { id: number }; route: BoardRoute }) => `${t.group.id}|${t.route.line}|${t.route.protocol}`

/** 不用发请求就知道的问题。protocol 标出能靠换协议解决的。 */
export function knownProblems(t: CheckTarget, board: Board): { text: string; protocol?: boolean }[] {
  const out: { text: string; protocol?: boolean }[] = []
  const { line, group, route } = t
  if (line.gone) out.push({ text: "上游已经没有这个分组" })
  if (balanceLow(line)) out.push({ text: `余额只有 ${line.balance!.toFixed(2)}` })
  const stat = route.id ? board.stats[route.id] : undefined
  if (stat?.web_page) out.push({ text: "近 24 小时返回的都是网页，不是接口数据" })
  if (stat?.missing_models?.length) out.push({ text: `没有模型 ${stat.missing_models.join("、")}` })
  const worst = worstPath(group, line, route.protocol, board.facts)
  if (worst.path.level >= 3) {
    out.push({ text: `${PROTO_LABEL[worst.wire]} 用户（${percentText(worst.percent)}）：${worst.path.text}`, protocol: true })
  }
  return out
}

/** 退回到某次应用之前：从最新一次往回，逐次换成改动前的样子。 */
export function rewind(board: Board, recordID: number): Draft {
  let draft: Draft = {}
  for (const record of board.history) {
    for (const change of record.groups) {
      const g = board.groups.find((x) => x.id === change.group_id)
      if (g) draft = edit(draft, g, change.before)
    }
    if (record.id === recordID) break
  }
  return draft
}

/** 数据更新后接着用原来的草稿：别处改过的组丢掉草稿，并说出是哪些。 */
export function rebase(draft: Draft, before: Board, after: Board): { draft: Draft; lost: string[] } {
  let next: Draft = {}
  const lost: string[] = []
  for (const [id, state] of Object.entries(draft)) {
    const old = before.groups.find((g) => g.id === Number(id))
    const now = after.groups.find((g) => g.id === Number(id))
    if (now && old && now.version === old.version) next = edit(next, now, state)
    else lost.push(old?.name ?? now?.name ?? id)
  }
  return { draft: next, lost }
}

export const rateText = (rate?: number) => (rate == null ? "—" : `${Number(rate.toFixed(4))}×`)
