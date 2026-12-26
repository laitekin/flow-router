import { useState, type FormEvent } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Panel } from "@/components/ui/panel"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import type { Sub2APIGroup } from "@/lib/api-types"
import { formatRatio } from "@/lib/format"
import { cn } from "@/lib/utils"
import { parsePrice, setGroup, type Draft } from "./edits"
import { groupVisibility } from "./overview-utils"

export function GroupsTab({ groups, draft, onDraft }: { groups: Sub2APIGroup[]; draft: Draft; onDraft: (draft: Draft) => void }) {
  const [editing, setEditing] = useState<Sub2APIGroup | null>(null)
  return (
    <Panel>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="pl-4">分组</TableHead>
            <TableHead>网站展示</TableHead>
            <TableHead className="text-right">倍率</TableHead>
            <TableHead className="text-right">可用账号</TableHead>
            <TableHead className="text-right">模型</TableHead>
            <TableHead>模型白名单</TableHead>
            <TableHead className="pr-4"><span className="sr-only">操作</span></TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {groups.map((group) => {
            const visibility = groupVisibility(group)
            const edit = draft.groups[group.id]
            return (
              <TableRow key={group.id} className={cn(!group.active && "text-muted-foreground")}>
                <TableCell className="pl-4">
                  <div className="font-medium">{group.name}{edit ? <span className="ml-2 text-xs font-normal text-warning">未保存</span> : null}</div>
                  <div className="text-xs text-muted-foreground">{group.platform}</div>
                </TableCell>
                <TableCell>
                  <Badge variant={visibility.shown ? "default" : "outline"} className={cn(!visibility.shown && "text-muted-foreground")}>{visibility.label}</Badge>
                  {visibility.reason ? <div className="mt-1 text-xs text-muted-foreground">{visibility.reason}</div> : null}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatRatio(group.rate_multiplier)}
                  {edit?.rate_multiplier != null ? <span className="ml-1.5 text-warning">→ {formatRatio(edit.rate_multiplier)}</span> : null}
                </TableCell>
                <TableCell className={cn("text-right tabular-nums", group.active && group.accounts === 0 && "text-warning")}>{group.accounts}</TableCell>
                <TableCell className="text-right tabular-nums">
                  {group.model_count}
                  {group.unpriced_count > 0 ? <div className="text-xs text-warning">{group.unpriced_count} 个没有价格</div> : null}
                </TableCell>
                <TableCell className="text-muted-foreground">{group.allowlist ? "已开启" : "未开启"}</TableCell>
                <TableCell className="pr-4 text-right"><Button size="sm" variant="outline" onClick={() => setEditing(group)}>修改</Button></TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {editing ? <GroupDialog group={editing} draft={draft} onDraft={onDraft} onClose={() => setEditing(null)} /> : null}
    </Panel>
  )
}

function GroupDialog({ group, draft, onDraft, onClose }: { group: Sub2APIGroup; draft: Draft; onDraft: (draft: Draft) => void; onClose: () => void }) {
  const edit = draft.groups[group.id]
  const [rate, setRate] = useState(String(edit?.rate_multiplier ?? group.rate_multiplier))
  const [active, setActive] = useState(edit?.active ?? group.active)
  const [open, setOpen] = useState(!(edit?.is_exclusive ?? group.is_exclusive))
  const [error, setError] = useState<string | null>(null)

  function submit(event: FormEvent) {
    event.preventDefault()
    const value = parsePrice(rate)
    if (!value) {
      setError("倍率要大于 0")
      return
    }
    onDraft(setGroup(draft, group, { rate_multiplier: value, active, is_exclusive: !open }))
    onClose()
  }

  return (
    <Dialog open onOpenChange={(v) => !v && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{group.name}</DialogTitle>
          <DialogDescription>确定后先不生效，保存前可以预览。</DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-5">
          <div className="space-y-1.5">
            <Label htmlFor="group-rate">倍率</Label>
            <Input id="group-rate" inputMode="decimal" autoComplete="off" value={rate} onChange={(e) => { setRate(e.target.value); setError(null) }} className="w-40 tabular-nums" />
            <p className="text-xs text-muted-foreground">实付价 = 基础价 × 倍率，分组里所有模型一起变。</p>
          </div>
          <Toggle label="启用" hint="关闭后，用这个分组的密钥会马上不能调用。" checked={active} onChange={setActive} />
          <Toggle label="公开" hint="关闭后，只有被授权的用户能看到和使用。" checked={open} onChange={setOpen} />
          {error ? <p role="alert" className="text-sm text-danger">{error}</p> : null}
          <DialogFooter><Button type="submit">确定</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function Toggle({ label, hint, checked, onChange }: { label: string; hint: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="flex items-start justify-between gap-4">
      <span>
        <span className="block text-sm font-medium">{label}</span>
        <span className="mt-0.5 block text-xs text-muted-foreground">{hint}</span>
      </span>
      <Switch checked={checked} onCheckedChange={onChange} className="mt-0.5" />
    </label>
  )
}
