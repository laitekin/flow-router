import { EmptyState } from "@/components/empty-state"
import { useState } from "react"
import { ArrowDown, ArrowUp, Plus, X } from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { Panel } from "@/components/ui/panel"
import { Switch } from "@/components/ui/switch"
import { moveItem } from "@/components/sub2api/overview-utils"
import { errorText } from "@/components/sub2api/shared"
import { api, Field, FormError, Pick, SaveBar, useSubmit, UserDialog } from "./parts"
import type { AttributeDef, AttributeType } from "./types"

const TYPES: [AttributeType, string][] = [
  ["text", "单行文字"], ["textarea", "多行文字"], ["number", "数字"], ["email", "邮箱"], ["url", "网址"], ["date", "日期"], ["select", "单选"], ["multi_select", "多选"],
]

/** 给用户加的额外资料项，例如「来源渠道」 */
export function AttributesTab({ attributes, onChanged }: { attributes: AttributeDef[]; onChanged: () => void }) {
  const [editing, setEditing] = useState<AttributeDef | "new" | null>(null)
  const [busy, setBusy] = useState(false)
  const { confirm, dialog } = useConfirm()

  async function act(work: () => Promise<unknown>, done: string) {
    setBusy(true)
    try {
      await work()
      toast.success(done)
      onChanged()
    } catch (e) {
      toast.error(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const move = (from: number, to: number) => act(() => api.put("/user-attributes-order", { ids: moveItem(attributes, from, to).map((a) => a.id) }), "已调整顺序")

  return (
    <Panel title="自定义字段" hint={<span className="max-sm:hidden">给用户加额外的资料，例如「来源」「等级」，可以在列表里显示和筛选</span>}
      action={<Button size="sm" onClick={() => setEditing("new")}><Plus className="size-4" />新增字段</Button>}>
      {attributes.length === 0 ? <EmptyState title="还没有自定义字段">例如「来源」「等级」，加好后可以在用户列表里显示和筛选。</EmptyState> : (
        <ol className="divide-y divide-border">
          {attributes.map((a, i) => (
            <li key={a.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-5 py-3">
              <div className="min-w-0 flex-1 basis-52">
                <p className="text-sm font-medium">{a.name}{a.required ? <span className="text-danger"> *</span> : null}{!a.enabled ? <Badge variant="outline" className="ml-2 text-muted-foreground">已停用</Badge> : null}</p>
                <p className="mt-0.5 text-xs text-muted-foreground">{TYPES.find(([t]) => t === a.type)?.[1] ?? a.type} · <code>{a.key}</code>{a.options?.length ? ` · ${a.options.map((o) => o.label).join("、")}` : ""}</p>
              </div>
              <div className="flex shrink-0">
                <Button variant="ghost" size="icon" className="size-9" disabled={busy || i === 0} aria-label={`上移 ${a.name}`} onClick={() => void move(i, i - 1)}><ArrowUp className="size-4" /></Button>
                <Button variant="ghost" size="icon" className="size-9" disabled={busy || i === attributes.length - 1} aria-label={`下移 ${a.name}`} onClick={() => void move(i, i + 1)}><ArrowDown className="size-4" /></Button>
              </div>
              <Button size="sm" variant="outline" onClick={() => setEditing(a)}>修改</Button>
              <Button size="sm" variant="ghost" className="text-danger hover:text-danger" disabled={busy} onClick={async () => {
                if (await confirm({ title: `删除「${a.name}」？`, description: "所有用户在这一项填过的内容会一起删除，不能恢复。只是不想用的话，可以改成停用。", confirmLabel: "删除", destructive: true })) {
                  await act(() => api.delete(`/user-attributes/${a.id}?name=${encodeURIComponent(a.name)}`), "已删除")
                }
              }}>删除</Button>
            </li>
          ))}
        </ol>
      )}
      {editing ? <AttributeDialog def={editing === "new" ? undefined : editing} onClose={() => setEditing(null)} onSaved={onChanged} /> : null}
      {dialog}
    </Panel>
  )
}

function AttributeDialog({ def, onClose, onSaved }: { def?: AttributeDef; onClose: () => void; onSaved: () => void }) {
  const [form, setForm] = useState({
    key: def?.key ?? "", name: def?.name ?? "", type: def?.type ?? ("text" as AttributeType), description: def?.description ?? "", placeholder: def?.placeholder ?? "",
    required: def?.required ?? false, enabled: def?.enabled ?? true, options: def?.options ?? [],
  })
  const { busy, error, setError, run } = useSubmit()
  const set = (patch: Partial<typeof form>) => { setForm((f) => ({ ...f, ...patch })); setError(null) }
  const choice = form.type === "select" || form.type === "multi_select"
  return (
    <UserDialog title={def ? "修改字段" : "新增字段"} onClose={onClose}>
      <form className="space-y-4" onSubmit={(e) => {
        e.preventDefault()
        const options = form.options.map((o) => ({ ...o, label: o.label.trim(), value: (o.value || o.label).trim() })).filter((o) => o.label)
        if (!form.name.trim() || !form.key.trim()) return setError("请填写名称和标识")
        if (choice && options.length === 0) return setError("至少加一个选项")
        if (new Set(options.map((o) => o.value)).size !== options.length) return setError("选项不能重复")
        const body = { ...form, name: form.name.trim(), key: form.key.trim(), options: choice ? options : undefined }
        void run(async () => {
          if (def) await api.put(`/user-attributes/${def.id}`, body)
          else await api.post("/user-attributes", body)
          toast.success("已保存")
          onSaved()
          onClose()
        })
      }}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field id="a-name" label="名称"><Input id="a-name" autoComplete="off" value={form.name} onChange={(e) => set({ name: e.target.value })} /></Field>
          <Field id="a-key" label="标识" hint="程序里用的名字，用英文。"><Input id="a-key" autoComplete="off" className="font-mono" value={form.key} onChange={(e) => set({ key: e.target.value })} /></Field>
          <Field id="a-type" label="类型"><Pick id="a-type" value={form.type} options={TYPES} onChange={(v) => set({ type: v as AttributeType })} /></Field>
          <Field id="a-ph" label="输入框里的提示"><Input id="a-ph" autoComplete="off" value={form.placeholder} onChange={(e) => set({ placeholder: e.target.value })} /></Field>
        </div>
        <Field id="a-desc" label="说明"><Input id="a-desc" autoComplete="off" value={form.description} onChange={(e) => set({ description: e.target.value })} /></Field>
        {choice ? (
          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">选项</legend>
            {form.options.map((o, i) => (
              <div key={i} className="flex gap-2">
                <Input aria-label={`第 ${i + 1} 个选项`} value={o.label} onChange={(e) => set({ options: form.options.map((x, n) => (n === i ? { ...x, label: e.target.value } : x)) })} />
                <Button type="button" variant="ghost" size="icon" aria-label={`删除第 ${i + 1} 个选项`} onClick={() => set({ options: form.options.filter((_, n) => n !== i) })}><X className="size-4" /></Button>
              </div>
            ))}
            <Button type="button" size="sm" variant="outline" onClick={() => set({ options: [...form.options, { value: "", label: "" }] })}><Plus className="size-4" />加一个选项</Button>
          </fieldset>
        ) : null}
        <div className="flex flex-wrap gap-x-8 gap-y-3">
          <label className="flex cursor-pointer items-center gap-2 text-sm"><Switch checked={form.required} onCheckedChange={(required) => set({ required })} />必填</label>
          <label className="flex cursor-pointer items-center gap-2 text-sm"><Switch checked={form.enabled} onCheckedChange={(enabled) => set({ enabled })} />启用</label>
        </div>
        <FormError>{error}</FormError>
        <SaveBar busy={busy} onClose={onClose} />
      </form>
    </UserDialog>
  )
}
