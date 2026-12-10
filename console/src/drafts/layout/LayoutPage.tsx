// Draft 5 (S57-T3): Admin / Form Layout Designer (Stitch "Form Layout Designer"), on ADR-014 `definition.layout`.
// It runs on a LayoutClient (client.ts), which the route gives it. Every move has a button path (Move to…, Move up,
// Move down) as well as drag (WCAG 2.5.7), both through model.ts. Publish stays disabled, with a reason, while a field is unplaced.
import * as React from "react"
import { Button, Checkbox, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger, Input } from "@nava/ui"
import { AlertTriangleIcon, ArrowDownIcon, CalendarIcon, CheckCircle2Icon, ArrowUpIcon, ChevronDownIcon, ChevronRightIcon, EyeOffIcon, GripVerticalIcon, LockIcon, PinIcon, PlusIcon, SparklesIcon, UploadIcon, XIcon } from "lucide-react"

import { Spinner } from "~/states/states"
import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftTranslate } from "../i18n"
import { LayoutApiError, type LayoutClient } from "./client"
import { MAX_PINNED, MAX_SECTIONS, addSection, emptyLayout, moveField, moveSection, moveSectionBefore, normalise, nudgeField, placedKeys, setPortal, unplaced, validate, type Target } from "./model"
import type { FieldDef, Layout, LayoutDraft, LayoutProblem, LayoutType } from "./types"

const iconBtn = "inline-flex size-7 items-center justify-center rounded-md border text-muted-foreground hover:bg-accent disabled:opacity-40"

type Drag = { kind: "field"; key: string } | { kind: "section"; key: string }
type Ai = "idle" | "working" | "off" | "invalid" | "failed"

