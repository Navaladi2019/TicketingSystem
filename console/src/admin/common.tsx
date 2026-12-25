import * as React from "react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, VersionConflict, type EntityTypeVersion, type GroupList } from "@nava/sdk"
import { Button } from "@nava/ui"
import { XIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { useMe } from "~/hooks/useMe"
import { shortId } from "~/hooks/names"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { useT } from "~/i18n/i18n"
import { UUID_RE, type ApiFieldError, type IdSet } from "./model"

export const inputClass = "h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
export const tagClass = "inline-flex items-center rounded-md border px-2 py-0.5 text-xs"

export function useTenantId(): string {
  return useMe().data?.tenant_id ?? ""
}

/** One entity type's current version; refetches every 5 s while a backfill is running. */
export function useType(key: string) {
  const api = useApi()
  const tenant = useTenantId()
  return useQuery<EntityTypeVersion>({
    queryKey: ["admin", "type", tenant, key],
    queryFn: () => api.entityTypes.get(key),
    refetchInterval: (q) => {
      const s = q.state.data?.backfill?.state
      return s === "pending" || s === "filling" || s === "running" ? 5000 : false
    },
  })
}

/** The errors of a failed call as the form shows them: by pointer, with the rest at the top. */
export function problemOf(e: unknown): { status: number; detail: string; fields: ApiFieldError[]; conflict: boolean } {
  if (e instanceof NavaProblem) {
    return { status: e.status, detail: e.detail || e.title, fields: (e.fields ?? []) as ApiFieldError[], conflict: e instanceof VersionConflict }
  }
  return { status: 0, detail: e instanceof Error ? e.message : String(e), fields: [], conflict: false }
}

export function ErrorList({ lines, testId }: { lines: string[]; testId?: string }) {
  if (lines.length === 0) return null
  return (
    <ul role="alert" data-testid={testId} className="flex flex-col gap-1 rounded-md border border-destructive/40 p-3 text-sm text-destructive">
      {lines.map((l, i) => (
        <li key={i}>{l}</li>
      ))}
    </ul>
  )
}

export function errorLine(f: ApiFieldError): string {
  return [f.pointer, f.rule ?? f.code ?? f.message ?? f.detail].filter(Boolean).join(": ")
}

/** A group by its path, a user by its name; anything else a short id with the full id on hover. */
export function useIdLabels(extraIds: readonly string[] = []) {
  const me = useMe()
  const t = useT()
  const api = useApi()
  // Every live group of the tenant (tenant admins), so a group the admin is not in still has its path.
  const all = useQuery<GroupList>({ queryKey: ["admin", "groups", me.data?.tenant_id ?? ""], enabled: me.data !== undefined, staleTime: 60_000, retry: false, queryFn: () => api.groups.list() })
  const groups = new Map([...(all.data?.items ?? []), ...(me.data?.group_paths ?? [])].map((g) => [g.id, g.path]))
  const names = usePrincipalNames(extraIds, me.data?.tenant_id ?? "")
  return {
    groups: me.data?.group_paths ?? [],
    group: (id: string) => groups.get(id) ?? shortId(id),
    /** A group by its path when it is one, else a person by name. For ids found inside a rule. */
    name: (id: string) => (groups.has(id) ? groups.get(id)! : UUID_RE.test(id) ? names.nameOf(id) : shortId(id)),
    user: (id: string) => (UUID_RE.test(id) ? names.nameOf(id) : shortId(id)),
    t,
  }
}

/** A search box over `GET /groups?q=`: type, ArrowDown to the results, Enter to add, Escape to close. */
function GroupPicker({ label, onPick }: { label: string; onPick: (id: string) => void }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const tenant = useTenantId()
  const [text, setText] = React.useState("")
  const [q, setQ] = React.useState("")
  const [open, setOpen] = React.useState(false)
  const [active, setActive] = React.useState(-1)
  const uid = React.useId()
  React.useEffect(() => {
    const h = setTimeout(() => setQ(text.trim()), 250)
    return () => clearTimeout(h)
  }, [text])
  const res = useQuery<GroupList>({ queryKey: ["admin", "group-search", tenant, q], enabled: open && q !== "", staleTime: 30_000, retry: false, queryFn: () => api.groups.list({ q }) })
  const items = q === "" ? [] : (res.data?.items ?? [])
  const pick = (g: { id: string; name: string; path: string }) => {
    qc.setQueryData<GroupList>(["admin", "groups", tenant], (old) => ({ truncated: false, ...old, items: [...(old?.items ?? []).filter((x) => x.id !== g.id), g] }))
    onPick(g.id)
    setText("")
    setQ("")
    setOpen(false)
    setActive(-1)
  }
  const shown = open && q !== ""
  return (
    <div className="relative flex flex-col gap-1">
      <label htmlFor={`${uid}-input`} className="text-sm">
        {t("approval.groups.search")}
      </label>
      <input
        id={`${uid}-input`}
        role="combobox"
        aria-label={t("approval.groups.search") + ": " + label}
        aria-expanded={shown}
        aria-controls={`${uid}-list`}
        aria-autocomplete="list"
        aria-activedescendant={active >= 0 ? `${uid}-${active}` : undefined}
        className={`${inputClass} max-w-xs`}
        value={text}
        onChange={(e) => { setText(e.target.value); setOpen(true); setActive(-1) }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" && items.length > 0) { e.preventDefault(); setOpen(true); setActive((a) => Math.min(a + 1, items.length - 1)) }
          else if (e.key === "ArrowUp" && items.length > 0) { e.preventDefault(); setActive((a) => Math.max(a - 1, 0)) }
          else if (e.key === "Enter" && active >= 0 && items[active]) { e.preventDefault(); pick(items[active]!) }
          else if (e.key === "Escape" && shown) { e.preventDefault(); e.stopPropagation(); setOpen(false); setActive(-1) }
        }}
      />
      <ul id={`${uid}-list`} role="listbox" aria-label={t("approval.groups.results")} hidden={!shown} className="max-h-48 max-w-xs overflow-auto rounded-md border bg-background text-sm">
        {items.map((g, i) => (
          <li key={g.id} id={`${uid}-${i}`} role="option" aria-selected={i === active} className={`cursor-pointer px-3 py-1 ${i === active ? "bg-accent" : ""}`} onMouseDown={(e) => { e.preventDefault(); pick(g) }}>
            {g.path}
          </li>
        ))}
        {shown && !res.isPending && items.length === 0 ? <li className="px-3 py-1 text-muted-foreground">{t("approval.groups.none")}</li> : null}
        {res.data?.truncated ? <li className="px-3 py-1 text-muted-foreground">{t("approval.groups.more")}</li> : null}
      </ul>
    </div>
  )
}

