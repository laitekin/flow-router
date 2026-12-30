import { useEffect, useState, type FormEvent } from "react"
import { Copy, RefreshCw } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { useConfirm } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { api, Field, FormError, Loading, Pick, SaveBar, useSubmit, UserDialog } from "./parts"
import type { AttributeDef, SiteUser } from "./types"
import { editPatch, multiValue, parseAmount, parseCount, randomPassword, type UserForm } from "./utils"

const ROLES = [["user", "普通用户"], ["admin", "管理员"]] as const

/** 新建（user 为空）或编辑用户 */
export function UserFormDialog({ user, attributes, onClose, onSaved }: { user?: SiteUser; attributes: AttributeDef[]; onClose: () => void; onSaved: (user?: SiteUser) => void }) {
  const [form, setForm] = useState<UserForm>({
    email: user?.email ?? "", password: user ? "" : randomPassword(), username: user?.username ?? "", notes: user?.notes ?? "",
    role: user?.role ?? "user", concurrency: String(user?.concurrency ?? 5), rpm: String(user?.rpm_limit ?? 0),
  })
  const [balance, setBalance] = useState("")
  const [saved, setSaved] = useState<Record<number, string> | null>(user ? null : {})
  const [values, setValues] = useState<Record<number, string>>({})
  const { busy, error, setError, run } = useSubmit()
  const { confirm, dialog } = useConfirm()
  const set = <K extends keyof UserForm>(key: K, value: UserForm[K]) => { setForm((f) => ({ ...f, [key]: value })); setError(null) }
  const fields = attributes.filter((a) => a.enabled)

  useEffect(() => {
    if (!user || fields.length === 0) return
    api.get<{ attribute_id: number; value: string }[] | null>(`/users/${user.id}/attributes`).then((list) => {
      const map = Object.fromEntries((list ?? []).map((v) => [v.attribute_id, v.value]))
      setSaved(map)
      setValues(map)
    }).catch((e) => setError(`自定义字段没有读到：${e instanceof Error ? e.message : ""}`))
  }, [user?.id])

  const changedValues = Object.fromEntries(Object.entries(values).filter(([id, v]) => v !== (saved?.[Number(id)] ?? "")))

  async function submit(event: FormEvent) {
    event.preventDefault()
    const missing = fields.find((a) => a.required && (!values[a.id] || values[a.id] === "[]"))
    if (missing && (saved || !user)) return setError(`请填写「${missing.name}」`)
    if (user) {
      const result = editPatch(user, form)
      if ("error" in result) return setError(result.error)
      if (result.patch.role === "admin" && !(await confirm({ title: "设为管理员？", description: `${user.email} 会能登录 sub2api 后台，看到并修改所有用户、账号和设置。`, confirmLabel: "设为管理员", destructive: true }))) return
      await run(async () => {
        if (Object.keys(result.patch).length > 0) await api.put(`/users/${user.id}`, result.patch)
        if (Object.keys(changedValues).length > 0) await api.put(`/users/${user.id}/attributes`, { values: changedValues })
        toast.success("已保存")
        onSaved()
        onClose()
      })
      return
    }
    const amount = parseAmount(balance)
    const concurrency = parseCount(form.concurrency)
    const rpm = parseCount(form.rpm)
    if (amount === undefined) return setError("初始余额不对")
    if (concurrency == null || rpm == null) return setError("并发数和每分钟请求数要填 0 或正整数")
    if (form.role === "admin" && !(await confirm({ title: "新建管理员？", description: "这个账号会能登录 sub2api 后台，看到并修改所有内容。", confirmLabel: "新建管理员", destructive: true }))) return
    await run(async () => {
      const created = await api.post<SiteUser>("/users", {
        email: form.email.trim(), password: form.password, username: form.username, notes: form.notes, role: form.role,
        balance: amount ?? 0, concurrency, rpm_limit: rpm,
      })
      if (Object.keys(changedValues).length > 0) {
        await api.put(`/users/${created.id}/attributes`, { values: changedValues }).catch((e) => toast.error(`用户已建好，但自定义字段没有保存：${e.message}`, { duration: 10_000 }))
      }
      toast.success("用户已建好")
      onSaved(created)
      onClose()
    })
  }

  return (
    <UserDialog title={user ? "编辑用户" : "新建用户"} user={user} onClose={onClose}>
      <form onSubmit={submit} className="space-y-4">
        <Field id="u-email" label="邮箱"><Input id="u-email" type="email" required autoComplete="off" value={form.email} onChange={(e) => set("email", e.target.value)} /></Field>
        <Field id="u-password" label={user ? "新密码" : "密码"} hint={user ? "不改就留空。" : "建好后就看不到了，先复制发给用户。"}>
          <div className="flex gap-2">
            <Input id="u-password" type="text" required={!user} minLength={6} autoComplete="new-password" spellCheck={false} className="font-mono" value={form.password} onChange={(e) => set("password", e.target.value)} />
            <Button type="button" variant="outline" size="icon" aria-label="随机生成" title="随机生成" onClick={() => set("password", randomPassword())}><RefreshCw className="size-4" /></Button>
            <Button type="button" variant="outline" size="icon" aria-label="复制密码" title="复制密码" disabled={!form.password}
              onClick={() => navigator.clipboard.writeText(form.password).then(() => toast.success("密码已复制"), () => toast.error("复制失败，请手动选中复制"))}><Copy className="size-4" /></Button>
          </div>
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field id="u-name" label="用户名"><Input id="u-name" autoComplete="off" value={form.username} onChange={(e) => set("username", e.target.value)} /></Field>
          <Field id="u-role" label="角色"><Pick id="u-role" value={form.role} options={ROLES} onChange={(v) => set("role", v as UserForm["role"])} /></Field>
          <Field id="u-concurrency" label="并发数" hint="同时进行的请求数，0 表示不限。"><Input id="u-concurrency" inputMode="numeric" value={form.concurrency} onChange={(e) => set("concurrency", e.target.value)} /></Field>
          <Field id="u-rpm" label="每分钟请求数" hint="0 表示不限，分组自己的限制优先。"><Input id="u-rpm" inputMode="numeric" value={form.rpm} onChange={(e) => set("rpm", e.target.value)} /></Field>
          {!user ? <Field id="u-balance" label="初始余额（美元）"><Input id="u-balance" inputMode="decimal" placeholder="0" value={balance} onChange={(e) => { setBalance(e.target.value); setError(null) }} /></Field> : null}
        </div>
        <Field id="u-notes" label="备注" hint="只有管理员看得到。"><Textarea id="u-notes" rows={2} value={form.notes} onChange={(e) => set("notes", e.target.value)} /></Field>
        {fields.length === 0 ? null : saved ? fields.map((def) => (
          <AttributeInput key={def.id} def={def} value={values[def.id] ?? ""} onChange={(v) => { setValues((all) => ({ ...all, [def.id]: v })); setError(null) }} />
        )) : error ? null : <Loading />}
        <FormError>{error}</FormError>
        <SaveBar busy={busy} label={user ? "保存" : "新建"} onClose={onClose} />
      </form>
      {dialog}
    </UserDialog>
  )
}

