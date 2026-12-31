import type {
  GatewayPlugin, GatewayPluginBinding, GatewayPluginConfigField, GatewayPluginHook, GatewayPluginValue,
} from "@/lib/api-types"

export const HOOK_LABEL: Record<GatewayPluginHook, string> = {
  admit: "准入检查",
  request: "改请求",
  response: "改响应",
  stream: "改流式回答",
  done: "结束后通知",
}

export interface Scope extends GatewayPluginBinding {
  key: string
  name: string
  detail: string
}

export const ALL_KEY = "all"

export const scopeKey = (b: { kind: string; id?: number }) => (b.kind === "all" ? ALL_KEY : `${b.kind}:${b.id}`)

/** 只做准入检查的插件在选上游之前运行，绑定上游不会生效。 */
export const canBindUpstream = (hooks: GatewayPluginHook[]) => hooks.some((hook) => hook !== "admit")

export type Values = Record<string, GatewayPluginValue | "">

/** 表单里的值转成提交的内容；没填的不提交，由后端取默认值或保留原密文。 */
export function toConfig(fields: GatewayPluginConfigField[], values: Values): Record<string, GatewayPluginValue> {
  const out: Record<string, GatewayPluginValue> = {}
  for (const field of fields) {
    const value = values[field.key]
    if (value === undefined || (value === "" && (field.type !== "string" && field.type !== "text" || field.secret))) continue
    out[field.key] = field.type === "number" ? Number(value) : value
  }
  return out
}

/** 还缺哪一项必填配置，没有则为空。 */
export function missingField(plugin: Pick<GatewayPlugin, "config" | "secrets_set">, values: Values): string | undefined {
  return plugin.config?.find((field) =>
    field.required && (values[field.key] === undefined || values[field.key] === "") && !plugin.secrets_set.includes(field.key))?.label
}

export function sameKeys(a: string[], b: string[]) {
  return a.length === b.length && a.every((key) => b.includes(key))
}
