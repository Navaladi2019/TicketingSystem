// Admin / Workflows (Stitch: List 839a32227b02497d83097b6821ec9ced, Empty, Loading, Could not load, Row menu, Switch off
// dialog, Discard draft dialog, New workflow dialog, Auditor). Runs on a WorkflowClient.
import * as React from "react"
import { Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger, Input, Skeleton, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@nava/ui"
import { CheckIcon, CircleCheckIcon, CirclePauseIcon, EllipsisIcon, HistoryIcon, ListIcon, PencilIcon, PlayIcon, PlusIcon, Trash2Icon } from "lucide-react"

import { useI18n } from "~/i18n/i18n"
import { useT, type Translate } from "~/i18n/i18n"
import { WorkflowError, type RecordType, type WorkflowClient, type WorkflowSummary } from "./client"
import { triggerName, useNarrow } from "./parts"

interface Loaded {
  rows: WorkflowSummary[]
  types: RecordType[]
  admin: boolean
  zone: string
}

type Ask = { kind: "off" | "discard"; row: WorkflowSummary } | { kind: "new" }

const field = "h-11 w-full rounded-md border border-input bg-background px-3 text-sm"

function NewWorkflow({ t, client, types, onDone, onOpen }: { t: Translate; client: WorkflowClient; types: RecordType[]; onDone(): void; onOpen(key: string): void }) {
  const [name, setName] = React.useState("")
  const [entity, setEntity] = React.useState(types[0]?.key ?? "")
  const [on, setOn] = React.useState("record.created")
  const [dateField, setDateField] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const [failed, setFailed] = React.useState<"action" | "too_many_drafts" | null>(null)
  const dates = types.find((x) => x.key === entity)?.date_fields ?? []
  const chosen = dates.some((d) => d.key === dateField) ? dateField : (dates[0]?.key ?? "")
  const ready = name.trim() !== "" && entity !== "" && (on !== "date.due" || chosen !== "")
  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!ready || busy) return
    setBusy(true)
    setFailed(null)
    client.createDraft({ name: name.trim(), entity, on, ...(on === "date.due" ? { field: chosen } : {}) }).then(
      ({ key }) => {
        onDone()
        onOpen(key)
      },
      (error: unknown) => {
        setBusy(false)
        setFailed(error instanceof WorkflowError && error.code === "too_many_drafts" ? "too_many_drafts" : "action")
      },
    )
  }
  return (
    <form onSubmit={submit} className="grid gap-3">
      <label className="grid gap-1 text-sm font-medium">
        {t("admin.wf.create.name")}
        <Input autoFocus required maxLength={120} className="h-11" value={name} onChange={(e) => setName(e.target.value)} />
      </label>
      <label className="grid gap-1 text-sm font-medium">
        {t("admin.wf.create.type")}
        <select className={field} value={entity} onChange={(e) => setEntity(e.target.value)}>
          {types.map((x) => (
            <option key={x.key} value={x.key}>
              {x.label}
            </option>
          ))}
        </select>
      </label>
      <label className="grid gap-1 text-sm font-medium">
        {t("admin.wf.create.when")}
        <select className={field} value={on} onChange={(e) => setOn(e.target.value)}>
          <option value="record.created">{t("admin.wf.create.on.created")}</option>
          <option value="record.updated">{t("admin.wf.create.on.updated")}</option>
          {dates.length > 0 ? <option value="date.due">{t("admin.wf.create.on.due")}</option> : null}
        </select>
      </label>
      {on === "date.due" && dates.length > 0 ? (
        <label className="grid gap-1 text-sm font-medium">
          {t("admin.wf.create.field")}
          <select className={field} value={chosen} onChange={(e) => setDateField(e.target.value)}>
            {dates.map((d) => (
              <option key={d.key} value={d.key}>
                {d.label}
              </option>
            ))}
          </select>
        </label>
      ) : null}
      <p className="text-xs text-muted-foreground">{t("admin.wf.create.hint")}</p>
      {failed ? (
        <p role="alert" className="text-sm text-destructive">
          {t(failed === "too_many_drafts" ? "admin.wf.refused.too_many_drafts" : "admin.wf.error.action")}
        </p>
      ) : null}
      <DialogFooter>
        <DialogClose render={<Button type="button" variant="outline" className="h-11" />}>{t("admin.wf.cancel")}</DialogClose>
        <Button type="submit" className="h-11" disabled={!ready || busy}>
          {t("admin.wf.create.submit")}
        </Button>
      </DialogFooter>
    </form>
  )
}

