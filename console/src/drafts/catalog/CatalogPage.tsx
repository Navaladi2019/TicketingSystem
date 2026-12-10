// Draft 3 (S57-T2): Portal / Service Catalog & Smart Request Intake. It runs on a CatalogClient the route gives it.
// Rules (spec 8.4): the describe box only pre-fills and pre-selects, the requester sees each suggested value and
// can change it, nothing is submitted automatically; the write-only field is never shown again; Submit stays
// disabled until every required field passes; nothing is written to browser storage.
import * as React from "react"
import { Button, Input, Textarea } from "@nava/ui"
import { AlertTriangleIcon, Building2Icon, CheckCircle2Icon, ChevronDownIcon, FileUpIcon, HistoryIcon, IdCardIcon, KeyRoundIcon, LandmarkIcon, LockIcon, ShieldIcon, SparklesIcon, WalletIcon, XIcon } from "lucide-react"

import { StatePanel } from "~/states/states"
import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftMessageId } from "../i18n"
import type { CatalogAdvisory, CatalogField, CatalogGroup, CatalogType, CatalogValues, IntakeSuggestion } from "../provisional"
import type { CatalogClient } from "./client"

const GROUPS: Array<CatalogGroup | "all"> = ["all", "IT", "Finance", "Gov"]
const POPULAR = ["VPN / Wi-Fi", "Access Request", "Home Loan", "PF Medical Advance", "Skilled Worker Visa"]
const ATTACHMENT_KINDS = ["log", "screenshot", "other"] as const
const URGENCY_LEVELS = ["low", "medium", "high", "critical"] as const
const SELECT_CLASS = "h-9 w-full appearance-none rounded-md border border-input bg-card pl-2 pr-8 text-sm"
const TYPE_ICON: Record<string, React.ComponentType<{ className?: string; "aria-hidden"?: "true" }>> = {
  incident: AlertTriangleIcon,
  access_request: KeyRoundIcon,
  loan_application: LandmarkIcon,
  pf_withdrawal: WalletIcon,
  visa_application: IdCardIcon,
  government_permit: Building2Icon,
}
/** Fields that take the whole row; the others sit two to a row. */
const FULL_ROW = new Set(["urgency", "textarea", "related", "secret"])
const SECTION_HEAD = "border-b pb-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground"

interface Attachment {
  id: number
  name: string
  size: number
  kind: (typeof ATTACHMENT_KINDS)[number]
  file: File
}

type Phase = { kind: "form" } | { kind: "submitted"; number: string; typeName: string; hadSecret: boolean } | { kind: "linked"; number: string }

