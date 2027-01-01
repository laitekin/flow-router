import { EmptyState } from "@/components/empty-state"
import { useEffect, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { errorText } from "@/components/sub2api/shared"
import { dateTime } from "@/lib/format"
import { api, FormError, Loading } from "./parts"
import type { AttributeDef, SiteGroup, UserChange } from "./types"
import { ACTIONS, describeLine } from "./utils"

/** 从这里做过的修改。在 sub2api 后台直接改的不在里面 */
export function ChangeList({ userID, groups, attributes }: { userID?: number; groups: SiteGroup[]; attributes: AttributeDef[] }) {
  const [list, setList] = useState<UserChange[] | null>(null)
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function load(before?: number) {
    setBusy(true)
    try {
      const params = new URLSearchParams()
      if (userID) params.set("user_id", String(userID))
      if (before) params.set("before", String(before))
      const next = await api.get<UserChange[]>(`/users-changes?${params}`)
      setList((old) => (before ? [...(old ?? []), ...next] : next))
      setMore(next.length === 50)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  useEffect(() => { void load() }, [userID])

  if (error) return <FormError>{error}</FormError>
  if (!list) return <Loading />
  if (list.length === 0) return <EmptyState title="还没有从这里修改过" />
  return (
    <>
      <ol className="divide-y divide-border">
        {list.map((c) => (
          <li key={c.id} className="px-5 py-3.5">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
              <time className="tabular-nums text-muted-foreground">{dateTime(c.created_at)}</time>
              <span className="font-medium">{ACTIONS[c.action] ?? c.action}</span>
              {c.user_email && !userID ? <span className="min-w-0 break-all text-muted-foreground">{c.user_email}</span> : null}
              {c.error ? <Badge variant="outline" className="border-danger/40 text-danger">没有成功</Badge> : null}
            </div>
            {c.lines.length > 0 ? <ul className="mt-1.5 space-y-0.5 text-sm text-muted-foreground">{c.lines.flatMap((l) => describeLine(l, groups, attributes)).map((t, i) => <li key={i} className="break-words">{t}</li>)}</ul> : null}
            {c.error ? <p className="mt-1 text-sm text-danger">{c.error}</p> : null}
          </li>
        ))}
      </ol>
      {more ? <div className="flex justify-center border-t border-border py-3"><Button size="sm" variant="ghost" disabled={busy} onClick={() => void load(list.at(-1)?.id)}>更早的记录</Button></div> : null}
    </>
  )
}

export function ChangesTab(props: { groups: SiteGroup[]; attributes: AttributeDef[] }) {
  return <Panel title="修改记录" hint={<span className="max-sm:hidden">只记从这里做的修改，在 sub2api 后台直接改的不在里面</span>}><ChangeList {...props} /></Panel>
}