function Status({ t, row }: { t: Translate; row: WorkflowSummary }) {
  const pill = "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium"
  if (!row.published) return <span className={`${pill} bg-muted`}>{t("admin.wf.status.draft")}</span>
  return (
    <span className="flex flex-col items-start gap-0.5">
      <span className={`${pill} ${row.enabled ? "bg-nava-success-subtle text-nava-success" : "bg-muted"}`}>
        {row.enabled ? <CircleCheckIcon aria-hidden="true" className="size-3.5" /> : <CirclePauseIcon aria-hidden="true" className="size-3.5" />}
        {t(row.enabled ? "admin.wf.status.on" : "admin.wf.status.off")}
      </span>
      {row.has_draft ? <span className="text-xs text-muted-foreground">{t("admin.wf.status.unpublished")}</span> : null}
    </span>
  )
}

export function WorkflowsPage({ client, onOpen, published, denied }: {
  client: WorkflowClient
  onOpen(key: string): void
  published?: number | undefined
  /** Shown when the API refuses the list: the caller is no tenant admin or auditor. */
  denied?: React.ReactNode
}) {
  const t = useT()
  const { locale } = useI18n()
  const narrow = useNarrow()
  const [data, setData] = React.useState<Loaded | "error" | "denied" | null>(null)
  const [ask, setAsk] = React.useState<Ask | null>(null)
  const [failed, setFailed] = React.useState(false)
  const safe = React.useRef<HTMLButtonElement>(null)
  const [toast, setToast] = React.useState(published)
  React.useEffect(() => {
    setToast(published)
    const timer = setTimeout(() => setToast(undefined), 8000)
    return () => clearTimeout(timer)
  }, [published])
  // Aborted when the page is left, so the record types are not read on.
  const left = React.useRef<AbortController>(null)
  const load = React.useCallback(() => {
    const { signal } = left.current!
    Promise.all([client.list({ signal }), client.recordTypes({ signal }), client.whoami({ signal })]).then(
      ([rows, types, me]) => {
        if (!signal.aborted) setData({ rows, types, admin: me.admin, zone: me.time_zone })
      },
      (error: unknown) => {
        if (!signal.aborted) setData(error instanceof WorkflowError && error.status === 403 ? "denied" : "error")
      },
    )
  }, [client])
  React.useEffect(() => {
    const page = (left.current = new AbortController())
    load()
    return () => page.abort()
  }, [load])

  const act = (work: Promise<void>) => {
    setAsk(null)
    setFailed(false)
    work.then(load, () => setFailed(true))
  }
  const loaded = typeof data === "object" ? data : null
  const admin = loaded?.admin === true
  // Until S88 no row has the number, and a column of dashes would read as "nothing failed".
  const showFailed = loaded?.rows.some((r) => r.failed_runs !== null) ?? false
  // Auditors change nothing, and the builder is desktop only.
  const canBuild = admin && !narrow
  const date = (iso: string) => new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", timeZone: loaded?.zone }).format(new Date(iso))

  if (data === "denied") return <>{denied}</>

  return (
    <div className="mx-auto grid w-full max-w-5xl gap-4 p-4 md:p-8">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="grid gap-1">
          <div className="flex items-center gap-2">
            <h1 className="text-2xl font-semibold">{t("admin.wf.title")}</h1>
          </div>
          <p className="text-sm text-muted-foreground">{t("admin.wf.intro")}</p>
          {loaded && loaded.rows.length > 0 ? <p className="text-xs text-muted-foreground">{t("admin.wf.times", { zone: loaded.zone })}</p> : null}
        </div>
        {canBuild ? (
          <Button className="h-11" onClick={() => setAsk({ kind: "new" })}>
            <PlusIcon aria-hidden="true" />
            {t("admin.wf.new")}
          </Button>
        ) : null}
      </div>
      {failed ? (
        <p role="alert" className="text-sm text-destructive">
          {t("admin.wf.error.action")}
        </p>
      ) : null}
      {data === null ? (
        <div role="status" aria-label={t("admin.wf.loading")} className="grid gap-2">
          <Skeleton className="h-10 w-full" />
          {[0, 1, 2, 3, 4].map((i) => (
            <div key={i} className="grid grid-cols-[2fr_2fr_1fr_1fr_2fr] gap-6 border-b py-3">
              {[0, 1, 2, 3, 4].map((column) => (
                <Skeleton key={column} className="h-5" />
              ))}
            </div>
          ))}
        </div>
      ) : data === "error" ? (
        <div role="alert" className="grid justify-items-start gap-2 rounded-lg border bg-card p-8">
          <h2 className="font-semibold">{t("admin.wf.error.title")}</h2>
          <p className="text-sm text-muted-foreground">{t("admin.wf.error.text")}</p>
          <Button
            className="h-11"
            onClick={() => {
              setData(null)
              load()
            }}
          >
            {t("admin.wf.retry")}
          </Button>
        </div>
      ) : data.rows.length === 0 ? (
        <div className="grid gap-1 rounded-lg border bg-card p-8">
          <h2 className="font-semibold">{t("admin.wf.empty.title")}</h2>
          <p className="text-sm text-muted-foreground">{t("admin.wf.empty.text")}</p>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-lg border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("admin.wf.col.workflow")}</TableHead>
                <TableHead>{t("admin.wf.col.when")}</TableHead>
                <TableHead>{t("admin.wf.col.status")}</TableHead>
                {showFailed ? <TableHead>{t("admin.wf.col.failed")}</TableHead> : null}
                <TableHead>{t("admin.wf.col.published")}</TableHead>
                <TableHead>
                  <span className="sr-only">{t("admin.wf.col.actions")}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.rows.map((row) => (
                <TableRow key={row.key}>
                  <TableCell className="font-medium">
                    {canBuild ? (
                      <button type="button" className="min-h-11 text-left text-primary hover:underline" onClick={() => onOpen(row.key)}>
                        {row.name}
                      </button>
                    ) : (
                      row.name
                    )}
                  </TableCell>
                  <TableCell className="min-w-48 break-words whitespace-normal">{row.trigger ? triggerName(t, row.trigger, data.types) : t("admin.wf.none")}</TableCell>
                  <TableCell>
                    <Status t={t} row={row} />
                  </TableCell>
                  {showFailed ? (
                    <TableCell className={typeof row.failed_runs === "number" && row.failed_runs > 0 ? "font-semibold text-destructive" : undefined}>
                      {row.failed_runs === "capped" ? t("admin.wf.failed.capped") : row.failed_runs === null ? t("admin.wf.none") : t("admin.wf.failed.count", { n: row.failed_runs })}
                    </TableCell>
                  ) : null}
                  <TableCell>{row.published ? t("admin.wf.version", { n: row.published.version, date: date(row.published.at) }) : t("admin.wf.never")}</TableCell>
                  <TableCell className="text-right">
                    {!admin ? (
                      // An auditor has one thing to do with a workflow. The board is a later task of the story.
                      <Button variant="link" className="h-11" disabled>
                        {t("admin.wf.menu.runs")}
                      </Button>
                    ) : (
                    <DropdownMenu>
                      <DropdownMenuTrigger render={<Button variant="ghost" className="size-11" />} aria-label={t("admin.wf.menu", { name: row.name })}>
                        <EllipsisIcon aria-hidden="true" />
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" className="w-52" aria-label={t("admin.wf.menu", { name: row.name })}>
                        {canBuild ? (
                          <DropdownMenuItem onSelect={() => onOpen(row.key)}>
                            <PencilIcon aria-hidden="true" />
                            {t("admin.wf.menu.edit")}
                          </DropdownMenuItem>
                        ) : null}
                        {canBuild && row.has_draft ? (
                          <DropdownMenuItem onSelect={() => setAsk({ kind: "discard", row })}>
                            <Trash2Icon aria-hidden="true" />
                            {t("admin.wf.menu.discard")}
                          </DropdownMenuItem>
                        ) : null}
                        {/* The board and the version pages are later tasks of the story. */}
                        <DropdownMenuItem disabled>
                          <ListIcon aria-hidden="true" />
                          {t("admin.wf.menu.runs")}
                        </DropdownMenuItem>
                        <DropdownMenuItem disabled>
                          <HistoryIcon aria-hidden="true" />
                          {t("admin.wf.menu.versions")}
                        </DropdownMenuItem>
                        {row.published ? (
                          <>
                            <DropdownMenuSeparator />
                            {row.enabled ? (
                              <DropdownMenuItem onSelect={() => setAsk({ kind: "off", row })}>
                                <CirclePauseIcon aria-hidden="true" />
                                {t("admin.wf.menu.off")}
                              </DropdownMenuItem>
                            ) : (
                              <DropdownMenuItem onSelect={() => act(client.setEnabled(row.key, true))}>
                                <PlayIcon aria-hidden="true" />
                                {t("admin.wf.menu.on")}
                              </DropdownMenuItem>
                            )}
                          </>
                        ) : null}
                      </DropdownMenuContent>
                    </DropdownMenu>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      {toast !== undefined ? (
        <p role="status" className="fixed bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-lg bg-foreground px-4 py-3 text-sm text-background">
          <CheckIcon aria-hidden="true" className="size-4" />
          {t("admin.wf.published", { n: toast })}
        </p>
      ) : null}
      <Dialog open={ask !== null} onOpenChange={(open) => !open && setAsk(null)}>
        {ask ? (
          <DialogContent showCloseButton={false} className="sm:max-w-md" {...(ask.kind === "new" ? {} : { initialFocus: () => safe.current })}>
            <DialogHeader>
              <DialogTitle>{ask.kind === "new" ? t("admin.wf.new") : t(ask.kind === "off" ? "admin.wf.off.title" : "admin.wf.discard.title", { name: ask.row.name })}</DialogTitle>
              {ask.kind === "off" ? <DialogDescription>{t("admin.wf.off.text")}</DialogDescription> : null}
              {ask.kind === "discard" ? (
                <DialogDescription>
                  {ask.row.published ? t(ask.row.enabled ? "admin.wf.discard.text" : "admin.wf.discard.textOff", { version: ask.row.published.version }) : t("admin.wf.discard.textNew")}
                </DialogDescription>
              ) : null}
            </DialogHeader>
            {ask.kind === "new" ? (
              <NewWorkflow t={t} client={client} types={loaded?.types ?? []} onDone={() => setAsk(null)} onOpen={onOpen} />
            ) : (
              <DialogFooter>
                <DialogClose render={<Button ref={safe} variant="outline" className="h-11" />}>{t(ask.kind === "off" ? "admin.wf.cancel" : "admin.wf.discard.keep")}</DialogClose>
                <Button
                  variant={ask.kind === "discard" ? "destructive-solid" : "default"}
                  className="h-11"
                  onClick={() => act(ask.kind === "off" ? client.setEnabled(ask.row.key, false) : client.discardDraft(ask.row.key))}
                >
                  {t(ask.kind === "off" ? "admin.wf.menu.off" : "admin.wf.menu.discard")}
                </Button>
              </DialogFooter>
            )}
          </DialogContent>
        ) : null}
      </Dialog>
    </div>
  )
}
