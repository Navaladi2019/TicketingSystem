// The fulfiller's ticket page (S48, ADR-013 D8). Every write is a PATCH with `If-Match`; a 412 reloads the ticket and
// opens the merge dialog, or (ADR-013-E6) saves again once when no field is in conflict. The only assignee changes are "Assign to me" and "Move to one of my groups"
// (no people picker, D8). A field the API masked is absent from the response and so from the page; nothing here
// stores a draft (D3: leaving with unsaved text shows the browser's warning).
import * as React from "react"
import { Link, useBlocker } from "@tanstack/react-router"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { EDITABLE_KINDS, staffCanFill, categoryChoices, categoryFieldKeys, categoryLocked, fieldKind, isRecord, optionsOf, parseRule, requiredNames, ruleVisible, errorTarget, layoutView, schemaPointer, type JsonSchema } from "@nava/forms-core"
import { NavaProblem, VersionConflict } from "@nava/sdk"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Textarea } from "@nava/ui"
import { ChevronRightIcon } from "lucide-react"

import { useIdempotencyKey } from "~/admin/common"
import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useCapabilities, useMe } from "~/hooks/useMe"
import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT } from "~/i18n/i18n"
import { labelOfProperty } from "~/portal/SchemaForm"
import { LIVE, summaryOf } from "~/shared/raise/data"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner } from "~/states/states"
import { createRunClient } from "~/runs/client"
import { RunsCard } from "~/runs/RunsCard"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@nava/ui"
import { Conversation, commentsKey, historyKey, History } from "./Activity"
import { formatValue, PERSON_KEYS, useTenantGroups, type Formatter } from "./data"
import { GuestCodeDialog } from "./GuestCode"
import {
  blankDrawable,
  changeKeys,
  conflictsOf,
  isImmutable,
  legalNext,
  merged,
  mineOf,
  missingKeys,
  resolveTarget,
  reverse,
  same,
  useTypeModel,
  valueOf,
  type Change,
  type NavaRecord,
} from "./data"

const runPath = (runId: string) => `/admin/workflow-runs/${encodeURIComponent(runId)}`
const PEOPLE = ["assignee", "requester", "assignment_group", "state"]
const FOCUS = "focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 outline-none"
const CONTROL = `h-8 rounded-lg border border-input bg-transparent px-2 aria-invalid:border-destructive ${FOCUS}`

const idOf = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined)

type SubmitOpts = { toast?: (saved: NavaRecord) => ToastState; report?: boolean }
type Saved = { status: "ok"; record: NavaRecord } | { status: "conflict" } | { status: "denied" } | { status: "error"; error: unknown }
/** The E5 check (ADR-013-E5-3, E6-1): capabilities, then the record, both fetched anew, and what they allow. */
type Checked = { ok: true; record: NavaRecord } | { ok: false; why: "fetch"; error: unknown } | { ok: false; why: "access"; keys: string[] } | { ok: false; why: "conflict"; record: NavaRecord }

interface FieldProps {
  name: string
  schema: JsonSchema
  value: unknown
  required: boolean
  editable: boolean
  onCommit: (key: string, value: unknown, base?: unknown) => Promise<Saved>
  onDirty: (key: string, dirty: boolean) => void
  /** Told when the field leaves the page while it still holds unsaved text. */
  onDropped: (key: string, label: string) => void
  /** True when no conflict is open and no save is running or waiting. */
  quiet: boolean
  /** True while the last save of this field failed. */
  failed: boolean
  /** The field's value as it will stand once the saves already running or queued have finished. */
  baseOf: (key: string) => unknown
  /** The category lock (ADR-015 D11): the control is drawn disabled and the reason is read with it. */
  locked?: boolean
  /** Text under the field (the category's set-aside note, or the lock's reason). */
  help?: string
  /** Show the "(required)" mark: only on a type with categories, so other types draw as before. */
  mark?: boolean
  /** The server's refusal of this field (a 422 pointer), shown on it until the user types. */
  serverError?: string | undefined
  onClearError?: (key: string) => void
  /** Bumped when a held category change lands: text the record now holds is no longer unsaved. */
  savedEpoch?: number
  /** The text was put back to what the record holds: a value waiting with a category change goes with it. */
  onRevert?: (key: string) => void
}