function MoveToMenu({ t, field, layout, onMove }: { t: DraftTranslate; field: FieldDef; layout: Layout; onMove(target: Target): void }) {
  const pinned = layout.pinned.includes(field.key)
  const full = !pinned && layout.pinned.length >= MAX_PINNED
  const here = layout.sections.find((s) => s.fields.includes(field.key))?.key
  const placed = placedKeys(layout).has(field.key)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="outline" size="sm" aria-label={t("drafts.layout.field.moveToLabel", { field: field.key })} />}>{t("drafts.layout.field.moveTo")}</DropdownMenuTrigger>
      <DropdownMenuContent aria-label={t("drafts.layout.field.menu")}>
        {!pinned ? (
          <DropdownMenuItem disabled={full} onSelect={() => onMove({ to: "pinned" })}>
            {t(full ? "drafts.layout.field.toPinnedFull" : "drafts.layout.field.toPinned")}
          </DropdownMenuItem>
        ) : null}
        {layout.sections
          .filter((s) => s.key !== here)
          .map((s) => (
            <DropdownMenuItem key={s.key} onSelect={() => onMove({ to: "section", key: s.key })}>
              {s.title}
            </DropdownMenuItem>
          ))}
        {placed ? <DropdownMenuItem onSelect={() => onMove({ to: "unplaced" })}>{t("drafts.layout.field.unplace")}</DropdownMenuItem> : null}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Preview({ t, layout, fields, mode, step, setStep }: { t: DraftTranslate; layout: Layout; fields: FieldDef[]; mode: "portal" | "workspace"; step: number; setStep(n: number): void }) {
  const byKey = new Map(fields.map((f) => [f.key, f]))
  // L4: a masked field is dropped from every rendering.
  const visible = (keys: string[]) => keys.map((k) => byKey.get(k)).filter((f): f is FieldDef => !!f && !f.masked)
  const portal = new Set(layout.portal.fields)
  const control = (f: FieldDef) =>
    f.type === "object" ? (
      <fieldset key={f.key} className="rounded-md border p-2" data-testid={`preview-${f.key}`}>
        <legend className="px-1 text-sm font-medium">{f.title}</legend>
        <p className="text-xs text-muted-foreground">{t("drafts.layout.preview.fieldsetNote")}</p>
      </fieldset>
    ) : f.type === "documents" ? (
      <div key={f.key} className="flex items-center gap-2 rounded-md border border-dashed p-2 text-sm" data-testid={`preview-${f.key}`}>
        <UploadIcon aria-hidden="true" className="size-4" />
        {f.title}
        <span className="text-xs text-muted-foreground">{t("drafts.layout.preview.slots")}</span>
      </div>
    ) : (
      <div key={f.key} className="flex flex-col gap-1 text-sm" data-testid={`preview-${f.key}`}>
        <span className="font-medium">
          {f.title}
          {f.required ? <span aria-hidden="true"> *</span> : null}
          {f.required ? <span className="sr-only"> ({t("drafts.layout.preview.required")})</span> : null}
        </span>
        {/* A wireframe of the control, not a control: nothing to focus or fill in a preview. */}
        <div aria-hidden="true" className="flex h-9 items-center justify-between rounded-md border bg-card px-2 text-muted-foreground">
          <span className="text-xs">{t(`drafts.layout.type.${f.type}`)}</span>
          {f.type === "date" ? <CalendarIcon className="size-4" /> : f.type === "select" ? <ChevronDownIcon className="size-4" /> : null}
        </div>
      </div>
    )

  if (mode === "workspace") {
    const sections = layout.sections.map((s) => ({ s, f: visible(s.fields) })).filter((x) => x.f.length > 0)
    const pins = visible(layout.pinned)
    return (
      <div className="flex flex-col gap-3 p-4" data-testid="preview-workspace">
        {pins.length ? (
          <div className="flex flex-wrap gap-1.5 rounded-md bg-muted p-2">
            {pins.map((f) => (
              <span key={f.key} className="rounded border bg-background px-1.5 py-0.5 text-xs">
                {f.title}
              </span>
            ))}
          </div>
        ) : null}
        {sections.length === 0 && pins.length === 0 ? <p className="text-sm text-muted-foreground">{t("drafts.layout.preview.empty")}</p> : null}
        {sections.map(({ s, f }) => (
          <section key={s.key} className="flex flex-col gap-2">
            <h3 className="text-sm font-semibold">{s.title}</h3>
            {f.map(control)}
          </section>
        ))}
      </div>
    )
  }

  const steps = layout.portal.steps.map((k) => layout.sections.find((s) => s.key === k)).filter((s): s is Layout["sections"][number] => !!s)
  const total = Math.max(1, steps.length)
  const n = Math.min(step, total - 1)
  const current = steps[n]
  // Pinned portal fields show in the first step (L2).
  const shown = visible([...(n === 0 ? layout.pinned.filter((k) => portal.has(k)) : []), ...(current ? current.fields.filter((k) => portal.has(k)) : [])])
  return (
    <div className="flex flex-col gap-3 p-4" data-testid="preview-portal">
      <div role="img" aria-label={t("drafts.layout.preview.progress", { n: n + 1, total })} className="flex gap-1">
        {Array.from({ length: total }, (_, i) => (
          <span key={i} className={`h-1 flex-1 rounded ${i <= n ? "bg-primary" : "bg-muted"}`} />
        ))}
      </div>
      <div className="flex flex-col gap-3 rounded-lg border p-3">
        <h3 className="text-sm font-semibold">{t("drafts.layout.preview.step", { n: n + 1, title: current?.title ?? t("drafts.layout.preview.onlyPinned") })}</h3>
        {shown.length === 0 ? <p className="text-sm text-muted-foreground">{t("drafts.layout.preview.noFields")}</p> : shown.map(control)}
        <div className="flex justify-end gap-2">
          {n > 0 ? (
            <Button variant="outline" size="sm" onClick={() => setStep(n - 1)}>
              {t("drafts.layout.preview.back")}
            </Button>
          ) : null}
          {n < total - 1 ? (
            <Button size="sm" onClick={() => setStep(n + 1)}>
              {t("drafts.layout.preview.continue")}
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  )
}

export function LayoutPage({ client }: { client: LayoutClient }) {
  const t = useDraftT()
  const [type, setType] = React.useState<LayoutType | null>(null)
  const [layout, setLayout] = React.useState<Layout>(emptyLayout())
  const [loadFailed, setLoadFailed] = React.useState(false)
  const [filter, setFilter] = React.useState("")
  const [collapsed, setCollapsed] = React.useState<Set<string>>(new Set())
  const [adding, setAdding] = React.useState<string | null>(null)
  const [prompt, setPrompt] = React.useState("")
  const [ai, setAi] = React.useState<Ai>("idle")
  const [proposal, setProposal] = React.useState<LayoutDraft | null>(null)
  const [aiRun, setAiRun] = React.useState<string | null>(null)
  const [mode, setMode] = React.useState<"portal" | "workspace">("portal")
  const [step, setStep] = React.useState(0)
  const [notice, setNotice] = React.useState<string | null>(null)
  const [publishError, setPublishError] = React.useState<LayoutProblem[] | null>(null)
  const [publishing, setPublishing] = React.useState(false)
  const drag = React.useRef<Drag | null>(null)
  const alive = React.useRef(true)
  React.useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])
  React.useEffect(() => {
    setLoadFailed(false)
    client.load().then(
      (ty) => {
        if (!alive.current) return
        setType(ty)
        setLayout(ty.layout ? normalise(ty.layout) : emptyLayout())
      },
      () => alive.current && setLoadFailed(true),
    )
  }, [client])

  if (loadFailed) {
    return (
      <p role="alert" data-testid="drafts-layout-error" className="p-4 text-destructive">
        {t("drafts.layout.loadFailed")}
      </p>
    )
  }
  if (!type) return <Spinner />

  const fields = type.fields
  const byKey = new Map(fields.map((f) => [f.key, f]))
  const loose = unplaced(layout, fields)
  const problems = validate(layout, fields)
  const apply = (next: Layout | null) => {
    if (next) {
      setLayout(next)
      setNotice(null)
    }
  }
  const move = (key: string, target: Target, index?: number) => apply(moveField(layout, key, target, fields, index))
  const reason =
    loose.length > 0 ? t("drafts.layout.publish.unplaced", { n: loose.length }) : type.compat === "needs_backfill" ? t("drafts.layout.publish.backfill") : problems.length > 0 ? t("drafts.layout.publish.problems") : null
  const portalSet = new Set(layout.portal.fields)
  const hidden = fields.filter((f) => !(portalSet.has(f.key) && !f.masked)).length
  const stepsCount = Math.max(1, layout.portal.steps.length)
  const stepOf = (key: string) => layout.portal.steps.indexOf(key) + 1

  async function draftLayout(e: React.FormEvent) {
    e.preventDefault()
    if (!prompt.trim()) return
    setAi("working")
    setProposal(null)
    try {
      const p = await client.draft(prompt.trim())
      if (!alive.current) return
      setProposal(p)
      setAi("idle")
    } catch (err) {
      if (!alive.current) return
      setAi(err instanceof LayoutApiError && err.code === "ai_disabled" ? "off" : err instanceof LayoutApiError && err.code === "ai_output_invalid" ? "invalid" : "failed")
    }
  }

  async function publish() {
    if (reason || !type) return
    setPublishing(true)
    setPublishError(null)
    try {
      const out = await client.publish(layout, aiRun)
      if (!alive.current) return
      setType({ ...type, version: out.version, compat: out.compat, layout })
      setNotice(t("drafts.layout.published", { version: out.version }))
      setAiRun(null)
    } catch (err) {
      if (!alive.current) return
      setPublishError(err instanceof LayoutApiError ? err.problems : [])
    } finally {
      if (alive.current) setPublishing(false)
    }
  }

  const dropOnSection = (key: string) => (e: React.DragEvent) => {
    e.preventDefault()
    const d = drag.current
    drag.current = null
    if (!d) return
    if (d.kind === "field") move(d.key, { to: "section", key })
    else apply(moveSectionBefore(layout, d.key, key))
  }
  const dropAtEnd = (e: React.DragEvent) => {
    e.preventDefault()
    const d = drag.current
    drag.current = null
    if (d?.kind === "section") apply(moveSectionBefore(layout, d.key, null))
  }
  const dropOnPinned = (e: React.DragEvent) => {
    e.preventDefault()
    const d = drag.current
    drag.current = null
    if (d?.kind === "field") move(d.key, { to: "pinned" })
  }
  const allowDrop = (e: React.DragEvent) => e.preventDefault()
  const startDrag = (d: Drag) => (e: React.DragEvent) => {
    drag.current = d
    e.dataTransfer.effectAllowed = "move"
    e.dataTransfer.setData("text/plain", d.key)
  }
  const toggle = (key: string) =>
    setCollapsed((c) => {
      const n = new Set(c)
      if (n.has(key)) n.delete(key)
      else n.add(key)
      return n
    })

  const shownFields = fields.filter((f) => `${f.key} ${f.title}`.toLowerCase().includes(filter.trim().toLowerCase()))

  return (
    <section aria-labelledby="drafts-layout-title" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start gap-3">
        <div>
          <p className="text-sm text-muted-foreground">
            {t("drafts.layout.breadcrumb")} <span aria-hidden="true">›</span> <span className="font-mono">{type.key}</span> ({t("drafts.layout.fieldCount", { n: fields.length })})
          </p>
          <div className="flex flex-wrap items-center gap-3">
            <h1 id="drafts-layout-title" className="text-xl font-semibold">
              {type.title}
            </h1>
            <DraftTag />
            <span className="rounded-full bg-muted px-2 py-0.5 font-mono text-xs text-muted-foreground">{t("drafts.layout.keyBadge", { key: type.key })}</span>
            <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium tabular-nums">{t("drafts.layout.version", { version: type.version })}</span>
            <span
              data-testid="compat-badge"
              className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium ${type.compat === "compatible" ? "border-transparent bg-accent text-accent-foreground" : "border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] text-[var(--nava-color-warning)]"}`}
            >
              {type.compat === "compatible" ? <CheckCircle2Icon aria-hidden="true" className="size-3.5" /> : <AlertTriangleIcon aria-hidden="true" className="size-3.5" />}
              {t(`drafts.layout.compat.${type.compat}`)}
            </span>
          </div>
        </div>
        <div className="flex-1" />
        <div className="flex flex-wrap items-center gap-2">
          <div role="group" aria-label={t("drafts.layout.preview.label")} className="flex overflow-hidden rounded-md border">
            {(["portal", "workspace"] as const).map((m) => (
              <button key={m} type="button" aria-pressed={mode === m} onClick={() => setMode(m)} className={`px-3 py-1.5 text-sm ${mode === m ? "bg-accent font-semibold" : "bg-card"}`}>
                {t(`drafts.layout.preview.${m}`)}
              </button>
            ))}
          </div>
          <Button disabled={!!reason || publishing} aria-describedby={reason ? "drafts-layout-reason" : undefined} onClick={() => void publish()}>
            {t("drafts.layout.publish", { version: type.version + 1 })}
          </Button>
        </div>
      </div>
      {reason ? (
        <p id="drafts-layout-reason" data-testid="publish-reason" className="text-sm text-muted-foreground">
          {reason}
        </p>
      ) : null}

      <div role="status" aria-live="polite" data-testid="layout-status" className={notice ? "rounded-lg border bg-card px-3 py-2 text-sm" : "sr-only"}>
        {notice}
      </div>
      {publishError ? (
        <p role="alert" data-testid="publish-error" className="rounded-lg border border-destructive px-3 py-2 text-sm text-destructive">
          {t("drafts.layout.publishFailed", { problems: publishError.map((p) => `${p.pointer} ${p.message}`).join("; ") })}
        </p>
      ) : null}
      {problems.length > 0 ? (
        <div role="alert" data-testid="layout-problems" className="rounded-lg border border-destructive px-3 py-2 text-sm text-destructive">
          <p className="font-semibold">{t("drafts.layout.problems.title")}</p>
          <ul className="list-disc pl-5">
            {problems.map((p) => (
              <li key={p.pointer + p.message}>
                {p.pointer}: {p.message}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      <form onSubmit={(e) => void draftLayout(e)} className="flex flex-wrap items-center gap-2 rounded-xl border-2 border-primary bg-card p-3" data-testid="ai-bar">
        <SparklesIcon aria-hidden="true" className="size-4 text-primary" />
        <h2 className="text-sm font-semibold text-primary">{t("drafts.layout.ai.title")}</h2>
        <label className="min-w-64 flex-1">
          <span className="sr-only">{t("drafts.layout.ai.label")}</span>
          <Input value={prompt} onChange={(e) => setPrompt(e.target.value)} placeholder={t("drafts.layout.ai.placeholder")} disabled={ai === "off"} autoComplete="off" />
        </label>
        <Button type="submit" variant="secondary" disabled={!prompt.trim() || ai === "working" || ai === "off"}>
          {t("drafts.layout.ai.draft")}
        </Button>
        <span className="rounded bg-muted px-2 py-1 text-xs text-muted-foreground">{t("drafts.layout.ai.suggestOnly")}</span>
      </form>
      {ai === "working" ? (
        <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
          <Spinner />
          {t("drafts.layout.ai.working")}
        </p>
      ) : null}
      {ai === "off" || ai === "invalid" || ai === "failed" ? (
        <p role="alert" data-testid={`ai-${ai}`} className="text-sm text-muted-foreground">
          {t(ai === "off" ? "drafts.layout.ai.off" : ai === "invalid" ? "drafts.layout.ai.invalid" : "drafts.layout.ai.failed")}
        </p>
      ) : null}
      {proposal ? (
        <section aria-labelledby="drafts-layout-proposal" data-testid="ai-proposal" className="flex flex-col gap-2 rounded-xl border p-3">
          <h2 id="drafts-layout-proposal" className="font-semibold">
            {t("drafts.layout.proposal.title")}
          </h2>
          <p className="text-sm text-muted-foreground">{t("drafts.layout.proposal.hint")}</p>
          <ul className="list-disc pl-5 text-sm">
            {proposal.changes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
          {proposal.problems.length > 0 ? (
            <ul role="alert" className="list-disc pl-5 text-sm text-destructive">
              {proposal.problems.map((p) => (
                <li key={p.pointer + p.message}>
                  {p.pointer}: {p.message}
                </li>
              ))}
            </ul>
          ) : null}
          <div className="flex gap-2">
            <Button
              size="sm"
              disabled={proposal.problems.length > 0}
              onClick={() => {
                setLayout(normalise(proposal.layout))
                setAiRun(proposal.ai_run_id)
                setProposal(null)
                setStep(0)
                setNotice(t("drafts.layout.proposal.applied"))
              }}
            >
              {t("drafts.layout.proposal.apply")}
            </Button>
            <Button size="sm" variant="outline" onClick={() => setProposal(null)}>
              {t("drafts.layout.proposal.discard")}
            </Button>
          </div>
        </section>
      ) : null}

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)_minmax(0,1fr)]">
        <section aria-labelledby="drafts-layout-palette" className="flex flex-col gap-2 rounded-xl border bg-card p-3" data-testid="palette">
          <h2 id="drafts-layout-palette" className="text-sm font-semibold">
            {t("drafts.layout.palette.title", { n: fields.length })}
          </h2>
          <label className="block">
            <span className="sr-only">{t("drafts.layout.palette.filter")}</span>
            <Input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={t("drafts.layout.palette.filterPlaceholder")} autoComplete="off" />
          </label>
          <div className="flex justify-between text-xs text-muted-foreground">
            <span data-testid="unplaced-count" className="tabular-nums">{t("drafts.layout.palette.unplaced", { n: loose.length })}</span>
            <span>{t("drafts.layout.palette.hint")}</span>
          </div>
          {shownFields.length === 0 ? <p className="text-sm text-muted-foreground">{t("drafts.layout.palette.none")}</p> : null}
          <ul className="flex flex-col gap-2">
            {shownFields.map((f) => {
              const placed = placedKeys(layout).has(f.key)
              return (
                <li key={f.key} data-testid={`palette-${f.key}`} draggable onDragStart={startDrag({ kind: "field", key: f.key })} className="flex items-center gap-2 rounded-lg border bg-card p-2">
                  <GripVerticalIcon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm font-medium">{f.key}</p>
                    <p className="flex items-center gap-1 text-xs text-muted-foreground">
                      {f.masked ? <LockIcon aria-hidden="true" className="size-3" /> : null}
                      {t(`drafts.layout.type.${f.type}`)}
                      {f.masked ? <span> · {t("drafts.layout.palette.masked")}</span> : null}
                      {placed ? <span> · {t("drafts.layout.palette.placed")}</span> : null}
                    </p>
                  </div>
                  {!placed ? <MoveToMenu t={t} field={f} layout={layout} onMove={(target) => move(f.key, target)} /> : null}
                </li>
              )
            })}
          </ul>
        </section>

        <section aria-labelledby="drafts-layout-structure" className="flex flex-col gap-3 rounded-xl border bg-card p-3" data-testid="structure">
          <div className="flex items-center justify-between">
            <h2 id="drafts-layout-structure" className="text-sm font-semibold">
              {t("drafts.layout.structure.title")}
            </h2>
            <Button variant="ghost" size="sm" disabled={layout.sections.length >= MAX_SECTIONS} onClick={() => setAdding("")}>
              <PlusIcon aria-hidden="true" />
              {t("drafts.layout.addSection")}
            </Button>
          </div>
          {adding !== null ? (
            <form
              className="flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                const next = addSection(layout, adding)
                if (next) {
                  apply(next)
                  setAdding(null)
                }
              }}
            >
              <label className="flex-1">
                <span className="sr-only">{t("drafts.layout.addSection.title")}</span>
                <Input autoFocus value={adding} maxLength={80} onChange={(e) => setAdding(e.target.value)} placeholder={t("drafts.layout.addSection.title")} />
              </label>
              <Button type="submit" size="sm" disabled={!adding.trim()}>
                {t("drafts.layout.addSection.add")}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => setAdding(null)}>
                {t("drafts.layout.addSection.cancel")}
              </Button>
            </form>
          ) : null}

          <div className="rounded-lg border bg-muted/40 p-3" data-testid="pinned" onDragOver={allowDrop} onDrop={dropOnPinned}>
            <div className="mb-2 flex items-center justify-between">
              <h3 className="flex items-center gap-1 text-sm font-semibold">
                <PinIcon aria-hidden="true" className="size-4 text-primary" />
                {t("drafts.layout.pinned.title")}
              </h3>
              <span data-testid="pinned-count" className="text-xs tabular-nums text-muted-foreground">
                {t("drafts.layout.pinned.count", { n: layout.pinned.length })}
              </span>
            </div>
            {layout.pinned.length === 0 ? <p className="text-sm text-muted-foreground">{t("drafts.layout.pinned.empty")}</p> : null}
            <ul className="flex flex-wrap gap-2">
              {layout.pinned.map((k) => (
                <li key={k} className="inline-flex items-center gap-1 rounded-md border bg-background py-0.5 pl-2 pr-0.5 text-sm" draggable onDragStart={startDrag({ kind: "field", key: k })}>
                  {k}
                  <button type="button" aria-label={t("drafts.layout.pinned.remove", { field: k })} className="inline-flex size-[24px] shrink-0 items-center justify-center rounded hover:bg-accent" onClick={() => move(k, { to: "unplaced" })}>
                    <XIcon aria-hidden="true" className="size-3" />
                  </button>
                </li>
              ))}
            </ul>
            {layout.pinned.length >= MAX_PINNED ? (
              <p data-testid="pinned-full" className="mt-2 text-xs text-[var(--nava-color-warning)]">
                {t("drafts.layout.pinned.full")}
              </p>
            ) : null}
          </div>

          {layout.sections.map((s, i) => {
            const open = !collapsed.has(s.key)
            const stepNo = stepOf(s.key)
            return (
              <div key={s.key} data-testid={`section-${s.key}`} className="rounded-lg border bg-card" onDragOver={allowDrop} onDrop={dropOnSection(s.key)}>
                <div className="flex items-center gap-2 bg-muted/40 p-2" draggable onDragStart={startDrag({ kind: "section", key: s.key })}>
                  <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
                  <GripVerticalIcon aria-hidden="true" className="size-4 text-muted-foreground" />
                  <button type="button" aria-expanded={open} aria-label={t(open ? "drafts.layout.section.collapse" : "drafts.layout.section.expand", { title: s.title })} className="rounded p-1 hover:bg-accent" onClick={() => toggle(s.key)}>
                    {open ? <ChevronDownIcon aria-hidden="true" className="size-4" /> : <ChevronRightIcon aria-hidden="true" className="size-4" />}
                  </button>
                  <h3 className="min-w-0 truncate text-sm font-semibold">{s.title}</h3>
                  <span className="text-xs tabular-nums text-muted-foreground">{t("drafts.layout.fieldCount", { n: s.fields.length })}</span>
                  {stepNo > 0 ? <span className="rounded-full bg-accent px-2 py-0.5 text-xs font-medium text-accent-foreground">{t("drafts.layout.section.step", { n: stepNo })}</span> : null}
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                  <Button variant="outline" size="sm" className="h-7 px-2 text-xs" disabled={i === 0} aria-label={t("drafts.layout.section.moveUpLabel", { title: s.title })} onClick={() => apply(moveSection(layout, s.key, -1))}>
                    <ArrowUpIcon aria-hidden="true" />
                    {t("drafts.layout.section.moveUp")}
                  </Button>
                  <Button variant="outline" size="sm" className="h-7 px-2 text-xs" disabled={i === layout.sections.length - 1} aria-label={t("drafts.layout.section.moveDownLabel", { title: s.title })} onClick={() => apply(moveSection(layout, s.key, 1))}>
                    <ArrowDownIcon aria-hidden="true" />
                    {t("drafts.layout.section.moveDown")}
                  </Button>
                  </div>
                </div>
                {open ? (
                  <ul>
                    {s.fields.length === 0 ? <li className="p-3 text-sm text-muted-foreground">{t("drafts.layout.section.empty")}</li> : null}
                    {s.fields.map((k, j) => {
                      const f = byKey.get(k)
                      if (!f) return null
                      const locked = f.required && !f.fixed
                      return (
                        <li key={k} data-testid={`row-${k}`} draggable onDragStart={startDrag({ kind: "field", key: k })} className="flex flex-wrap items-center gap-2 border-t px-2 py-1.5">
                          <GripVerticalIcon aria-hidden="true" className="size-4 text-muted-foreground" />
                          <span className="flex-1 text-sm font-medium">
                            {f.key}
                            {f.masked ? <LockIcon aria-hidden="true" className="ml-1 inline size-3 text-muted-foreground" /> : null}
                          </span>
                          <label className="flex items-center gap-1.5 text-xs">
                            <Checkbox checked={portalSet.has(k)} disabled={locked} aria-describedby={locked ? "drafts-layout-required-note" : undefined} onCheckedChange={(v) => apply(setPortal(layout, k, v === true))} />
                            {t("drafts.layout.field.inPortal")}
                          </label>
                          <button type="button" className={iconBtn} disabled={j === 0} aria-label={t("drafts.layout.field.moveUp", { field: k })} onClick={() => apply(nudgeField(layout, k, -1))}>
                            <ArrowUpIcon aria-hidden="true" className="size-3.5" />
                          </button>
                          <button type="button" className={iconBtn} disabled={j === s.fields.length - 1} aria-label={t("drafts.layout.field.moveDown", { field: k })} onClick={() => apply(nudgeField(layout, k, 1))}>
                            <ArrowDownIcon aria-hidden="true" className="size-3.5" />
                          </button>
                          <MoveToMenu t={t} field={f} layout={layout} onMove={(target) => move(k, target)} />
                        </li>
                      )
                    })}
                  </ul>
                ) : null}
              </div>
            )
          })}
          <div data-testid="sections-end" aria-hidden="true" className="h-4" onDragOver={allowDrop} onDrop={dropAtEnd} />
          <p id="drafts-layout-required-note" className="sr-only">
            {t("drafts.layout.field.inPortalRequired")}
          </p>
        </section>

        <section aria-labelledby="drafts-layout-preview" className="flex flex-col rounded-xl border bg-card" data-testid="preview">
          <h2 id="drafts-layout-preview" className="border-b px-4 py-3 text-sm font-semibold">
            {mode === "portal" ? t("drafts.layout.preview.portalTitle", { n: Math.min(step, stepsCount - 1) + 1, total: stepsCount }) : t("drafts.layout.preview.workspaceTitle")}
          </h2>
          <div className="flex-1">
            <Preview t={t} layout={layout} fields={fields} mode={mode} step={step} setStep={setStep} />
          </div>
          <p data-testid="hidden-count" className="flex items-center gap-2 border-t bg-muted/40 px-4 py-2 text-xs text-muted-foreground">
            <EyeOffIcon aria-hidden="true" className="size-4" />
            {t("drafts.layout.preview.hidden", { n: hidden })}
          </p>
        </section>
      </div>
    </section>
  )
}
