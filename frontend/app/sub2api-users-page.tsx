import { ErrorState } from "@/components/empty-state"
import { useEffect, useState } from "react"
import { Link, useSearchParams } from "react-router-dom"
import { LoadingPanel } from "@/components/load-boundary"
import { AttributesTab } from "@/components/site-users/attributes"
import { ChangesTab } from "@/components/site-users/changes"
import { useLoad } from "@/components/site-users/parts"
import type { AttributeDef, SiteGroup } from "@/components/site-users/types"
import { UsersTable } from "@/components/site-users/users-table"
import { listToParams, parseList, type ListState } from "@/components/site-users/utils"
import { errorText } from "@/components/sub2api/shared"
import { Button } from "@/components/ui/button"
import { Panel } from "@/components/ui/panel"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { apiFetch } from "@/lib/api"
import type { Sub2APISite } from "@/lib/api-types"

const TABS = ["users", "attributes", "changes"]

export default function Sub2APIUsersPage() {
  const [site, setSite] = useState<Sub2APISite | null | undefined>(undefined)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => { apiFetch<Sub2APISite | null>("/sub2api/site").then(setSite).catch((e) => setError(errorText(e))) }, [])

  if (error) return <ErrorState title="页面没有读到" error={error} onRetry={() => window.location.reload()} />
  if (site === undefined) return <LoadingPanel />
  if (site === null) {
    return (
      <Panel className="mx-auto max-w-xl p-6">
        <h2 className="text-lg font-semibold">先连接你的 sub2api</h2>
        <p className="mt-1.5 mb-5 text-sm leading-6 text-muted-foreground">填好地址和管理员密钥后，就能在这里管理用户。</p>
        <Button asChild><Link to="/sub2api">去连接</Link></Button>
      </Panel>
    )
  }
  return <Workspace key={site.base_url} />
}

function Workspace() {
  const [params, setParams] = useSearchParams()
  const groups = useLoad<SiteGroup[]>("/users-groups")
  const attributes = useLoad<AttributeDef[] | null>("/user-attributes")
  const tab = TABS.includes(params.get("tab") ?? "") ? params.get("tab")! : "users"
  const problem = groups.error ?? attributes.error
  if (problem) return <ErrorState title="sub2api 没有回应" error={problem} onRetry={() => { groups.reload(); attributes.reload() }} action={<Button asChild size="sm" variant="outline"><Link to="/sub2api">检查连接</Link></Button>} />
  if (!groups.data || attributes.data === null && !attributes.loaded) return <LoadingPanel shape="table" label="正在读取 sub2api…" />
  const defs = attributes.data ?? []

  return (
    <Tabs value={tab} onValueChange={(value) => setParams(value === "users" ? {} : { tab: value }, { replace: true })} className="gap-4">
      <TabsList>
        <TabsTrigger value="users">用户</TabsTrigger>
        <TabsTrigger value="attributes">自定义字段</TabsTrigger>
        <TabsTrigger value="changes">修改记录</TabsTrigger>
      </TabsList>
      <TabsContent value="users" className="flex flex-col gap-4">
        <UsersTable key={defs.map((d) => `${d.id}${d.enabled}`).join()} state={parseList(params)} onState={(next: ListState) => setParams(listToParams(next), { replace: true })} groups={groups.data} attributes={defs} />
      </TabsContent>
      <TabsContent value="attributes"><AttributesTab attributes={defs} onChanged={attributes.reload} /></TabsContent>
      <TabsContent value="changes"><ChangesTab groups={groups.data} attributes={defs} /></TabsContent>
    </Tabs>
  )
}