function AttributeInput({ def, value, onChange }: { def: AttributeDef; value: string; onChange: (value: string) => void }) {
  const id = `attr-${def.id}`
  const label = <>{def.name}{def.required ? <span className="text-danger"> *</span> : null}</>
  const options = (def.options ?? []).map((o) => [o.value, o.label] as const)
  if (def.type === "multi_select") {
    const chosen = multiValue(value)
    return (
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{label}</legend>
        <div className="flex flex-wrap gap-x-5 gap-y-2">
          {options.map(([v, text]) => (
            <label key={v} className="flex cursor-pointer items-center gap-2 text-sm">
              <Checkbox checked={chosen.includes(v)} onCheckedChange={(on) => onChange(JSON.stringify(on ? [...chosen, v] : chosen.filter((x) => x !== v)))} />{text}
            </label>
          ))}
        </div>
        {def.description ? <p className="text-xs text-muted-foreground">{def.description}</p> : null}
      </fieldset>
    )
  }
  return (
    <Field id={id} label={label} hint={def.description}>
      {def.type === "select" ? <Pick id={id} value={value} options={options} empty="不选" onChange={onChange} />
        : def.type === "textarea" ? <Textarea id={id} rows={2} placeholder={def.placeholder} value={value} onChange={(e) => onChange(e.target.value)} />
          : <Input id={id} type={def.type} placeholder={def.placeholder} value={value} onChange={(e) => onChange(e.target.value)} />}
    </Field>
  )
}