/** One property in the Details panel: its value, or (when the caller may write it) a control that saves on blur or change. */
function Field({ name, schema, value, required, editable, onCommit, onDirty, onDropped, quiet, failed, baseOf, locked = false, help, mark = false, serverError, onClearError, savedEpoch = 0, onRevert }: FieldProps) {
  const t = useT()
  const kind = fieldKind(schema)
  const label = labelOfProperty(name, schema)
  const [draft, setDraft] = React.useState<string | undefined>(undefined)
  const [error, setError] = React.useState<string | null>(null)
  // The value on screen when typing started: the save is checked against it, not against a later refetch.
  const started = React.useRef<{ value: unknown } | null>(null)
  const draftNow = React.useRef(draft)
  draftNow.current = draft
  // The text of a save running now: typing meanwhile builds on it, and only text no newer than it is cleared when it lands.
  const inflight = React.useRef<string | null>(null)
  React.useEffect(() => onDirty(name, draft !== undefined), [draft, name, onDirty])
  // A 412 on this field's save: its text stays until the user has settled the conflict. If the save they chose then
  // failed, the text stays; if they took the other value or it saved, the text goes (unless newer text was typed).
  const awaiting = React.useRef<string | null>(null)
  const [settle, setSettle] = React.useState(0)
  React.useEffect(() => {
    if (awaiting.current === null || !quiet) return
    const text = awaiting.current
    awaiting.current = null
    if (failed) return
    if (draftNow.current === text) {
      started.current = null
      setDraft(undefined)
    } else if (shown === text) {
      // The save the user chose landed while they typed more: their own text is the base, never "theirs".
      started.current = { value }
    }
  }, [quiet, failed, settle])
  React.useEffect(() => {
    if (savedEpoch === 0 || inflight.current !== null || draftNow.current !== shown) return
    started.current = null
    setDraft(undefined)
  }, [savedEpoch])
  // Write access lost while typing (the control is gone): say so, as for a field that leaves the page.
  React.useEffect(() => {
    if (editable || draft === undefined) return
    started.current = null
    setDraft(undefined)
    onDropped(name, label)
  }, [editable, draft, name, label, onDropped])
  React.useEffect(
    () => () => {
      onDirty(name, false)
      if (draftNow.current !== undefined) onDropped(name, label)
    },
    [name, onDirty, onDropped],
  )
  const opts = optionsOf(schema)
  const shown = typeof value === "string" || typeof value === "number" ? String(value) : value === undefined || value === null ? "" : JSON.stringify(value)
  const id = `field-${name}`
  const shownError = error ?? serverError ?? null
  const invalid = shownError ? { "aria-invalid": true, "aria-describedby": `${id}-error` } : {}
  const control = (() => {
    if (locked && kind === "select" && opts) {
      return (
        <select id={id} className={CONTROL} value={shown} disabled aria-invalid={shownError ? true : undefined} aria-describedby={shownError ? `${id}-help ${id}-error` : `${id}-help`}>
          {opts.map((o) => (
            <option key={String(o.value)} value={String(o.value)}>
              {o.label}
            </option>
          ))}
        </select>
      )
    }
    if (!editable || !EDITABLE_KINDS.includes(kind)) return null
    if (kind === "boolean" && (value === undefined || value === null)) {
      // Blank is not "No": a yes/no field nobody answered offers blank, Yes and No (E5-2).
      return (
        <select id={id} className={CONTROL} value="" onChange={(e) => (e.target.value === "" ? undefined : onCommit(name, e.target.value === "yes"))}>
          <option value="" />
          <option value="yes">{t("portal.request.yes")}</option>
          <option value="no">{t("portal.request.no")}</option>
        </select>
      )
    }
    if (kind === "boolean") {
      return <input id={id} type="checkbox" className={`size-4 ${FOCUS}`} checked={value === true} onChange={(e) => onCommit(name, e.target.checked)} />
    }
    if (kind === "select" && opts) {
      return (
        <select id={id} className={CONTROL} value={shown} {...invalid} {...(help ? { "aria-describedby": shownError ? `${id}-help ${id}-error` : `${id}-help` } : {})} onChange={(e) => onCommit(name, opts.find((o) => String(o.value) === e.target.value)?.value ?? e.target.value)}>
          {value === undefined || value === null ? <option value="" /> : null}
          {opts.map((o) => (
            <option key={String(o.value)} value={String(o.value)}>
              {o.label}
            </option>
          ))}
        </select>
      )
    }
    // The text stays in the field until the save has landed: a failed save loses nothing and can be tried again.
    // After a 412 it stays until the conflict is settled (see the effect below).
    const save = (text: string, v: unknown, base: unknown) => {
      inflight.current = text
      void onCommit(name, v, base).then((res) => {
        if (inflight.current === text) inflight.current = null
        const newer = draftNow.current !== text
        if (res.status === "error") {
          started.current = { value: base }
        } else if (res.status === "denied") {
          started.current = { value: base }
        } else if (res.status === "conflict") {
          // Newer text is checked against what this save was checked against, so a colleague's value asks again.
          started.current = { value: base }
          awaiting.current = text
          setSettle((n) => n + 1)
        } else if (newer) {
          started.current = { value: v }
        } else {
          started.current = null
          setDraft(undefined)
        }
      })
    }
    const commit = () => {
      if (draft === undefined || inflight.current === draft) return
      const text = draft
      const base = started.current ? started.current.value : value
      if (text === shown) {
        onRevert?.(name)
        started.current = null
        return setDraft(undefined)
      }
      if (text === "") {
        if (required) return setError(t("workspace.ticket.field.required"))
        return save(text, null, base)
      }
      // Blank text is not a number: `Number(" ")` is 0.
      const n = kind === "integer" || kind === "number" ? (text.trim() === "" ? NaN : Number(text)) : undefined
      if (n !== undefined && (!Number.isFinite(n) || (kind === "integer" && !Number.isInteger(n)))) return setError(t("workspace.ticket.field.number"))
      setError(null)
      save(text, n ?? text, base)
    }
    const common = {
      id,
      value: draft ?? shown,
      "aria-invalid": shownError ? true : undefined,
      "aria-describedby": shownError ? `${id}-error` : undefined,
      onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
        if (!started.current || inflight.current !== null) started.current = { value: baseOf(name) }
        setDraft(e.target.value)
        setError(null)
        onClearError?.(name)
      },
      onBlur: commit,
    }
    return kind === "textarea" ? <Textarea {...common} /> : <input {...common} type={kind === "date" ? "date" : kind === "email" ? "email" : "text"} inputMode={kind === "integer" ? "numeric" : undefined} className={CONTROL} />
  })()
  return (
    <div className="flex flex-col gap-1 py-2" data-testid={`field-${name}`}>
      <label htmlFor={control ? id : undefined} className="text-sm text-muted-foreground">
        {label}
        {required && mark ? <span className="ml-1">({t("form.requiredMark")})</span> : null}
      </label>
      {control ?? (
        <p className="whitespace-pre-wrap break-words">
          {typeof value === "boolean" ? (value ? t("portal.request.yes") : t("portal.request.no")) : fieldKind(schema) === "date-time" && typeof value === "string" ? <TenantDateTime value={value} /> : (opts?.find((o) => o.value === value)?.label ?? shown)}
        </p>
      )}
      {help ? (
        <p id={`${id}-help`} className="text-sm text-muted-foreground" data-testid={`${name}-help`}>
          {help}
        </p>
      ) : null}
      {shownError ? (
        <p id={`${id}-error`} role="alert" className="text-sm text-destructive">
          {shownError}
        </p>
      ) : null}
    </div>
  )
}

