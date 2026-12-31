import * as React from "react"
import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type AuditEntryList } from "@nava/sdk"
import { Button, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@nava/ui"
import { InfoIcon, LockIcon, ScrollTextIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { shortId } from "~/hooks/names"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT } from "~/i18n/i18n"
import { useMe } from "~/hooks/useMe"
import { tenantLabel } from "~/shell/Shell"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, ForbiddenState, Spinner, StatePanel } from "~/states/states"
import { diffLines } from "./audit"
import { ExportDialog } from "./AuditExport"
import { inputClass, useTenantId } from "./common"

type Entry = AuditEntryList["items"][number]

const DOMAINS = ["record", "config", "audit"] as const
const SUBJECTS = ["record", "cascade_key", "entity_definition", "acl_policy", "audit_export", "audit_chain", "erasure_request", "workflow_run"] as const

interface Filters {
  domain: string
  subject_type: string
  after_seq: string
}

export function AuditLog() {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const me = useMe()
  const [filters, setFilters] = React.useState<Filters>({ domain: "", subject_type: "", after_seq: "" })
  const [selected, setSelected] = React.useState<string | null>(null)
  const [exporting, setExporting] = React.useState(false)
  const seq = /^\d+$/.test(filters.after_seq) ? Number(filters.after_seq) : undefined
  const seqBad = filters.after_seq !== "" && seq === undefined
  const q = useInfiniteQuery({
    queryKey: ["admin", "audit", tenant, filters.domain, filters.subject_type, seq ?? null],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      api.audit.listPage({
        limit: 50,
        ...(filters.domain ? { domain: filters.domain as (typeof DOMAINS)[number] } : {}),
        ...(filters.subject_type ? { subject_type: filters.subject_type as (typeof SUBJECTS)[number] } : {}),
        ...(seq !== undefined ? { after_seq: seq } : {}),
        ...(pageParam ? { page_token: pageParam } : {}),
      }),
    getNextPageParam: (last) => last.next_page_token || undefined,
  })
  const items = q.data?.pages.flatMap((p) => p.items) ?? []
  const actorIds = items.flatMap((e) => (e.actor_principal_id ? [e.actor_principal_id] : []))
  const names = usePrincipalNames(actorIds, tenant)
  const entry = items.find((e) => e.id === selected)
  // Lost access: the error shows below the filters, and the pages of other filters are dropped so going back to one shows no old rows.
  const qc = useQueryClient()
  const forbidden = q.error instanceof NavaProblem && q.error.status === 403
  React.useEffect(() => {
    if (forbidden) qc.removeQueries({ queryKey: ["admin", "audit", tenant], type: "inactive" })
  }, [forbidden, qc, tenant])

  // Only a signed-out answer replaces the page; any other failure shows below the filters, which stay mounted.
  const signedOut = isBlocking(q.error, q.data !== undefined) && q.error instanceof NavaProblem && q.error.status === 401
  if (signedOut) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin/audit")} />
  const failed = isBlocking(q.error, q.data !== undefined)

  const actor = (e: Entry) => (e.actor_principal_id ? names.nameOf(e.actor_principal_id) : e.actor_system ? t("admin.audit.system", { name: e.actor_system }) : "-")
  const set = (k: keyof Filters) => (ev: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => {
    setSelected(null)
    setFilters((f) => ({ ...f, [k]: ev.target.value }))
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold">{t("admin.audit.title")}</h1>
          <p className="text-sm text-muted-foreground">{t("admin.audit.lead")}</p>
        </div>
        <Button type="button" onClick={() => setExporting(true)}>
          {t("admin.audit.export")}
        </Button>
      </div>
      <div role="group" aria-label={t("admin.audit.filters")} className="flex flex-wrap items-end gap-3 text-sm">
        <label className="flex flex-col gap-1">
          {t("admin.audit.domain")}
          <select className={inputClass} value={filters.domain} onChange={set("domain")}>
            <option value="">{t("admin.audit.all")}</option>
            {DOMAINS.map((d) => (
              <option key={d} value={d}>
                {d}
              </option>
            ))}
          </select>
        </label>
        <label className="flex flex-col gap-1">
          {t("admin.audit.subject")}
          <select className={inputClass} value={filters.subject_type} onChange={set("subject_type")}>
            <option value="">{t("admin.audit.all")}</option>
            {SUBJECTS.map((s) => (
              <option key={s} value={s}>
                {s}
              </option>
            ))}
          </select>
        </label>
        <label className="flex flex-col gap-1">
          {t("admin.audit.afterSeq")}
          <input className={`${inputClass} w-36`} inputMode="numeric" aria-invalid={seqBad} value={filters.after_seq} onChange={set("after_seq")} />
          <span className="text-destructive">{seqBad ? t("admin.audit.seqBad") : ""}</span>
        </label>
      </div>
      {q.isPending ? (
        <div aria-busy="true" data-testid="audit-loading">
          <Spinner />
        </div>
      ) : failed && forbidden ? (
        <ForbiddenState admin tenant={me.data ? tenantLabel(me.data) : ""} />
      ) : failed ? (
        <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin/audit")} />
      ) : items.length === 0 ? (
        <StatePanel testId="audit-empty" icon={<ScrollTextIcon className="size-10" />} title={t("admin.audit.empty.title")} body={t("admin.audit.empty.body")} />
      ) : (
        <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
          <div className="min-w-0 flex-1">
            <Table aria-label={t("admin.audit.title")} data-testid="audit-table">
              <TableHeader>
                <TableRow>
                  <TableHead>{t("admin.audit.col.seq")}</TableHead>
                  <TableHead>{t("admin.audit.col.at")}</TableHead>
                  <TableHead>{t("admin.audit.col.action")}</TableHead>
                  <TableHead>{t("admin.audit.col.actor")}</TableHead>
                  <TableHead>{t("admin.audit.col.subject")}</TableHead>
                  <TableHead>{t("admin.audit.col.integrity")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((e) => (
                  <TableRow key={e.id} data-state={e.id === selected ? "selected" : undefined}>
                    <TableCell className="font-mono text-xs">
                      <button type="button" className="underline" aria-expanded={e.id === selected} aria-controls="audit-inspector" onClick={() => setSelected(e.id === selected ? null : e.id)}>
                        {e.seq !== undefined ? t("admin.audit.openSeq", { seq: e.seq }) : t("admin.audit.openUnsealed", { id: shortId(e.id) })}
                      </button>
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      <TenantDateTime value={e.occurred_at} />
                    </TableCell>
                    <TableCell className="font-mono text-xs">{`${e.domain}.${e.action}`}</TableCell>
                    <TableCell className="whitespace-normal">{actor(e)}</TableCell>
                    <TableCell className="font-mono text-xs" title={e.subject_id}>{`${e.subject_type} ${shortId(e.subject_id)}`}</TableCell>
                    <TableCell>{e.diff_redacted ? t("admin.audit.redacted") : e.seq !== undefined ? t("admin.audit.sealed") : t("admin.audit.unsealed")}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {q.hasNextPage ? (
              <Button variant="outline" className="mt-3" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
                {t("admin.loadMore")}
              </Button>
            ) : null}
          </div>
          <aside id="audit-inspector" aria-label={t("admin.audit.inspector")} data-testid="audit-inspector" className="w-full shrink-0 rounded-lg border p-4 lg:w-[360px]">
            {entry ? <Inspector entry={entry} actor={actor(entry)} /> : <p className="text-sm text-muted-foreground">{t("admin.audit.pick")}</p>}
          </aside>
        </div>
      )}
      <ExportDialog open={exporting} onOpenChange={setExporting} />
    </div>
  )
}

function Inspector({ entry, actor }: { entry: Entry; actor: string }) {
  const t = useT()
  const lines = diffLines(entry.diff)
  return (
    <div className="flex flex-col gap-3 text-sm">
      <h2 className="font-semibold">{entry.seq !== undefined ? t("admin.audit.entry", { seq: entry.seq }) : t("admin.audit.entryUnsealed")}</h2>
      <dl className="grid grid-cols-[max-content_1fr] gap-x-3 gap-y-1">
        <dt>{t("admin.audit.col.actor")}</dt>
        <dd>{actor}</dd>
        <dt>{t("admin.audit.col.at")}</dt>
        <dd>
          <TenantDateTime value={entry.occurred_at} />
        </dd>
        {entry.diff_sha256 ? (
          <>
            <dt>{t("admin.audit.hash")}</dt>
            <dd className="break-all font-mono text-xs">{entry.diff_sha256}</dd>
          </>
        ) : null}
      </dl>
      <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t("admin.audit.diff")}</h3>
      {lines.length === 0 ? (
        <p className="text-muted-foreground">{t("admin.audit.noDiff")}</p>
      ) : (
        <ul data-testid="audit-diff" className="flex flex-col gap-1.5 overflow-x-auto rounded-md border bg-muted/40 p-3 font-mono text-xs">
          {lines.map((l, i) => (
            <li key={i} className="flex flex-wrap items-center gap-1.5">
              {l.op ? <span>{`${l.op} ${l.path}`}</span> : null}
              {l.hidden ? (
                <span className="inline-flex items-center gap-1 rounded bg-muted px-1.5 py-0.5">
                  <LockIcon className="size-3" aria-hidden="true" />
                  {t("admin.audit.hidden")}
                </span>
              ) : l.value !== undefined ? (
                <span>{l.value}</span>
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {entry.diff_redacted ? (
        <p role="note" data-testid="audit-redacted" className="flex items-start gap-2 rounded-md border p-3 text-xs">
          <InfoIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <span>{t("admin.audit.redactedNote")}</span>
        </p>
      ) : null}
    </div>
  )
}