export function CatalogPage({ client }: { client: CatalogClient }) {
  const t = useDraftT()
  const [types, setTypes] = React.useState<CatalogType[] | null>(null)
  const [advisory, setAdvisory] = React.useState<CatalogAdvisory | null>(null)
  const [draftCount, setDraftCount] = React.useState(0)
  const [loadFailed, setLoadFailed] = React.useState(false)
  const [reload, setReload] = React.useState(0)
  const [group, setGroup] = React.useState<CatalogGroup | "all">("all")
  const [typeKey, setTypeKey] = React.useState<string | null>(null)
  const [values, setValues] = React.useState<CatalogValues>({})
  const [suggested, setSuggested] = React.useState<Set<string>>(new Set())
  const [touched, setTouched] = React.useState<Set<string>>(new Set())
  const [attachments, setAttachments] = React.useState<Attachment[]>([])
  const [describe, setDescribe] = React.useState("")
  const [note, setNote] = React.useState<{ text: string; alert?: boolean } | null>(null)
  const [busy, setBusy] = React.useState(false)
  const [phase, setPhase] = React.useState<Phase>({ kind: "form" })
  const attachmentId = React.useRef(0)
  // Bumped when the requester picks a type, so a suggestion that was asked for earlier cannot replace that choice.
  const picks = React.useRef(0)

  React.useEffect(() => {
    let live = true
    setLoadFailed(false)
    Promise.all([client.types(), client.advisory(), client.draftCount()]).then(
      ([ts, adv, n]) => {
        if (!live) return
        setTypes(ts)
        setAdvisory(adv)
        setDraftCount(n)
      },
      () => live && setLoadFailed(true),
    )
    return () => {
      live = false
    }
  }, [client, reload])

  const type = types?.find((x) => x.key === typeKey) ?? null
  const fields: CatalogField[] = React.useMemo(() => type?.sections.flatMap((s) => s.fields) ?? [], [type])
  const required = fields.filter((f) => f.required)
  const missing = required.filter((f) => (values[f.key] ?? "").trim() === "")
  const valid = type !== null && missing.length === 0
  const label = (key: string) => t(`drafts.catalog.field.${key}` as DraftMessageId)

  const clearForm = (keepType: boolean) => {
    setValues({})
    setSuggested(new Set())
    setTouched(new Set())
    setAttachments([])
    setNote(null)
    if (!keepType) setTypeKey(null)
  }
  const choose = (key: string) => {
    if (key === typeKey) return
    // Picking a type yourself overrides any suggestion.
    picks.current++
    clearForm(true)
    setTypeKey(key)
  }
  const setValue = (key: string, v: string) => {
    setValues((cur) => ({ ...cur, [key]: v }))
    // The requester changed it, so it is theirs now.
    setSuggested((cur) => {
      if (!cur.has(key)) return cur
      const next = new Set(cur)
      next.delete(key)
      return next
    })
  }
  const addFiles = (files: File[]) => setAttachments((cur) => [...cur, ...files.map((file) => ({ id: ++attachmentId.current, name: file.name, size: file.size, kind: "log" as const, file }))])
  const touch = (key: string) => setTouched((cur) => new Set(cur).add(key))

  const applySuggestion = (s: IntakeSuggestion) => {
    const same = s.type_key === typeKey
    const nextValues: CatalogValues = same ? { ...values } : {}
    const nextSuggested = new Set(same ? suggested : [])
    for (const [k, v] of Object.entries(s.values)) {
      if (!nextValues[k] || nextSuggested.has(k)) {
        nextValues[k] = v
        nextSuggested.add(k)
      }
    }
    if (!same) {
      setTouched(new Set())
      setAttachments([])
    }
    setTypeKey(s.type_key)
    setValues(nextValues)
    setSuggested(nextSuggested)
  }

  const runSuggest = async (text: string) => {
    const q = text.trim()
    if (!q || busy) return
    setBusy(true)
    const asked = picks.current
    try {
      const s = await client.suggest(q)
      if (picks.current !== asked) return // the requester chose a type meanwhile: their choice stands
      if (!s) {
        setNote({ text: t("drafts.catalog.intake.none") })
        return
      }
      applySuggestion(s)
      const name = types?.find((x) => x.key === s.type_key)?.name ?? s.type_key
      setNote({ text: t("drafts.catalog.intake.suggested", { name }) })
    } catch {
      setNote({ text: t("drafts.catalog.intake.failed"), alert: true })
    } finally {
      setBusy(false)
    }
  }

  /** Everything except write-only fields: those never leave the form except on submit. */
  const savable = (): CatalogValues => {
    const out: CatalogValues = {}
    for (const f of fields) if (!f.write_only && values[f.key]) out[f.key] = values[f.key]
    return out
  }

  const saveDraft = async () => {
    if (!type || busy) return
    setBusy(true)
    try {
      setDraftCount(await client.saveDraft(type.key, savable()))
      setNote({ text: t("drafts.catalog.draftSaved", { secret: fields.some((f) => f.write_only && values[f.key]) ? "yes" : "no" }) })
    } catch {
      setNote({ text: t("drafts.catalog.draftFailed"), alert: true })
    } finally {
      setBusy(false)
    }
  }

  const importTemplate = async () => {
    if (!type || busy) return
    setBusy(true)
    try {
      const tpl = await client.template(type.key)
      const allowed = new Set(fields.filter((f) => !f.write_only).map((f) => f.key))
      setValues(Object.fromEntries(Object.entries(tpl).filter(([k]) => allowed.has(k))))
      setSuggested(new Set())
      setNote({ text: t("drafts.catalog.templateImported") })
    } catch {
      setNote({ text: t("drafts.catalog.templateFailed"), alert: true })
    } finally {
      setBusy(false)
    }
  }

  const submit = async () => {
    if (!type || !valid || busy) return
    setBusy(true)
    setNote(null)
    try {
      const hadSecret = fields.some((f) => f.write_only && (values[f.key] ?? "") !== "")
      const res = await client.submit(type.key, { ...values }, attachments.map(({ name, size, kind, file }) => ({ name, size, kind, file })))
      // Write-only values are dropped here and never rendered again.
      clearForm(false)
      setDescribe("")
      setPhase({ kind: "submitted", number: res.number, typeName: type.name, hadSecret })
    } catch {
      setNote({ text: t("drafts.catalog.submitFailed"), alert: true })
    } finally {
      setBusy(false)
    }
  }

  const link = async () => {
    if (!advisory || busy) return
    setBusy(true)
    try {
      const res = await client.linkToAdvisory(advisory.number)
      clearForm(false)
      setPhase({ kind: "linked", number: res.number })
    } catch {
      setNote({ text: t("drafts.catalog.linkFailed"), alert: true })
    } finally {
      setBusy(false)
    }
  }

  if (loadFailed)
    return (
      <StatePanel testId="drafts-catalog-error" icon={<XIcon className="size-10" />} title={t("drafts.catalog.error.title")} body={t("drafts.catalog.error.body")} alert>
        <Button onClick={() => setReload((n) => n + 1)}>{t("drafts.catalog.error.retry")}</Button>
      </StatePanel>
    )
  if (!types)
    return (
      <p role="status" data-testid="drafts-catalog-loading" className="p-6 text-center text-muted-foreground">
        {t("drafts.catalog.loading")}
      </p>
    )

  const header = (
    <header className="flex flex-wrap items-end justify-between gap-3">
      <div className="flex flex-col gap-1">
        <p className="text-sm text-muted-foreground">{t("drafts.catalog.breadcrumb")}</p>
        <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold tracking-tight">{t("drafts.catalog.title")}</h1>
        <DraftTag />
        <span data-testid="saved-drafts" className="text-sm text-muted-foreground">
          {t("drafts.catalog.savedDrafts")} <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-semibold tabular-nums text-foreground">{draftCount}</span>
        </span>
        </div>
      </div>
      <div className="flex gap-2">
        <Button variant="outline" size="sm" disabled={!type || busy} onClick={saveDraft}>
          {t("drafts.catalog.saveDraft")}
        </Button>
        <Button variant="outline" size="sm" disabled={!type || busy} onClick={importTemplate}>
          {t("drafts.catalog.import")}
        </Button>
        <Button variant="outline" size="sm" disabled={!type} onClick={() => clearForm(true)}>
          {t("drafts.catalog.reset")}
        </Button>
      </div>
    </header>
  )

  if (phase.kind !== "form")
    return (
      <div className="flex flex-col gap-4 p-1">
        {header}
        <section data-testid={phase.kind === "submitted" ? "catalog-submitted" : "catalog-linked"} role="status" className="mx-auto flex max-w-lg flex-col items-center gap-3 rounded-xl border bg-card p-8 text-center">
          <CheckCircle2Icon aria-hidden="true" className="size-10 text-[var(--nava-color-success)]" />
          {phase.kind === "submitted" ? (
            <>
              <h2 className="text-lg font-semibold">{t("drafts.catalog.submitted.title", { number: phase.number })}</h2>
              <p className="text-muted-foreground">{t("drafts.catalog.submitted.body", { type: phase.typeName })}</p>
              {phase.hadSecret ? <p className="text-sm text-muted-foreground">{t("drafts.catalog.submitted.secret")}</p> : null}
            </>
          ) : (
            <>
              <h2 className="text-lg font-semibold">{t("drafts.catalog.linked.title", { number: phase.number })}</h2>
              <p className="text-muted-foreground">{t("drafts.catalog.linked.body")}</p>
            </>
          )}
          <Button onClick={() => setPhase({ kind: "form" })}>{t("drafts.catalog.another")}</Button>
        </section>
      </div>
    )

  const shown = types.filter((x) => group === "all" || x.group === group)

  const fieldControl = (f: CatalogField) => {
    const id = `cat-${f.key}`
    const err = touched.has(f.key) && f.required && (values[f.key] ?? "").trim() === ""
    const common = { id, "aria-invalid": err || undefined, "aria-required": f.required || undefined, "aria-describedby": err ? `${id}-err` : undefined, onBlur: () => touch(f.key) }
    const v = values[f.key] ?? ""
    let control: React.ReactNode
    if (f.kind === "urgency") {
      control = (
        <div
          role="radiogroup"
          aria-labelledby={`${id}-label`}
          className="grid grid-cols-2 gap-2 sm:grid-cols-4"
          onKeyDown={(e) => {
            const step = ({ ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 } as Record<string, number>)[e.key]
            if (!step) return
            e.preventDefault()
            const at = Math.max(0, URGENCY_LEVELS.indexOf(v as (typeof URGENCY_LEVELS)[number]))
            const to = (at + step + URGENCY_LEVELS.length) % URGENCY_LEVELS.length
            setValue(f.key, URGENCY_LEVELS[to])
            touch(f.key)
            e.currentTarget.querySelectorAll<HTMLElement>("[role=radio]")[to]?.focus()
          }}
        >
          {URGENCY_LEVELS.map((u) => (
            <button
              key={u}
              type="button"
              role="radio"
              aria-checked={v === u}
              tabIndex={v === u || (v === "" && u === URGENCY_LEVELS[0]) ? 0 : -1}
              onClick={() => {
                setValue(f.key, u)
                touch(f.key)
              }}
              className={`rounded-md border p-2 text-left text-sm focus-visible:ring-[3px] focus-visible:ring-ring/50 ${v === u ? "border-[var(--nava-color-accent)] bg-accent text-accent-foreground" : "bg-card"}`}
            >
              <span className="block font-semibold">{t(`drafts.catalog.urgency.${u}`)}</span>
              <span className="block text-xs text-muted-foreground">{t(`drafts.catalog.urgency.${u}Hint`)}</span>
            </button>
          ))}
        </div>
      )
    } else if (f.kind === "select") {
      control = (
        <div className="relative">
          <select {...common} className={SELECT_CLASS} value={v} onChange={(e) => setValue(f.key, e.target.value)}>
            <option value="">{t("drafts.catalog.choose")}</option>
            {f.options?.map((o) => (
              <option key={o} value={o}>
                {o}
              </option>
            ))}
          </select>
          <ChevronDownIcon aria-hidden="true" className="pointer-events-none absolute right-2 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
        </div>
      )
    } else if (f.kind === "textarea") {
      control = <Textarea {...common} rows={4} value={v} onChange={(e) => setValue(f.key, e.target.value)} />
    } else if (f.kind === "secret") {
      control = <Input {...common} className="font-mono tracking-widest" type="password" autoComplete="off" value={v} onChange={(e) => setValue(f.key, e.target.value)} />
    } else {
      control = <Input {...common} value={v} placeholder={f.kind === "related" ? t("drafts.catalog.relatedPlaceholder") : undefined} onChange={(e) => setValue(f.key, e.target.value)} />
    }
    return (
      <div key={f.key} className={`flex flex-col gap-1.5 ${FULL_ROW.has(f.kind) || f.key === "summary" ? "sm:col-span-2" : ""} ${f.kind === "secret" ? "rounded-lg border bg-muted/40 p-3" : ""}`}>
        <span id={`${id}-label`} className="flex flex-wrap items-center gap-2 text-sm font-medium">
          {f.kind === "secret" ? <LockIcon aria-hidden="true" className="size-4 text-muted-foreground" /> : null}
          {f.kind === "urgency" ? label(f.key) : <label htmlFor={id}>{label(f.key)}</label>}
          {f.required ? (
            <span aria-hidden="true" className="text-destructive">
              *
            </span>
          ) : null}
          {f.write_only ? <span className="ml-auto rounded-full border px-2 py-0.5 text-xs font-normal">{t("drafts.catalog.writeOnly")}</span> : null}
          {suggested.has(f.key) ? (
            <span data-testid={`suggested-${f.key}`} className="inline-flex items-center gap-1 rounded-full bg-accent px-2 py-0.5 text-xs font-normal text-accent-foreground">
              <SparklesIcon aria-hidden="true" className="size-3" />
              {t("drafts.catalog.suggestedBadge")}
            </span>
          ) : null}
        </span>
        {control}
        {err ? (
          <p id={`${id}-err`} role="alert" className="text-sm text-destructive">
            {t("drafts.catalog.fieldRequired", { field: label(f.key) })}
          </p>
        ) : null}
        {f.kind === "secret" ? <p className="text-xs text-muted-foreground">{t("drafts.catalog.secretHint")}</p> : null}
      </div>
    )
  }

  return (
    <div className="flex flex-col gap-4 p-1">
      {header}

      <form
        role="search"
        aria-label={t("drafts.catalog.describeLabel")}
        className="flex flex-wrap items-center gap-3 rounded-xl border bg-card p-3"
        onSubmit={(e) => {
          e.preventDefault()
          void runSuggest(describe)
        }}
      >
        <div className="relative min-w-64 flex-1">
          <SparklesIcon aria-hidden="true" className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-[var(--nava-color-accent)]" />
          <Input aria-label={t("drafts.catalog.describeLabel")} className="w-full pl-9" placeholder={t("drafts.catalog.describePlaceholder")} value={describe} onChange={(e) => setDescribe(e.target.value)} />
        </div>
        <Button type="submit" variant="outline" size="sm" disabled={busy || describe.trim() === ""}>
          {t("drafts.catalog.suggest")}
        </Button>
        <span className="text-sm text-muted-foreground">{t("drafts.catalog.popular")}</span>
        {POPULAR.map((text) => (
          <Button
            key={text}
            type="button"
            variant="outline"
            size="sm"
            className="rounded-full"
            onClick={() => {
              setDescribe(text)
              void runSuggest(text)
            }}
          >
            {text}
          </Button>
        ))}
      </form>
      <div role="status" aria-live="polite" data-testid="catalog-status" className={note ? `rounded-lg border px-3 py-2 text-sm ${note.alert ? "border-destructive text-destructive" : "bg-card"}` : "sr-only"}>
        {note?.text}
      </div>

      {advisory && (!type || type.key === advisory.type_key) ? (
        <section data-testid="advisory" aria-label={t("drafts.catalog.advisory.label")} className="flex flex-wrap items-center gap-3 rounded-lg border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] px-4 py-2 text-sm">
          <AlertTriangleIcon aria-hidden="true" className="size-4" />
          <p>
            <strong>{t("drafts.catalog.advisory.active")}</strong> {advisory.text} (<code className="font-mono">{advisory.number}</code>) —{" "}
            <button type="button" disabled={busy} onClick={link} className="font-semibold text-[var(--nava-color-accent-text)] underline underline-offset-2">
              {t("drafts.catalog.advisory.link", { number: advisory.number })}
            </button>
          </p>
          <span className="ml-auto rounded border bg-card px-2 py-0.5 text-xs">{advisory.eta}</span>
        </section>
      ) : null}

      <div className="grid gap-4 items-start lg:grid-cols-[17.5rem_minmax(0,1fr)_18.75rem]">
        <section aria-labelledby="cat-types" className="rounded-xl border bg-card p-4">
          <h2 id="cat-types" className="-mx-4 -mt-4 mb-3 flex items-center justify-between border-b px-4 py-3 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
            {t("drafts.catalog.types")}
            <span className="font-normal normal-case tracking-normal">{t("drafts.catalog.schemas", { n: types.length })}</span>
          </h2>
          <div role="group" aria-label={t("drafts.catalog.filters")} className="mb-3 flex flex-wrap gap-2">
            {GROUPS.map((g) => (
              <Button key={g} variant={group === g ? "secondary" : "outline"} size="sm" className={`rounded-full tabular-nums ${group === g ? "bg-foreground text-background hover:bg-foreground/90" : ""}`} aria-pressed={group === g} onClick={() => setGroup(g)}>
                {g === "all" ? t("drafts.catalog.all", { n: types.length }) : g}
              </Button>
            ))}
          </div>
          <ul className="flex flex-col gap-2">
            {shown.map((x) => (
              <li key={x.key}>
                <button
                  type="button"
                  aria-pressed={x.key === typeKey}
                  onClick={() => choose(x.key)}
                  className={`flex w-full flex-col gap-0.5 rounded-lg border p-3 text-left text-sm focus-visible:ring-[3px] focus-visible:ring-ring/50 ${x.key === typeKey ? "border-[var(--nava-color-accent)] bg-accent/40" : "border-transparent"}`}
                >
                  <span className="flex items-center justify-between font-semibold">
                    <span className="flex items-center gap-2">
                      {(() => {
                        const Icon = TYPE_ICON[x.key] ?? ShieldIcon
                        return <Icon aria-hidden="true" className="size-4 text-muted-foreground" />
                      })()}
                      {x.name}
                    </span>
                    <span className="rounded border px-1.5 text-xs font-normal text-muted-foreground">{x.prefix}</span>
                  </span>
                  <span className="pl-6 tabular-nums text-muted-foreground">
                    {x.description} · {x.sla}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </section>

        {!type ? (
          <StatePanel testId="catalog-no-type" icon={<SparklesIcon className="size-10" />} title={t("drafts.catalog.none.title")} body={t("drafts.catalog.none.body")} />
        ) : (
          <form
            aria-labelledby="cat-form-title"
            noValidate
            className="rounded-xl border bg-card"
            onSubmit={(e) => {
              e.preventDefault()
              void submit()
            }}
          >
            <div className="flex flex-wrap items-center gap-2 border-b bg-muted/40 p-4">
              <h2 id="cat-form-title" className="text-lg font-semibold">
                {t("drafts.catalog.form.title", { name: type.name })}
              </h2>
              <code className="rounded border bg-muted px-1.5 py-0.5 text-xs">{t("drafts.catalog.meta.key", { value: type.key })}</code>
              <code className="rounded border bg-muted px-1.5 py-0.5 text-xs">{t("drafts.catalog.meta.prefix", { value: type.prefix })}</code>
              <code className="rounded border bg-muted px-1.5 py-0.5 text-xs">{t("drafts.catalog.meta.schema", { n: type.schema_version })}</code>
              <span data-testid="required-counter" className={`ml-auto rounded-full px-2.5 py-1 text-xs font-semibold ${valid ? "bg-[var(--nava-color-success-subtle)] text-[var(--nava-color-success)]" : "bg-muted"} tabular-nums`}>
                {t("drafts.catalog.requiredCounter", { valid: required.length - missing.length, total: required.length })}
              </span>
            </div>
            {suggested.size > 0 ? (
              <p data-testid="prefill-banner" className="mx-4 mt-4 flex items-center gap-2 rounded-md border bg-accent/40 px-3 py-2 text-sm">
                <SparklesIcon aria-hidden="true" className="size-4" />
                {t("drafts.catalog.prefill")}
              </p>
            ) : null}
            <div className="flex flex-col gap-4 p-4">
              {type.sections.map((sec, i) => (
                <fieldset key={sec.id} className="grid gap-4 sm:grid-cols-2">
                  <legend className={`${SECTION_HEAD} mb-4 flex w-full items-center justify-between`}>
                    <span>{t("drafts.catalog.section", { n: i + 1, name: t(`drafts.catalog.section.${sec.id}` as DraftMessageId) })}</span>
                    {i === 0 ? <span className="font-normal normal-case tracking-normal">{t("drafts.catalog.requiredLegend")}</span> : null}
                  </legend>
                  {sec.fields.map(fieldControl)}
                </fieldset>
              ))}
              {fields.some((f) => f.kind === "related") ? (
                <fieldset className="flex flex-col gap-2">
                  <legend className={`${SECTION_HEAD} w-full`}>{t("drafts.catalog.attachments")}</legend>
                  <label
                    data-testid="attachment-drop"
                    className="flex cursor-pointer items-center justify-center gap-2 rounded-lg border border-dashed p-4 text-sm text-muted-foreground focus-within:ring-[3px] focus-within:ring-ring/50"
                    onDragOver={(e) => e.preventDefault()}
                    onDrop={(e) => {
                      // Without this the browser opens the dropped file and the form is lost.
                      e.preventDefault()
                      addFiles(Array.from(e.dataTransfer.files))
                    }}
                  >
                    <FileUpIcon aria-hidden="true" className="size-4" />
                    {t("drafts.catalog.drop")}
                    <input
                      type="file"
                      className="sr-only"
                      multiple
                      aria-label={t("drafts.catalog.browse")}
                      onChange={(e) => {
                        addFiles(Array.from(e.target.files ?? []))
                        e.target.value = ""
                      }}
                    />
                  </label>
                  <ul className="flex flex-col gap-2">
                    {attachments.map((a) => (
                      <li key={a.id} className="flex items-center gap-3 rounded-md border p-2 text-sm">
                        <select aria-label={t("drafts.catalog.attachmentType", { name: a.name })} className={`${SELECT_CLASS} w-40`} value={a.kind} onChange={(e) => setAttachments((cur) => cur.map((x) => (x.id === a.id ? { ...x, kind: e.target.value as Attachment["kind"] } : x)))}>
                          {ATTACHMENT_KINDS.map((k) => (
                            <option key={k} value={k}>
                              {t(`drafts.catalog.attachmentKind.${k}`)}
                            </option>
                          ))}
                        </select>
                        <span className="font-mono">{a.name}</span>
                        <span className="text-muted-foreground">{t("drafts.catalog.kb", { n: Math.max(1, Math.round(a.size / 1024)) })}</span>
                        <Button type="button" variant="ghost" size="sm" className="ml-auto" aria-label={t("drafts.catalog.removeAttachment", { name: a.name })} onClick={() => setAttachments((cur) => cur.filter((x) => x.id !== a.id))}>
                          <XIcon aria-hidden="true" />
                        </Button>
                      </li>
                    ))}
                  </ul>
                </fieldset>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center justify-end gap-3 border-t bg-muted/40 p-4">
              <p data-testid="form-cue" className={`mr-auto text-sm tabular-nums ${valid ? "text-[var(--nava-color-success)]" : "text-muted-foreground"}`}>
                {valid ? t("drafts.catalog.cue.ready") : t("drafts.catalog.cue.remaining", { n: missing.length })}
              </p>
              <Button type="button" variant="outline" onClick={() => clearForm(false)}>
                {t("drafts.catalog.cancel")}
              </Button>
              <Button type="button" variant="outline" disabled={busy} onClick={saveDraft}>
                {t("drafts.catalog.saveDraftShort")}
              </Button>
              <Button type="submit" disabled={!valid || busy}>
                {t("drafts.catalog.submit", { name: type.name })}
              </Button>
            </div>
          </form>
        )}

        <aside className="flex flex-col gap-4">
          <section aria-labelledby="cat-routing" className="rounded-xl border bg-card p-4">
            <h2 id="cat-routing" className="-mx-4 -mt-4 mb-3 flex items-center justify-between border-b px-4 py-3 text-sm font-semibold">
              {t("drafts.catalog.routing")}
              {type ? <code className="rounded border bg-muted px-1.5 py-0.5 text-xs font-normal">{type.routing.policy}</code> : null}
            </h2>
            {type ? (
              <>
                <div className="rounded-lg border bg-muted/40 p-3 text-sm">
                  <p className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{t("drafts.catalog.targetTeam")}</p>
                  <p className="font-semibold">{type.routing.team}</p>
                  <p className="text-[var(--nava-color-accent)]">
                    {type.routing.first_response} / {type.routing.target}
                  </p>
                </div>
                <ol className="mt-4 flex flex-col text-sm">
                  {(["new", "assigned", "in_progress", "resolved"] as const).map((s, i) => (
                    <li key={s} aria-current={i === 0 ? "step" : undefined} className={`relative flex items-center gap-3 pb-4 pl-6 last:pb-0 ${i === 0 ? "font-medium text-[var(--nava-color-accent-text)]" : "text-muted-foreground"}`}>
                      {i < 3 ? <span aria-hidden="true" className="absolute left-[7px] top-4 h-full w-px bg-border" /> : null}
                      <span aria-hidden="true" className={`absolute left-0 top-0.5 size-4 rounded-full border-2 ${i === 0 ? "border-[var(--nava-color-accent)] bg-[var(--nava-color-accent)] ring-4 ring-accent" : "border-border bg-card"}`} />
                      {i + 1}. {t(`drafts.catalog.step.${s}`)}
                    </li>
                  ))}
                </ol>
              </>
            ) : (
              <p className="text-sm text-muted-foreground">{t("drafts.catalog.routingNone")}</p>
            )}
          </section>
          <section aria-labelledby="cat-access" className="rounded-xl border bg-card p-4">
            <h2 id="cat-access" className="-mx-4 -mt-4 mb-3 flex items-center gap-2 border-b px-4 py-3 text-sm font-semibold">
              <ShieldIcon aria-hidden="true" className="size-4" />
              {t("drafts.catalog.access")}
            </h2>
            <ul className="flex flex-col gap-2 text-sm">
              <li className="flex items-start gap-2">
                <CheckCircle2Icon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-[var(--nava-color-success)]" />
                {type ? t("drafts.catalog.access.visible", { team: type.routing.team }) : t("drafts.catalog.routingNone")}
              </li>
              {type && fields.some((f) => f.write_only) ? (
                <li className="flex items-start gap-2">
                  <LockIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-primary" />
                  {t("drafts.catalog.access.secret", { n: fields.filter((f) => f.write_only).length })}
                </li>
              ) : null}
              <li className="flex items-start gap-2">
                <HistoryIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                {t("drafts.catalog.access.audit")}
              </li>
            </ul>
          </section>
        </aside>
      </div>
    </div>
  )
}
