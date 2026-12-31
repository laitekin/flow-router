import { useState, type ReactNode } from "react"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { ALL_KEY, type Scope } from "./utils"

export function ScopePicker({ scopes, selected, saved, disabled, onChange, renderExtra }: {
  scopes: Scope[]
  selected: string[]
  /** 已保存的排在前面，勾选时不跳动 */
  saved: string[]
  disabled: boolean
  onChange: (keys: string[]) => void
  renderExtra: (scope: Scope) => ReactNode
}) {
  const [query, setQuery] = useState("")
  const all = selected.includes(ALL_KEY)
  const needle = query.trim().toLowerCase()
  const visible = scopes
    .filter((s) => !needle || `${s.name} ${s.detail}`.toLowerCase().includes(needle))
    .sort((a, b) => Number(saved.includes(b.key)) - Number(saved.includes(a.key)))

  return (
    <div className="flex flex-col gap-3">
      <div className="flex min-h-9 flex-wrap items-center gap-x-4 gap-y-2">
        <p className="text-sm font-medium">用在哪里</p>
        <label className="flex cursor-pointer items-center gap-2 text-sm">
          <Checkbox checked={all} disabled={disabled} onCheckedChange={() => onChange(all ? [] : [ALL_KEY])} />
          全部请求
        </label>
        {all ? null : <Input className="ml-auto w-full sm:w-56" placeholder="搜索名称或域名" aria-label="搜索范围" value={query} onChange={(e) => setQuery(e.target.value)} />}
      </div>
      {all ? null : (
        <ul className="max-h-80 divide-y divide-border overflow-y-auto rounded-lg border border-border">
          {visible.map((s) => {
            const checked = selected.includes(s.key)
            return (
              <li key={s.key}>
                <label className="flex cursor-pointer items-start gap-3 px-3 py-2.5 hover:bg-accent/50">
                  <Checkbox className="mt-0.5" checked={checked} disabled={disabled}
                    onCheckedChange={() => onChange(checked ? selected.filter((key) => key !== s.key) : [...selected, s.key])} />
                  <span className="min-w-0 flex-1 text-sm">
                    <span className="font-medium">{s.name}</span>
                    <span className="ml-2 text-muted-foreground">{s.detail}</span>
                    {renderExtra(s)}
                  </span>
                </label>
              </li>
            )
          })}
          {visible.length === 0 ? <li className="px-3 py-6 text-center text-sm text-muted-foreground">没有匹配的结果</li> : null}
        </ul>
      )}
    </div>
  )
}