function ConflictDialog({ change, current, schema, fmt, onDone, onCancel }: { change: Change; current: NavaRecord; schema: JsonSchema | undefined; fmt: Formatter; onDone: (c: Change | undefined) => void; onCancel: () => void }) {
  const t = useT()
  const conflicts = conflictsOf(change, current)
  const [choices, setChoices] = React.useState<Record<string, "mine" | "theirs">>({})
  const props = isRecord(schema?.properties) ? schema.properties : {}
  const label = (k: string) => (k === "state" ? t("workspace.queue.col.state") : labelOfProperty(k, (props[k] as JsonSchema | undefined) ?? {}))
  const text = (k: string, v: unknown) => formatValue(fmt, k, v)
  const ready = conflicts.every((k) => choices[k] !== undefined)
  return (
    <Dialog open onOpenChange={(o) => (o ? undefined : onCancel())}>
      <DialogContent data-testid="conflict-dialog" className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("workspace.ticket.conflict.title")}</DialogTitle>
          <DialogDescription>
            <span className="mb-1 block font-medium tabular-nums">{t("workspace.ticket.conflict.version", { version: current.version })}</span>
            {conflicts.length > 0 ? t("workspace.ticket.conflict.body") : t("workspace.ticket.conflict.noOverlap")}
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-3">
          {conflicts.map((k) => (
            <fieldset key={k} className="flex flex-col gap-1 rounded-lg border bg-card p-2">
              <legend className="px-1 text-sm font-medium">{label(k)}</legend>
              {(["theirs", "mine"] as const).map((c) => (
                <label key={c} className="flex items-center gap-2 text-sm">
                  <input type="radio" name={`conflict-${k}`} checked={choices[k] === c} onChange={() => setChoices((p) => ({ ...p, [k]: c }))} />
                  {c === "theirs" ? t("workspace.ticket.conflict.theirs", { value: text(k, valueOf(current, k)) }) : t("workspace.ticket.conflict.mine", { value: text(k, k === "state" ? change.state : change.patch[k]) })}
                </label>
              ))}
            </fieldset>
          ))}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onCancel}>
            {t("workspace.ticket.conflict.discard")}
          </Button>
          <Button disabled={!ready} onClick={() => onDone(merged(change, current, choices))}>
            {t("workspace.ticket.conflict.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

interface ToastState {
  text: string
  undo?: Change
}

interface Held {
  value: unknown
  /** The category the user started from: every save of the waiting change is checked against it, not a later refetch. */
  base: unknown
  values: Record<string, unknown>
}

/** One ticket. Refetches on focus and every 30 s; unsaved edits and an unsent reply keep the browser's leave warning. */
export function Ticket({ type, id }: { type: string; id: string }) {
  const t = useT()
  const api = useApi()
  const runClient = React.useMemo(() => createRunClient(api), [api])
  const qc = useQueryClient()
  const me = useMe()
  const tenantId = me.data?.tenant_id
  const model = useTypeModel(type)
  const { zone } = useDisplayTimeZone()
  const caps = useCapabilities(tenantId).types.find((x) => x.key === type)?.caps
  const recordKey = React.useMemo(() => ["ticket", tenantId, type, id] as const, [tenantId, type, id])
  const record = useQuery({ queryKey: recordKey, enabled: tenantId !== undefined, queryFn: () => api.records.get(type, id), ...LIVE })

  const [banner, setBanner] = React.useState<string | null>(null)
  const [toast, setToast] = React.useState<ToastState | null>(null)
  const [conflict, setConflict] = React.useState<{ change: Change; current: NavaRecord } | null>(null)
  const [announce, setAnnounce] = React.useState("")
  const [saving, setSaving] = React.useState(false)
  const [inflightCount, setInflight] = React.useState(0)
  const busy = React.useRef(false)
  const latest = React.useRef<NavaRecord | undefined>(undefined)
  latest.current = record.data?.record

  // Unsaved text anywhere on the page: the browser's own warning on leave or reload.
  const dirty = React.useRef(new Set<string>())
  const [dirtyCount, setDirtyCount] = React.useState(0)
  const setDirty = React.useCallback((key: string, on: boolean) => {
    if (on === dirty.current.has(key)) return
    if (on) dirty.current.add(key)
    else dirty.current.delete(key)
    setDirtyCount(dirty.current.size)
  }, [])
  const composerDirty = React.useCallback((on: boolean) => setDirty("composer", on), [setDirty])
  const [notice, setNotice] = React.useState<string | null>(null)
  // A category change the server refused because the new category's fields are missing (ADR-015 D4): the page stays
  // on that category, draws its fields and sends it together with what the user fills in.
  const [held, setHeldState] = React.useState<Held | null>(null)
  const heldNow = React.useRef<Held | null>(null)
  const setHeld = (h: Held | null) => {
    heldNow.current = h
    setHeldState(h)
  }
  const [fieldErrors, setFieldErrors] = React.useState<Record<string, string>>({})
  const clearFieldError = (key: string) => setFieldErrors(({ [key]: _gone, ...rest }) => rest)
  const [savedEpoch, setSavedEpoch] = React.useState(0)
  // Fields the user's own choice takes away: their unsaved text goes without the "no longer available" notice.
  const withdrawn = React.useRef(new Set<string>())
  const dropped = React.useCallback(
    (key: string, label: string) => {
      if (withdrawn.current.delete(key)) return
      setNotice(t("workspace.ticket.fieldGone", { field: label }))
    },
    [t],
  )
  React.useEffect(() => {
    if (!toast) return
    const h = window.setTimeout(() => setToast(null), 10_000)
    return () => window.clearTimeout(h)
  }, [toast])

  // Which ticket the code dialog was opened on: going to another ticket closes it, code and all.
  const [codeFor, setCodeFor] = React.useState<string | null>(null)
  const codeButton = React.useRef<HTMLButtonElement>(null)
  const closeCode = (reread: boolean) => {
    setCodeFor(null)
    // After the dialog has let go of focus.
    window.setTimeout(() => codeButton.current?.focus(), 0)
    if (!reread) return
    void qc.invalidateQueries({ queryKey: recordKey })
    void qc.invalidateQueries({ queryKey: ["capabilities", tenantId, type] })
  }
  const [resolveOpen, setResolveOpen] = React.useState(false)
  const [resolveText, setResolveText] = React.useState("")
  const [replySent, setReplySent] = React.useState(false)
  const [resolveError, setResolveError] = React.useState<string | null>(null)
  const replyKey = useIdempotencyKey()
  React.useEffect(() => setDirty("resolve", resolveOpen && resolveText.trim() !== ""), [resolveOpen, resolveText, setDirty])

  const r = record.data?.record
  const schema = model.data?.schema
  const states = model.data?.states
  // Only the person fields, and only UUID-shaped values, are looked up: edited text never goes into a /principals URL.
  const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
  const conflictIds = conflict ? PERSON_KEYS.flatMap((k) => [conflict.change.patch[k], conflict.change.base[k], conflict.current.data[k]]) : []
  const names = usePrincipalNames(
    [idOf(r?.data.requester), idOf(r?.data.assignee), ...conflictIds.map(idOf).filter((x) => x === undefined || UUID.test(x))].filter((x): x is string => x !== undefined),
    tenantId ?? "",
  )
  const tenantGroups = useTenantGroups(me.data, tenantId ?? "")
  const fmt: Formatter = { schema, t, nameOf: names.nameOf, groups: tenantGroups.groups }

  /** The one write path: PATCH with the version on screen. A 412 runs the E5 check and saves again once if no field is in conflict (E6); else it opens the merge dialog. */
  // Saves run one at a time, in the order made: a second edit waits for the first instead of being refused.
  const chain = React.useRef<Promise<unknown>>(Promise.resolve())
  // Fields whose save failed: the error stays until each of them saves, so a later save never hides it.
  const failed = React.useRef(new Set<string>())
  const fail = (keys: string[], text: string) => {
    for (const k of keys) failed.current.add(k)
    setBanner(text)
  }
  // Discarding a change ends its earlier failure: the field no longer holds anything to retry.
  const forgetFailed = (c: Change) => {
    clearFailed(c)
    for (const k of [...Object.keys(c.patch), ...(c.state !== undefined ? ["state"] : [])]) failed.current.delete(k)
    if (failed.current.size === 0) setBanner(null)
  }
  const openConflict = React.useRef(false)
  const deferred = React.useRef<Array<{ change: Change; o: SubmitOpts }>>([])
  const showConflict = (c: { change: Change; current: NavaRecord } | null) => {
    openConflict.current = c !== null
    if (c) clearFailed(c.change)
    setConflict(c)
    if (c === null) {
      const next = deferred.current
      deferred.current = []
      for (const d of next) void submit(d.change, d.o)
    }
  }
  // Values of saves still waiting or running: an edit made meanwhile builds on them, so the user's own earlier save is no conflict.
  const pending = React.useRef({ count: 0, values: {} as Record<string, unknown> })
  const baseOf = (key: string): unknown => (pending.current.count > 0 && key in pending.current.values ? pending.current.values[key] : latest.current ? valueOf(latest.current, key) : undefined)
  // Anything not yet safe on the server: unsaved text, a save running or waiting, an open conflict.
  // A ticket that cannot be shown (404, 403) has no page to hold: its drafts are gone with it.
  const unavailable = React.useRef(false)
  const unsaved = () => !unavailable.current && (dirty.current.size > 0 || pending.current.count > 0 || openConflict.current)
  const unsavedNow = React.useRef(unsaved)
  unsavedNow.current = unsaved
  const isUnsaved = React.useCallback(() => unsavedNow.current(), [])
  const blocker = useBlocker({ shouldBlockFn: isUnsaved, enableBeforeUnload: false, withResolver: true })
  // Reload or closing the tab: the browser's own warning, asked at the moment it happens.
  React.useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (!isUnsaved()) return
      e.preventDefault()
      e.returnValue = ""
    }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [isUnsaved])
  const blocked = blocker.status === "blocked"
  // A leave waits while a save runs; once nothing is unsaved it goes ahead, else the user is asked.
  const settled = !unsaved()
  React.useEffect(() => {
    if (blocker.status === "blocked" && settled) blocker.proceed()
  })
  // Never together with the conflict dialog: one Escape would close both and discard the edit. A leave waits for the conflict.
  React.useEffect(() => {
    if (blocker.status === "blocked" && conflict) blocker.reset()
  })
  // Shown only if it stays: the moment a save lands, the field text has not been cleared yet.
  const wantLeave = blocked && !settled && pending.current.count === 0 && conflict === null
  const [askLeave, setAskLeave] = React.useState(false)
  React.useEffect(() => {
    if (!wantLeave) return setAskLeave(false)
    const h = window.setTimeout(() => setAskLeave(true), 60)
    return () => window.clearTimeout(h)
  }, [wantLeave])
  // A field kept for its unsaved text may have been masked: ask for the capabilities again, not after their minute.
  React.useEffect(() => {
    if (!record.data) return
    // (also a field still in the record: its write access may be gone)
    for (const k of dirty.current) if (k !== "composer" && k !== "resolve") void qc.invalidateQueries({ queryKey: ["capabilities", tenantId, type] })
  }, [record.data, qc, tenantId, type])
  React.useEffect(() => {
    if (!notice) return
    const h = window.setTimeout(() => setNotice(null), 15_000)
    return () => window.clearTimeout(h)
  }, [notice])

  function submit(change: Change, o: SubmitOpts = {}): Promise<Saved> {
    const p = pending.current
    const base = { ...change.base }
    if (p.count > 0) for (const k of Object.keys(base)) if (k in p.values) base[k] = p.values[k]
    const queued: Change = { ...change, base }
    p.count++
    setInflight(p.count)
    Object.assign(p.values, change.patch, change.state !== undefined ? { state: change.state } : {})
    const run = chain.current.then(() => send(queued, o))
    chain.current = run
      .catch(() => undefined)
      .then(() => {
        if (--p.count === 0) {
          p.values = {}
          failedBase.current = {} // a failed save's base never outlives the edits queued behind it
        }
        setInflight(p.count)
      })
    return run
  }
  /**
   * A 422 on a type with categories (ADR-015 D11): each pointer's message goes on its field. True when every error has a
   * field to show it; the rest are summed up by the banner, without their names.
   */
  function refusedOnFields(e: unknown, change: Change): boolean {
    const categories = model.data?.categories
    const at = latest.current
    if (!categories || !at || !(e instanceof NavaProblem) || e.status !== 422 || !e.fields?.length) return false
    const sel = categories.field
    const props = isRecord(model.data?.schema.properties) ? model.data.schema.properties : {}
    const immutable = e.fields.some((f) => f.rule === "immutable")
    const attempted = sel in change.patch && !immutable ? { ...at.data, ...change.patch } : at.data
    const drawn = new Set(
      Object.keys(props).filter((k) => {
        const p = (props[k] as JsonSchema) ?? {}
        const rule = parseRule(p)
        const shown = !rule || ruleVisible(rule, attempted[rule.when.field])
        return shown && !PEOPLE.includes(k) && caps?.readable.includes(k) === true && (k in at.data || (caps.writable.includes(k) && blankDrawable(p, attempted)))
      }),
    )
    // ADR-015 D5: the server may bring a set-aside value back, so the change is always sent. A `required` refusal on a
    // field this person can't fill here (its kind, or they may not read or write it) drops the whole change: the
    // selector goes back to the saved category.
    const stuck =
      sel in change.patch
        ? e.fields
            .filter((f) => f.rule === "required")
            .map((f) => schemaPointer(f.pointer).split("/")[1] ?? "")
            .filter((k) => categoryFieldKeys(model.data?.schema ?? {}, categories).has(k))
            .filter((k) => !staffCanFill((props[k] as JsonSchema) ?? {}) || caps?.readable.includes(k) !== true || !caps.writable.includes(k))
        : []
    if (stuck.length > 0) {
      dropHeld()
      const named = stuck.find((k) => caps?.readable.includes(k) === true)
      const saved = at.data[sel]
      const values = {
        category: String(change.patch[sel]),
        hasSaved: saved === undefined || saved === null || saved === "" ? "no" : "yes",
        saved: String(saved ?? ""),
        ...(named ? { field: labelOf(named) } : {}),
      }
      setFieldErrors({ [sel]: t(named ? "workspace.ticket.category.cantSwitch" : "workspace.ticket.category.cantSwitchHidden", values) })
      clearFailed(change)
      return true
    }
    const errors: Record<string, string> = {}
    let all = true
    for (const f of e.fields) {
      const target = errorTarget(f.pointer, drawn)
      if (target.kind === "summary") all = false
      else errors[target.key] = t(f.rule === "required" ? "form.required" : f.rule === "immutable" && target.key === sel ? "workspace.ticket.category.locked" : "form.invalid")
    }
    // A refusal of another field leaves the waiting change's errors on its fields.
    const keepOthers = heldNow.current !== null && !(sel in change.patch)
    setFieldErrors((prev) => (keepOthers ? { ...prev, ...errors } : errors))
    const newFields = categoryFieldKeys(model.data?.schema ?? {}, categories)
    if (sel in change.patch && Object.keys(errors).some((k) => newFields.has(k))) {
      const { [sel]: value, ...values } = change.patch
      const before = heldNow.current
      setHeld({ value, base: change.base[sel], values: before && before.value === value ? before.values : values })
    }
    return all
  }
  // Values a failed save was checked against: a save queued behind it still starts from the value the server holds.
  const failedBase = React.useRef<Record<string, { tried: unknown; base: unknown }>>({})
  const rememberFailed = (c: Change) => {
    for (const k of changeKeys(c)) failedBase.current[k] = { tried: mineOf(c, k), base: c.base[k] }
  }
  const clearFailed = (c: Change) => {
    for (const k of changeKeys(c)) delete failedBase.current[k]
  }
  const labelOf = (k: string) => (k === "state" ? t("workspace.queue.col.state") : labelOfProperty(k, ((isRecord(schema?.properties) ? schema.properties : {})[k] as JsonSchema | undefined) ?? {}))
  /** E5-3/E6-1: fetch capabilities, then the record, as new requests; decide access first, then conflict. */
  async function recheck(change: Change): Promise<Checked> {
    let capsNow: Awaited<ReturnType<typeof api.entityTypes.capabilities>>
    let fresh: Awaited<ReturnType<typeof api.records.get>>
    try {
      capsNow = await api.entityTypes.capabilities(type)
      fresh = await api.records.get(type, id)
    } catch (error) {
      return { ok: false, why: "fetch", error }
    }
    qc.setQueryData(["capabilities", tenantId, type], capsNow)
    latest.current = fresh.record
    qc.setQueryData(recordKey, fresh)
    const may = new Set(capsNow.ops.includes("write") ? capsNow.writable.filter((k) => capsNow.readable.includes(k)) : [])
    const lost = missingKeys(change, fresh.record).filter((k) => !may.has(k))
    if (lost.length > 0) return { ok: false, why: "access", keys: lost }
    if (conflictsOf(change, fresh.record).length > 0) return { ok: false, why: "conflict", record: fresh.record }
    return { ok: true, record: fresh.record }
  }
  /** E6-3: a failed check saves nothing. The first that applies: a fetch failed, access lost, a conflict. */
  function refuse(c: Exclude<Checked, { ok: true }>, change: Change, o: SubmitOpts): Saved {
    const keys = changeKeys(change)
    if (c.why === "conflict") {
      showConflict({ change, current: c.record })
      return { status: "conflict" }
    }
    if (c.why === "access") {
      for (const k of keys) failed.current.delete(k)
      clearFailed(change)
      if (failed.current.size === 0) setBanner(null)
      setNotice(t("workspace.ticket.fieldGone", { field: c.keys.map(labelOf).join(", ") }))
      return { status: "denied" }
    }
    if (o.report !== false) fail(keys, t("workspace.ticket.saveFailed"))
    rememberFailed(change)
    return { status: "error", error: c.error }
  }
  async function send(change0: Change, o: SubmitOpts): Promise<Saved> {
    if (!latest.current) return { status: "error", error: new Error("not loaded") }
    if (openConflict.current) {
      deferred.current.push({ change: change0, o })
      return { status: "conflict" }
    }
    const keys = changeKeys(change0)
    // Only a change that builds on the value a failed save tried to write goes back to that save's base; a base the user chose since (Keep mine) stands.
    const rebased = Object.fromEntries(Object.entries(failedBase.current).filter(([k, f]) => k in change0.base && same(change0.base[k], f.tried)).map(([k, f]) => [k, f.base]))
    const change: Change = { ...change0, base: { ...change0.base, ...rebased } }
    busy.current = true
    setSaving(true)
    const patch = (version: number) => api.records.update(type, id, change.patch, { version, ...(change.state !== undefined ? { state: change.state } : {}) })
    const landed = (saved: NavaRecord): Saved => {
      latest.current = saved
      const sel = model.data?.categories?.field
      // Only a save that carries the category ends a waiting category change; another field's save leaves it.
      const waiting = heldNow.current
      const ends = waiting !== null && sel !== undefined && sel in change.patch
      if (ends) {
        for (const k of Object.keys(waiting.values)) failed.current.delete(k)
        setHeld(null)
        setSavedEpoch((n) => n + 1)
      }
      for (const k of keys) {
        failed.current.delete(k)
        delete failedBase.current[k]
      }
      const stillWaiting = new Set(waiting && !ends && sel ? [sel, ...Object.keys(waiting.values)] : [])
      setFieldErrors((prev) => (waiting && !ends ? Object.fromEntries(Object.entries(prev).filter(([k]) => !keys.includes(k))) : {}))
      if ([...failed.current].every((k) => stillWaiting.has(k))) setBanner(null)
      qc.setQueryData(recordKey, { record: saved, version: saved.version })
      void qc.invalidateQueries({ queryKey: historyKey(tenantId ?? "", type, id) })
      // The ticket may have moved between the queue's lists (My groups, No group): both are read again.
      void qc.invalidateQueries({ queryKey: ["workspace-queue", tenantId ?? ""] })
      // Undo of a category change sends the category alone: the server brings the old category's values back.
      const undoOf: Change = sel && sel in change.patch ? { ...change, patch: { [sel]: change.patch[sel] }, base: { [sel]: change.base[sel] } } : change
      setToast(o.toast ? o.toast(saved) : change.undoable ? { text: t("workspace.ticket.saved"), undo: reverse(undoOf, saved) } : { text: t("workspace.ticket.saved") })
      return { status: "ok", record: saved }
    }
    const broke = (e: unknown): Saved => {
      rememberFailed(change)
      if (refusedOnFields(e, change)) {
        // A change the page dropped (above) holds nothing to retry.
        if (failedBase.current[keys[0] ?? ""] !== undefined) for (const k of keys) failed.current.add(k)
        return { status: "error", error: e }
      }
      if (o.report !== false) fail(keys, e instanceof NavaProblem && e.status === 403 ? t("workspace.ticket.saveForbidden") : t("workspace.ticket.saveFailed"))
      return { status: "error", error: e }
    }
    try {
      let at = latest.current
      if (missingKeys(change, at).length > 0) {
        // A field missing from the record may be blank or masked: ask the server before saving into it (E5-3, E5-4).
        const c = await recheck(change)
        if (!c.ok) return refuse(c, change, o)
        at = c.record
      } else if (conflictsOf(change, at).length > 0) {
        // Someone else changed a field since this edit began (a refetch brought it in): ask, never overwrite.
        showConflict({ change, current: at })
        return { status: "conflict" }
      }
      try {
        return landed(await patch(at.version))
      } catch (e) {
        if (!(e instanceof VersionConflict)) return broke(e)
      }
      // A 412 (E6-1): run the check again. Passed: save again once, with the fetched version and a new Idempotency-Key.
      const again = await recheck(change)
      if (!again.ok) return refuse(again, change, o)
      try {
        return landed(await patch(again.record.version))
      } catch (e) {
        if (!(e instanceof VersionConflict)) return broke(e)
      }
      // A second 412 (E6-4): check once more, never save a third time without the user.
      const last = await recheck(change)
      if (!last.ok) return refuse(last, change, o)
      showConflict({ change, current: last.record })
      return { status: "conflict" }
    } finally {
      busy.current = false
      setSaving(false)
    }
  }

  // Announce category fields that appear or go (polite live region); computed before the early returns (hook order).
  const catSchema = model.data?.schema
  const catProps = isRecord(catSchema?.properties) ? catSchema.properties : {}
  const catKeys = categoryFieldKeys(catSchema ?? {}, model.data?.categories)
  const onScreen = r && catKeys.size > 0 && model.data?.categories ? { ...r.data, ...(held ? { [model.data.categories.field]: held.value } : {}) } : undefined
  const shownCat = onScreen
    ? Object.keys(catProps)
        .filter((k) => {
          const rule = parseRule((catProps[k] as JsonSchema) ?? {})
          return catKeys.has(k) && caps?.readable.includes(k) === true && (!rule || ruleVisible(rule, onScreen[rule.when.field]))
        })
        .map((k) => labelOfProperty(k, (catProps[k] as JsonSchema) ?? {}))
    : []
  const shownSig = shownCat.join("\u0000")
  const prevCat = React.useRef<string[] | null>(null)
  const loaded = r !== undefined && caps !== undefined && model.data !== undefined
  React.useEffect(() => {
    if (!loaded) return
    const now = shownSig === "" ? [] : shownSig.split("\u0000")
    const before = prevCat.current
    prevCat.current = now
    if (before === null) return
    const added = now.filter((n) => !before.includes(n))
    const gone = before.filter((n) => !now.includes(n))
    setAnnounce([added.length ? t("form.category.shown", { fields: added.join(", ") }) : "", gone.length ? t("form.category.hidden", { fields: gone.join(", ") }) : ""].filter(Boolean).join(" "))
  }, [shownSig, loaded, t])

  unavailable.current = record.isPending || !tenantId || model.isPending || !r ? !!record.error && isBlocking(record.error, false) : isBlocking(record.error, true)
  if (record.isPending || !tenantId || model.isPending || !r) {
    if (record.error && isBlocking(record.error, false)) return <ApiErrorState error={record.error} onRetry={() => void record.refetch()} onSignIn={() => void signIn("/workspace")} />
    return <Spinner />
  }
  if (isBlocking(record.error, true)) return <ApiErrorState error={record.error} onRetry={() => void record.refetch()} onSignIn={() => void signIn("/workspace")} />

  // No conflict open and no save running or waiting: a field that met a 412 can now settle.
  const quiet = conflict === null && inflightCount === 0 && deferred.current.length === 0
  const canWrite = caps?.ops.includes("write") === true
  const canInternal = caps?.ops.includes("internal") === true
  const writable = new Set(canWrite ? (caps?.writable ?? []) : [])
  const readable = new Set(caps?.readable ?? [])
  const meId = me.data?.user_id ?? ""
  const stateModel = states ?? { states: [], transitions: [] }
  const stateKnown = r.state !== "" // a masked state reads "": no state of the model
  const next = legalNext(stateModel, r.state)
  const target = canWrite && writable.has("state") ? resolveTarget(stateModel, r.state) : undefined
  const props = isRecord(schema?.properties) ? schema.properties : {}
  const categories = model.data?.categories
  const selectorKey = categories?.field
  const savedCategory = selectorKey ? r.data[selectorKey] : undefined
  // What the page follows: the saved values, or the category waiting for its fields.
  const data: Record<string, unknown> = held && selectorKey ? { ...r.data, [selectorKey]: held.value } : r.data
  const required = new Set(requiredNames(schema ?? {}, categories, selectorKey ? data[selectorKey] : undefined))
  const categoryKeys = categoryFieldKeys(schema ?? {}, categories)
  const locked = categories ? categoryLocked(model.data?.base ?? {}, categories, savedCategory) : false
  // The selector: retired categories are offered only as the saved value; the label of the saved one says it is retired.
  const selectorSchema = (k: string, p: JsonSchema): JsonSchema => {
    if (!categories || k !== selectorKey) return p
    const choices = categoryChoices(optionsOf(p) ?? [], categories, savedCategory)
    const { enum: _enum, ...rest } = p
    return { ...rest, oneOf: choices.map((o) => ({ const: o.value, title: categories.items[String(o.value)]?.retired ? `${o.label} (${t("workspace.ticket.category.retired")})` : o.label })) }
  }
  const ruleShown = (k: string) => {
    const rule = parseRule((props[k] as JsonSchema) ?? {})
    return !rule || ruleVisible(rule, data[rule.when.field])
  }
  const title = summaryOf(schema, r.data) || r.number
  const assignee = idOf(r.data.assignee)
  const requester = idOf(r.data.requester)
  const groups = tenantGroups.groups
  const currentGroup = r.assignment_group?.id ?? idOf(r.data.assignment_group)
  // A field with unsaved text stays while the caller may still read it, so its save reaches the conflict check (ADR-013 D5).
  // Once it is unreadable it goes, and its stored value is never shown.
  const keep = (k: string) => dirty.current.has(k) && readable.has(k)
  // A blank field (absent from the record) is drawn when the caller may read and write it (ADR-013-E5-1).
  const blankOk = (k: string) => canWrite && readable.has(k) && writable.has(k) && !(k in r.data) && blankDrawable((props[k] as JsonSchema) ?? {}, data)
  const shownKeys = Object.keys(props).filter((k) => (k in r.data || keep(k) || blankOk(k)) && !PEOPLE.includes(k) && (!categories || ruleShown(k)))
  // No layout: category fields come after the shared ones.
  const fieldKeys = [...shownKeys.filter((k) => !categoryKeys.has(k)), ...shownKeys.filter((k) => categoryKeys.has(k))]
  const extraKeys = Object.keys(r.data).filter((k) => !(k in props) && !PEOPLE.includes(k))
  // ADR-014: with a layout the details follow it (pinned bar, sections, Other); the keys are those the caller may read and the rules show (L4).
  const layout = model.data?.layout ?? null
  const view = layout ? layoutView(schema ?? {}, layout, (k) => fieldKeys.includes(k)) : null

  /** The category field's value: the one waiting for its fields, else the saved one. */
  const valueFor = (k: string) => {
    if (!held) return r.data[k]
    if (k === selectorKey) return held.value
    const kind = fieldKind((props[k] as JsonSchema) ?? {})
    return k in held.values && (kind === "select" || kind === "boolean") ? held.values[k] : r.data[k]
  }
  const drawField = (k: string) => (
    <Field key={k} name={k} schema={selectorSchema(k, (props[k] as JsonSchema) ?? {})} value={valueFor(k)} required={required.has(k)} serverError={fieldErrors[k]} onClearError={clearFieldError} savedEpoch={savedEpoch} editable={writable.has(k) && !(k === selectorKey && locked)} locked={k === selectorKey && locked} mark={categories !== undefined} {...(k === selectorKey ? { help: locked ? t("workspace.ticket.category.locked") : writable.has(k) ? t("workspace.ticket.category.setAside") : "" } : {})} onCommit={edit} onDirty={setDirty} onDropped={dropped} quiet={quiet} failed={failed.current.has(k)} baseOf={baseOf} onRevert={revert} />
  )
  /** Drops the whole waiting category change, with its errors and what was typed for its fields. */
  const dropHeld = () => {
    const waiting = heldNow.current
    if (!waiting || !selectorKey) return
    for (const k of categoryKeys) if (!(k in r.data)) withdrawn.current.add(k)
    for (const k of [selectorKey, ...Object.keys(waiting.values), ...categoryKeys]) failed.current.delete(k)
    clearFailed({ patch: { [selectorKey]: waiting.value, ...waiting.values }, base: {}, undoable: false })
    if (failed.current.size === 0) setBanner(null)
    setFieldErrors({})
    setHeld(null)
  }
  /** A waiting value the user took back (cleared, never saved) is not sent with the category. */
  const revert = (key: string) => {
    const waiting = heldNow.current
    if (!waiting || !(key in waiting.values)) return
    const { [key]: _gone, ...values } = waiting.values
    setHeld({ ...waiting, values })
    failed.current.delete(key)
    delete failedBase.current[key]
    clearFieldError(key)
  }
  const edit = (key: string, value: unknown, base: unknown = valueOf(r, key)): Promise<Saved> => {
    clearFieldError(key)
    const waiting = heldNow.current
    if (waiting && selectorKey && key === selectorKey) {
      // Another choice drops the refused one, with what was typed for it. Choosing the saved category sends nothing.
      dropHeld()
      if (value === savedCategory) return Promise.resolve({ status: "ok", record: r })
    }
    if (waiting && selectorKey && key !== selectorKey && categoryKeys.has(key)) {
      const values = { ...waiting.values, [key]: value }
      setHeld({ ...waiting, values })
      const bases = Object.fromEntries(Object.keys(values).map((k) => [k, k === key ? base : valueOf(r, k)]))
      return submit({ patch: { [selectorKey]: waiting.value, ...values }, base: { [selectorKey]: waiting.base, ...bases }, undoable: !isImmutable(schema, selectorKey) })
    }
    return submit({ patch: { [key]: value }, base: { [key]: base }, undoable: !isImmutable(schema, key) })
  }
  const changeState = (to: string) => void submit({ patch: {}, state: to, base: { state: r.state }, undoable: !isImmutable(schema, "state") })
  const assignToMe = () => void edit("assignee", meId)

  const closeResolve = () => {
    setResolveOpen(false)
    setResolveText("")
    setReplySent(false)
    setResolveError(null)
    replyKey.renew()
  }
  const confirmResolve = async () => {
    if (busy.current || resolveText.trim() === "") return
    if (!target) {
      // The ticket was resolved (or can no longer be) while the dialog was open: say so, send nothing.
      closeResolve()
      setNotice(t("workspace.ticket.resolve.gone"))
      return
    }
    setResolveError(null)
    if (!replySent) {
      busy.current = true
      setSaving(true)
      try {
        await api.records.comments.add(type, id, resolveText, { visibility: "public", idempotencyKey: replyKey.current() })
        setReplySent(true)
        void qc.invalidateQueries({ queryKey: commentsKey(tenantId, type, id) })
      } catch (e) {
        replyKey.refused(e)
        setResolveError(t("workspace.ticket.resolve.replyFailed"))
        return
      } finally {
        busy.current = false
        setSaving(false)
      }
    }
    const prev = r.state
    const back = stateModel.transitions.some((x) => x.from === target && x.to === prev)
    const res = await submit(
      { patch: {}, state: target, base: { state: prev }, undoable: false },
      { report: false, toast: (saved) => ({ text: t("workspace.ticket.resolved", { number: saved.number }), ...(back ? { undo: { patch: {}, state: prev, base: { state: target }, undoable: false } } : {}) }) },
    )
    if (res.status === "error") setResolveError(t("workspace.ticket.resolve.notResolved"))
    else closeResolve()
  }

  return (
    <article className="flex flex-col gap-4" data-testid="ticket-view" data-ticket-type={type} data-ticket-id={id}>
      <nav aria-label={t("workspace.ticket.breadcrumb")} className="flex items-center gap-1 text-sm text-muted-foreground">
        <Link to="/workspace" className="underline">
          {t("workspace.ticket.back")}
        </Link>
        <ChevronRightIcon className="size-3.5" aria-hidden="true" />
        <span className="font-mono">{r.number}</span>
      </nav>
      <header className="flex flex-wrap items-start gap-3">
        <div className="flex min-w-0 grow basis-64 flex-col gap-1">
          <h1 className="text-xl font-semibold">{title}</h1>
          <p className="text-sm text-muted-foreground">
            {stateKnown ? `${r.state} · ` : ""}
            {t("portal.request.raised")} <TenantDateTime value={r.created_at} /> · {t("portal.request.updated")} <TenantDateTime value={r.updated_at} /> · {t("time.zoneCaption", { zone })}
          </p>
        </div>
        {canWrite && readable.has("assignee") && writable.has("assignee") && assignee !== meId ? (
          <Button variant="outline" disabled={saving} onClick={assignToMe}>
            {t("workspace.ticket.assignToMe")}
          </Button>
        ) : null}
        {target ? (
          <Button onClick={() => setResolveOpen(true)}>
            {t("workspace.ticket.resolve")}
          </Button>
        ) : null}
      </header>
      {!canWrite ? (
        <p data-testid="ticket-view-only" className="rounded-md border p-2 text-sm">
          {t("workspace.ticket.viewOnly")}
        </p>
      ) : null}
      {banner ? (
        <p role="alert" className="rounded-md border border-destructive p-2 text-sm text-destructive">
          {banner}
        </p>
      ) : null}
      {blocked && inflightCount > 0 ? (
        <p role="status" data-testid="ticket-still-saving" className="rounded-md border p-2 text-sm">
          {t("workspace.ticket.stillSaving")}
        </p>
      ) : null}
      {notice ? (
        <p role="status" data-testid="ticket-notice" className="rounded-md border p-2 text-sm">
          {notice}
        </p>
      ) : null}
      {toast ? (
        <div role="status" data-testid="ticket-toast" className="fixed bottom-6 left-1/2 z-50 flex -translate-x-1/2 items-center gap-3 rounded-lg border bg-popover px-4 py-2 text-sm text-popover-foreground shadow-lg">
          <span>{toast.text}</span>
          {toast.undo ? (
            <Button
              size="sm"
              variant="outline"
              disabled={saving}
              onClick={() => {
                const u = toast.undo!
                setToast(null)
                void submit(u, { toast: () => ({ text: t("workspace.ticket.undone") }) })
              }}
            >
              {t("workspace.ticket.undo")}
            </Button>
          ) : null}
        </div>
      ) : null}
      <div role="status" aria-live="polite" className="sr-only" data-testid="category-live">
        {announce}
      </div>
      {view && view.pinned.length > 0 ? (
        <section aria-label={t("workspace.ticket.pinned")} data-testid="pinned-bar" className="flex flex-wrap gap-x-8 gap-y-1 rounded-xl border bg-card px-4 py-2">
          {view.pinned.map(drawField)}
        </section>
      ) : null}
      <div className="grid gap-6 lg:grid-cols-[1fr_20rem]">
        <Tabs defaultValue="conversation" className="self-start rounded-xl border bg-card">
          <TabsList variant="line" className="w-full justify-start border-b px-3">
            <TabsTrigger value="conversation">{t("workspace.ticket.conversation")}</TabsTrigger>
            <TabsTrigger value="history">{t("workspace.ticket.history")}</TabsTrigger>
          </TabsList>
          {/* Kept mounted while History shows: the draft and the Work note / Public reply choice survive, and a draft still guards leaving. */}
          <TabsContent value="conversation" keepMounted className="p-4">
            <Conversation type={type} id={id} tenantId={tenantId} canInternal={canInternal} onDirty={composerDirty} />
          </TabsContent>
          <TabsContent value="history" className="p-4">
            <History type={type} id={id} tenantId={tenantId} schema={schema} groups={groups} />
          </TabsContent>
        </Tabs>
        <div className="flex min-w-0 flex-col gap-4 self-start">
          <aside aria-label={t("workspace.ticket.details")} className="flex flex-col divide-y rounded-xl border bg-card p-4" data-testid="ticket-details">
            <h2 className="pb-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t("workspace.ticket.details")}</h2>
            {stateKnown ? (
              <div className="flex flex-col gap-1 py-2" data-testid="field-state">
                <label htmlFor="ticket-state" className="text-sm text-muted-foreground">
                  {t("workspace.queue.col.state")}
                </label>
                {canWrite && writable.has("state") && next.length > 0 ? (
                  <select id="ticket-state" className={CONTROL} value={r.state} disabled={saving} onChange={(e) => changeState(e.target.value)}>
                    <option value={r.state}>{r.state}</option>
                    {next.map((s) => (
                      <option key={s} value={s}>
                        {s}
                      </option>
                    ))}
                  </select>
                ) : (
                  <p>{r.state}</p>
                )}
              </div>
            ) : null}
            {view ? (
              view.sections.map((sec) => (
                <section key={sec.key} aria-labelledby={`sec-${sec.key}`} data-testid={`section-${sec.key}`} className="flex flex-col py-2">
                  <h3 id={`sec-${sec.key}`} className="pb-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                    {sec.key === "other" ? t("workspace.ticket.section.other") : sec.title}
                  </h3>
                  {sec.fields.map(drawField)}
                </section>
              ))
            ) : (
              fieldKeys.map(drawField)
            )}
            {extraKeys.map((k) => (
              <Field key={k} name={k} schema={{}} value={r.data[k]} required={false} editable={false} onCommit={edit} onDirty={setDirty} onDropped={dropped} quiet={quiet} failed={failed.current.has(k)} baseOf={baseOf} />
            ))}
            {requester || readable.has("assignee") || readable.has("assignment_group") ? (
              <div className="flex flex-col py-2" data-testid="ticket-people">
                <h2 className="pb-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t("workspace.ticket.people")}</h2>
                {requester ? (
                  <p className="py-1">
                    <span className="block text-sm text-muted-foreground">{t("workspace.queue.col.requester")}</span>
                    <span>{names.nameOf(requester)}</span>
                  </p>
                ) : null}
                {requester && canWrite && names.isGuest(requester) ? (
                  <Button ref={codeButton} variant="outline" className="my-1" onClick={() => setCodeFor(`${type}/${id}`)}>
                    {t("workspace.ticket.guestCode.action")}
                  </Button>
                ) : null}
                {readable.has("assignment_group") ? (
                  <div className="flex flex-col gap-1 py-1">
                    <label htmlFor="ticket-group" className="text-sm text-muted-foreground">
                      {t("workspace.ticket.group")}
                    </label>
                    {canWrite && writable.has("assignment_group") && groups.length > 0 ? (
                      <select
                        id="ticket-group"
                        className={CONTROL}
                        value={currentGroup ?? ""}
                        disabled={saving}
                        onChange={(e) => {
                          if (e.target.value && e.target.value !== currentGroup) void edit("assignment_group", e.target.value)
                        }}
                      >
                        {!currentGroup || !groups.some((g) => g.id === currentGroup) ? (
                          <option value={currentGroup ?? ""} disabled>
                            {currentGroup ? t("workspace.ticket.group.other") : t("workspace.ticket.group.none")}
                          </option>
                        ) : null}
                        {groups.map((g) => (
                          <option key={g.id} value={g.id}>
                            {g.path.replace(/^\/+/, "")}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <p>{groups.find((g) => g.id === currentGroup)?.path.replace(/^\/+/, "") ?? (currentGroup ? t("workspace.ticket.group.other") : t("workspace.ticket.group.none"))}</p>
                    )}
                    {tenantGroups.truncated ? <p className="text-xs text-muted-foreground">{t("workspace.ticket.group.truncated")}</p> : null}
                  </div>
                ) : null}
                {readable.has("assignee") ? (
                  <p className="py-1">
                    <span className="block text-sm text-muted-foreground">{t("workspace.queue.col.assignee")}</span>
                    {assignee ? <span>{names.nameOf(assignee)}</span> : <span className="italic text-muted-foreground">{t("workspace.queue.unassigned")}</span>}
                  </p>
                ) : null}
              </div>
            ) : null}
            <div className="flex flex-col py-2 tabular-nums" data-testid="ticket-dates">
              <h2 className="pb-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t("workspace.ticket.dates")}</h2>
              <p className="py-1">
                <span className="block text-sm text-muted-foreground">{t("portal.request.raised")}</span>
                <TenantDateTime value={r.created_at} />
              </p>
              <p className="py-1">
                <span className="block text-sm text-muted-foreground">{t("portal.request.updated")}</span>
                <TenantDateTime value={r.updated_at} />
              </p>
            </div>
          </aside>
          <RunsCard client={runClient} entity={type} id={id} runPath={runPath} raisedByReader={requester === meId} />
        </div>
      </div>
      <Dialog open={askLeave} onOpenChange={(o) => (o ? undefined : blocker.reset?.())}>
        <DialogContent data-testid="leave-dialog" className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("workspace.ticket.leave.title")}</DialogTitle>
            <DialogDescription>{t("workspace.ticket.leave.body")}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => blocker.proceed?.()}>
              {t("workspace.ticket.leave.leave")}
            </Button>
            <Button onClick={() => blocker.reset?.()}>{t("workspace.ticket.leave.stay")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {conflict ? (
        <ConflictDialog
          key={conflict.current.version}
          fmt={fmt}
          change={conflict.change}
          current={conflict.current}
          schema={schema}
          onCancel={() => {
            forgetFailed(conflict.change)
            if (selectorKey && selectorKey in conflict.change.patch) dropHeld()
            showConflict(null)
          }}
          onDone={(c) => {
            // Taking the colleague's category drops the whole waiting change: its fields belong to the other category.
            const theirs = selectorKey !== undefined && selectorKey in conflict.change.patch && !(c && selectorKey in c.patch)
            if (theirs) {
              forgetFailed(conflict.change)
              dropHeld()
            } else if (c) {
              if (selectorKey && selectorKey in c.patch && heldNow.current) setHeld({ ...heldNow.current, base: c.base[selectorKey] })
              void submit(c)
            } else forgetFailed(conflict.change)
            showConflict(null)
          }}
        />
      ) : null}
      <GuestCodeDialog key={`${type}/${id}`} open={codeFor === `${type}/${id}`} type={type} id={id} number={r.number} onClose={closeCode} />
      <Dialog open={resolveOpen} onOpenChange={(o) => (o ? undefined : closeResolve())}>
        <DialogContent data-testid="resolve-dialog" className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("workspace.ticket.resolve.title", { number: r.number })}</DialogTitle>
            <DialogDescription>{t("workspace.ticket.resolve.body")}</DialogDescription>
          </DialogHeader>
          <label htmlFor="resolve-message" className="text-sm font-medium">
            {t("workspace.ticket.resolve.message")}
          </label>
          <Textarea id="resolve-message" value={resolveText} readOnly={replySent || saving} aria-invalid={resolveText.length > 65536 || undefined} aria-describedby={resolveText.length > 65536 ? "resolve-too-long" : undefined} onChange={(e) => setResolveText(e.target.value)} />
          {resolveText.length > 65536 ? (
            <p id="resolve-too-long" className="text-sm text-destructive">
              {t("portal.request.comments.tooLong")}
            </p>
          ) : null}
          {resolveError ? (
            <p role="alert" className="text-sm text-destructive">
              {resolveError}
            </p>
          ) : null}
          <DialogFooter>
            <Button variant="outline" onClick={closeResolve}>
              {t("workspace.ticket.resolve.cancel")}
            </Button>
            <Button disabled={saving || resolveText.trim() === "" || resolveText.length > 65536} onClick={() => void confirmResolve()}>
              {replySent ? t("workspace.ticket.resolve.retry") : t("workspace.ticket.resolve.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </article>
  )
}
