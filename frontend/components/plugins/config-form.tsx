import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import type { GatewayPlugin, GatewayPluginConfigField, GatewayPluginValue } from "@/lib/api-types"
import type { Values } from "./utils"

export function ConfigForm({ plugin, values, disabled, onChange }: {
  plugin: GatewayPlugin
  values: Values
  disabled: boolean
  onChange: (key: string, value: GatewayPluginValue) => void
}) {
  if (!plugin.config?.length) return null
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      {plugin.config.map((field) => {
        const id = `${plugin.id}-${field.key}`
        return (
          <div key={field.key} className={field.type === "text" ? "flex flex-col gap-1.5 sm:col-span-2" : "flex flex-col gap-1.5"}>
            <Label htmlFor={id}>{field.label}{field.required ? <span className="text-danger" aria-label="必填">*</span> : null}</Label>
            <Field id={id} field={field} value={values[field.key]} filled={plugin.secrets_set.includes(field.key)} disabled={disabled}
              onChange={(value) => onChange(field.key, value)} />
            {field.description ? <p className="text-sm text-muted-foreground">{field.description}</p> : null}
          </div>
        )
      })}
    </div>
  )
}

function Field({ id, field, value, filled, disabled, onChange }: {
  id: string
  field: GatewayPluginConfigField
  value: GatewayPluginValue | undefined
  filled: boolean
  disabled: boolean
  onChange: (value: GatewayPluginValue) => void
}) {
  if (field.type === "boolean") return <Switch id={id} checked={value === true} disabled={disabled} onCheckedChange={onChange} />
  const text = value === undefined ? "" : String(value)
  if (field.type === "select") {
    return (
      <Select value={text} disabled={disabled} onValueChange={onChange}>
        <SelectTrigger id={id} className="w-full"><SelectValue placeholder="请选择" /></SelectTrigger>
        <SelectContent>{field.options?.map((option) => <SelectItem key={option} value={option}>{option}</SelectItem>)}</SelectContent>
      </Select>
    )
  }
  const placeholder = filled ? "已填写，留空表示不改" : undefined
  if (field.type === "text") return <Textarea id={id} value={text} placeholder={placeholder} disabled={disabled} onChange={(e) => onChange(e.target.value)} />
  return (
    <Input id={id} value={text} placeholder={placeholder} disabled={disabled} autoComplete="off" step="any"
      type={field.secret ? "password" : field.type === "number" ? "number" : "text"} onChange={(e) => onChange(e.target.value)} />
  )
}
