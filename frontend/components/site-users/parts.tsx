import { RowsSkeleton } from "@/components/load-boundary"
import { useEffect, useState, type ReactNode } from "react"
import { Loader2 } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { errorText } from "@/components/sub2api/shared"
import { useBusy } from "@/lib/activity"
import { apiFetch } from "@/lib/api"
import { recall, remember } from "@/lib/query-cache"
import { cn } from "@/lib/utils"
import type { SiteUser } from "./types"

const post = (method: string) => <T,>(path: string, body?: unknown, headers?: Record<string, string>) =>
  apiFetch<T>(`/sub2api${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body), headers })
export const api = {
  get: <T,>(path: string, signal?: AbortSignal) => apiFetch<T>(`/sub2api${path}`, { signal }),
  post: post("POST"), put: post("PUT"), delete: post("DELETE"),
}

/** 打开时读一次；reload 重新读。remembered 的先给上次的内容，只用在纯展示的地方。 */
export function useLoad<T>(path: string, { remembered = false } = {}) {
  const [data, setData] = useState<T | null>(() => (remembered ? recall<T>(path) ?? null : null))
  const [loaded, setLoaded] = useState(() => data !== null)
  const [settled, setSettled] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [version, setVersion] = useState(0)
  useEffect(() => {
    const abort = new AbortController()
    setError(null)
    api.get<T>(path, abort.signal).then((d) => { if (remembered) remember(path, d); if (!abort.signal.aborted) { setData(d); setLoaded(true) } })
      .catch((e) => !abort.signal.aborted && setError(errorText(e)))
      .finally(() => !abort.signal.aborted && setSettled(path))
    return () => abort.abort()
  }, [path, version, remembered])
  useBusy(settled !== path)
  return { data, setData, loaded, error, reload: () => setVersion((v) => v + 1) }
}

export function UserDialog({ title, user, description, wide, onClose, children }: {
  title: string
  user?: Pick<SiteUser, "email" | "id">
  description?: ReactNode
  wide?: boolean
  onClose: () => void
  children: ReactNode
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className={cn("max-h-[calc(100dvh-2rem)] overflow-y-auto", wide && "sm:max-w-3xl")}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription className={cn(!user && !description && "sr-only")}>
            {user ? <span className="break-all">{user.email}</span> : null}{user && description ? <br /> : null}{description ?? (user ? null : title)}
          </DialogDescription>
        </DialogHeader>
        {children}
      </DialogContent>
    </Dialog>
  )
}

export function Field({ id, label, hint, className, children }: { id?: string; label: ReactNode; hint?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <div className={cn("min-w-0 space-y-1.5", className)}>
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint ? <p className="text-xs leading-5 text-muted-foreground">{hint}</p> : null}
    </div>
  )
}

export function FormError({ children }: { children: ReactNode }) {
  return children ? <p role="alert" className="text-sm text-danger">{children}</p> : null
}

export function SaveBar({ busy, disabled, label = "保存", danger, note, onClose }: { busy: boolean; disabled?: boolean; label?: string; danger?: boolean; note?: ReactNode; onClose: () => void }) {
  return (
    <DialogFooter className="sm:items-center">
      {/* 手机上按钮是倒着排的，说明要在最上面 */}
      {note ? <p className="text-sm text-muted-foreground max-sm:order-last sm:mr-auto">{note}</p> : null}
      <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
      <Button type="submit" variant={danger ? "destructive" : "default"} disabled={busy || disabled}>{busy ? <Loader2 className="size-4 animate-spin" /> : null}{label}</Button>
    </DialogFooter>
  )
}

const NONE = "__none__"
/** 下拉选择；空字符串表示「全部」或「不选」 */
export function Pick({ id, value, onChange, options, empty, label, className }: {
  id?: string
  value: string
  onChange: (value: string) => void
  options: readonly (readonly [string, string])[]
  empty?: string
  label?: string
  className?: string
}) {
  return (
    <Select value={value || NONE} onValueChange={(v) => onChange(v === NONE ? "" : v)}>
      <SelectTrigger id={id} aria-label={label} className={cn("w-full", className)}><SelectValue /></SelectTrigger>
      <SelectContent>
        {empty != null ? <SelectItem value={NONE}>{empty}</SelectItem> : null}
        {options.map(([v, text]) => <SelectItem key={v} value={v}>{text}</SelectItem>)}
      </SelectContent>
    </Select>
  )
}

export function StatusBadge({ user }: { user: Pick<SiteUser, "status"> }) {
  return user.status === "active"
    ? <span className="text-muted-foreground">正常</span>
    : <Badge variant="outline" className="border-danger/40 text-danger">已停用</Badge>
}

export function Loading() {
  return <RowsSkeleton />
}

/** 提交一次：防连点，出错时留在原处 */
export function useSubmit() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const run = async (work: () => Promise<void>) => {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await work()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return { busy, error, setError, run }
}