/** Groups and users of one list: chips with a remove button, a picker of the admin's own groups, and a paste box. */
export function IdSetEditor({ label, value, onChange }: { label: string; value: IdSet; onChange: (v: IdSet) => void }) {
  const t = useT()
  const labels = useIdLabels(value.users)
  const [text, setText] = React.useState("")
  const bad = text !== "" && !UUID_RE.test(text.trim())
  const add = (kind: "groups" | "users", id: string) => {
    const clean = id.trim().toLowerCase()
    if (!UUID_RE.test(clean) || value[kind].includes(clean)) return
    onChange({ ...value, [kind]: [...value[kind], clean] })
    setText("")
  }
  const own = labels.groups.filter((g) => !value.groups.includes(g.id))
  return (
    <fieldset className="flex flex-col gap-2 rounded-md border p-3">
      <legend className="px-1 text-sm font-medium">{label}</legend>
      <ul className="flex flex-wrap gap-2" aria-label={label}>
        {value.groups.map((id) => (
          <li key={`g${id}`} className={tagClass}>
            <span title={id}>{labels.group(id)}</span>
            <button type="button" aria-label={t("admin.ids.remove", { name: labels.group(id) })} className="ml-1" onClick={() => onChange({ ...value, groups: value.groups.filter((g) => g !== id) })}>
              <XIcon className="size-3" />
            </button>
          </li>
        ))}
        {value.users.map((id) => (
          <li key={`u${id}`} className={tagClass}>
            <span title={id}>{labels.user(id)}</span>
            <button type="button" aria-label={t("admin.ids.remove", { name: labels.user(id) })} className="ml-1" onClick={() => onChange({ ...value, users: value.users.filter((u) => u !== id) })}>
              <XIcon className="size-3" />
            </button>
          </li>
        ))}
      </ul>
      <GroupPicker label={label} onPick={(id) => add("groups", id)} />
      {own.length > 0 ? (
        <select aria-label={t("admin.ids.addOwn", { list: label })} className={inputClass} value="" onChange={(e) => add("groups", e.target.value)}>
          <option value="">{t("admin.ids.addOwnPlaceholder")}</option>
          {own.map((g) => (
            <option key={g.id} value={g.id}>
              {g.path}
            </option>
          ))}
        </select>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <input aria-label={t("admin.ids.paste", { list: label })} aria-invalid={bad} className={`${inputClass} max-w-xs`} value={text} onChange={(e) => setText(e.target.value)} />
        <Button type="button" variant="outline" disabled={!text || bad} onClick={() => add("groups", text)}>
          {t("admin.ids.addGroup")}
        </Button>
        <Button type="button" variant="outline" disabled={!text || bad} onClick={() => add("users", text)}>
          {t("admin.ids.addUser")}
        </Button>
      </div>
      {bad ? <p className="text-sm text-destructive">{t("admin.ids.notUuid")}</p> : null}
    </fieldset>
  )
}

/**
 * One idempotency key per submit: kept while nothing changes, renewed by `renew()` on every edit and by `refused(error)`
 * after a 4xx. The server replays a stored 4xx for its key, so an unchanged retry needs a new one once the cause is fixed.
 * A lost connection, a 5xx or `idempotency_in_flight` may still have written, so those keep the key.
 */
export function useIdempotencyKey() {
  const ref = React.useRef(globalThis.crypto.randomUUID())
  const renew = () => void (ref.current = globalThis.crypto.randomUUID())
  const refused = (e: unknown) => {
    if (e instanceof NavaProblem && e.status >= 400 && e.status < 500 && e.code !== "idempotency_in_flight") renew()
  }
  return { current: () => ref.current, renew, refused }
}

/** Warns before leaving while `dirty()` (a refresh or a closed tab). Edits live in memory only. */
export function useUnsavedWarning(dirty: boolean) {
  const ref = React.useRef(dirty)
  ref.current = dirty
  React.useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (ref.current) e.preventDefault()
    }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [])
}
