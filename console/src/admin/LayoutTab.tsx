// The entity type's Layout tab (S55, ADR-014 L6): arrange fields into a pinned bar and sections, choose what the portal
// asks for and in which steps, preview it with the same forms-core renderer the portal and ticket page use, and publish
// it as a new version. Every move has a button (WCAG 2.5.7); there is no AI drafting control (S56).
import * as React from "react"
import { categoryChoices, categoryFieldKeys, formSchemaOf, hiddenByRules, layoutView, optionsOf, parseCategories, parseLayout, portalView, requiredNames, type Categories, type JsonSchema, type Option } from "@nava/forms-core"
import type { EntityTypeVersion } from "@nava/sdk"
import { Button } from "@nava/ui"
import { ArrowDownIcon, ArrowUpIcon, PinIcon, PlusIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { useT, type Translate } from "~/i18n/i18n"
import { ErrorList, errorLine, inputClass, problemOf, tagClass, useIdempotencyKey, useUnsavedWarning } from "./common"
import {
  MAX_PINNED, MAX_SECTIONS, addSection, fieldsOf, fromWire, isPlaced, keyOfPointer, moveField, moveSection, normalise, nudgeField, pin, removeSection, renameSection,
  sameLayout, setPortal, setStep, startLayout, toWire, unpin, unplaced, validate, type CategoryNames, type Lay, type LField, type Target,
} from "./layoutModel"
import { definitionOf, properties, type Obj } from "./model"

const btn = "h-8 px-2 text-xs"

function kindLabel(t: Translate, f: LField) {
  return t(`admin.layout.kind.${f.kind}`)
}

function Switch({ on, label, disabled = false, onChange }: { on: boolean; label: string; disabled?: boolean; onChange: (v: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      disabled={disabled}
      className={`flex disabled:opacity-50 h-6 w-11 shrink-0 items-center rounded-full border p-0.5 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 ${on ? "justify-end bg-primary" : "justify-start bg-muted"}`}
      onClick={() => onChange(!on)}
    >
      <span aria-hidden="true" className="size-4 rounded-full bg-background shadow" />
    </button>
  )
}

interface RowProps {
  t: Translate
  f: LField
  lay: Lay
  /** The list the row is in: pinned, a section, or Other (no order of its own). */
  list: string[] | null
  sections: Lay["sections"]
  error: string | undefined
  apply: (next: Lay | null) => void
  fields: LField[]
  inPinned: boolean
}

function FieldRow({ t, f, lay, list, sections, error, apply, fields, inPinned }: RowProps) {
  const i = list ? list.indexOf(f.key) : -1
  const placed = isPlaced(lay, f.key)
  const where = inPinned ? "pinned" : (sections.find((s) => s.fields.includes(f.key))?.key ?? "other")
  const move = (v: string) => {
    const target: Target = v === "other" ? { to: "other" } : { to: "section", key: v }
    apply(moveField(lay, f.key, target, fields))
  }
  return (
    <li data-testid={`row-${f.key}`} className={`flex flex-col gap-1 px-3 py-2 ${error ? "rounded-md border border-destructive bg-destructive/5" : "border-t"}`}>
      <div className="flex flex-wrap items-center gap-2">
        <code className="text-sm">{f.key}</code>
        <span className="text-xs text-muted-foreground">{kindLabel(t, f)}</span>
        {f.required ? <span className={tagClass}>{t("admin.layout.required")}</span> : null}
        {f.category ? <span className="inline-flex items-center rounded-full bg-nava-accent-subtle px-2 py-0.5 text-xs font-semibold text-nava-accent-text">{t("admin.layout.categoryField")}</span> : null}
        {f.requiredIn.length > 0 ? <span className={tagClass}>{t("admin.layout.requiredIn", { names: f.requiredIn.join(", ") })}</span> : null}
        {f.masked ? <span className={tagClass}>{t("admin.layout.masked")}</span> : null}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <span className="flex items-center gap-2 text-sm">
          <Switch on={lay.portal.fields.includes(f.key)} disabled={!placed} label={t("admin.layout.onPortalLabel", { field: f.key })} onChange={(v) => apply(setPortal(lay, f.key, v))} />
          <span aria-hidden="true">{t("admin.layout.onPortal")}</span>
        </span>
        {inPinned ? (
          <Button type="button" variant="outline" className={btn} aria-label={t("admin.layout.unpinLabel", { field: f.key })} onClick={() => apply(unpin(lay, f.key, fields))}>
            {t("admin.layout.unpin")}
          </Button>
        ) : (
          <Button type="button" variant="outline" className={btn} aria-label={t("admin.layout.pinLabel", { field: f.key })} disabled={lay.pinned.length >= MAX_PINNED} onClick={() => apply(pin(lay, f.key, fields))}>
            {t("admin.layout.pin")}
          </Button>
        )}
        {!inPinned ? (
          <select className="h-8 w-auto max-w-full rounded-md border border-input bg-background px-2 text-xs" aria-label={t("admin.layout.moveToLabel", { field: f.key })} value="" onChange={(e) => e.target.value && move(e.target.value)}>
            <option value="">{t("admin.layout.moveTo")}</option>
            {sections.filter((s) => s.key !== where).map((s) => (
              <option key={s.key} value={s.key}>
                {s.title}
              </option>
            ))}
            {placed && where !== "other" ? <option value="other">{t("admin.layout.otherOption")}</option> : null}
          </select>
        ) : null}
        {list ? (
          <>
            <Button type="button" variant="outline" className={btn} disabled={i <= 0} aria-label={t("admin.layout.fieldUpLabel", { field: f.key })} onClick={() => apply(nudgeField(lay, f.key, -1))}>
              <ArrowUpIcon aria-hidden="true" />
              {t("admin.layout.up")}
            </Button>
            <Button type="button" variant="outline" className={btn} disabled={i < 0 || i >= list.length - 1} aria-label={t("admin.layout.fieldDownLabel", { field: f.key })} onClick={() => apply(nudgeField(lay, f.key, 1))}>
              <ArrowDownIcon aria-hidden="true" />
              {t("admin.layout.down")}
            </Button>
          </>
        ) : null}
      </div>
      {error ? (
        <p role="alert" data-testid={`row-error-${f.key}`} className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
    </li>
  )
}

interface PreviewCategory {
  categories: Categories
  choices: Option[]
  selected: string
  onSelect: (v: string) => void
}

function Preview({ t, lay, fields, schema, mode, cat }: { t: Translate; lay: Lay; fields: LField[]; schema: Obj; mode: "portal" | "workspace"; cat: PreviewCategory | undefined }) {
  const [step, setStep] = React.useState(0)
  const layout = parseLayout(toWire(lay))
  const byKey = new Map(fields.map((f) => [f.key, f]))
  // L4: a masked field is dropped from every rendering. The same forms-core functions as the portal and the ticket page.
  const unmasked = (k: string) => byKey.has(k) && !byKey.get(k)!.masked
  // The preview's own category choice (never part of the layout): category fields follow it when the selector is drawn.
  const sel = cat?.categories.field
  const drawn = mode === "workspace" ? layoutView(schema, layout, unmasked) : { pinned: [] as string[], sections: portalView(schema, layout, unmasked) ?? [] }
  const selectorShown = sel !== undefined && (drawn.pinned.includes(sel) || drawn.sections.some((x) => x.fields.includes(sel)))
  // Only the fields whose rule depends on the category field follow the preview's category; any other rule never hides a field here.
  const hidden = new Set([...hiddenByRules(schema, selectorShown && sel ? { [sel]: cat!.selected } : {})].filter((k) => byKey.get(k)?.category))
  const visible = (k: string) => unmasked(k) && !hidden.has(k)
  const requiredNow = new Set(requiredNames(schema, cat?.categories, selectorShown ? cat!.selected : undefined))
  // Empty, disabled controls of the portal's own kinds: no placeholder and no value (the preview never holds a record).
  const control = (k: string) => {
    const f = byKey.get(k)!
    const id = `preview-control-${k}`
    const isSelector = cat !== undefined && k === sel
    const common = { id, disabled: !isSelector, className: "h-8 w-full min-w-0 rounded-lg border border-input bg-transparent px-2.5 text-sm" }
    const input =
      isSelector ? (
        <select {...common} value={cat!.selected} aria-label={f.title} onChange={(e) => cat!.onSelect(e.target.value)}>
          {cat!.choices.map((o) => (
            <option key={String(o.value)} value={String(o.value)}>
              {o.label}
            </option>
          ))}
        </select>
      ) : f.kind === "select" ? (
        <select {...common} defaultValue="" aria-label={f.title}>
          <option value="" />
        </select>
      ) : f.kind === "boolean" ? (
        <input id={id} type="checkbox" disabled className="size-5" />
      ) : f.kind === "date" ? (
        <input {...common} type="date" />
      ) : f.kind === "date-time" ? (
        <input {...common} type="datetime-local" />
      ) : f.kind === "number" || f.kind === "integer" ? (
        <input {...common} type="number" />
      ) : f.kind === "textarea" ? (
        <textarea {...common} className="min-h-16 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm" />
      ) : (
        <input {...common} type="text" />
      )
    return (
      <div key={k} className={f.kind === "boolean" ? "flex flex-row-reverse items-center justify-end gap-3 text-sm" : "flex flex-col gap-1 text-sm"} data-testid={`preview-${k}`}>
        <label htmlFor={id} className="font-medium">
          {f.title}
          {requiredNow.has(k) ? <span aria-hidden="true"> *</span> : null}
        </label>
        {input}
      </div>
    )
  }
  const hint = selectorShown && cat ? (
    <p role="note" data-testid="preview-category-hint" className="rounded-md border bg-muted p-2 text-sm text-muted-foreground">
      {t("admin.layout.previewingCategory", { category: cat.choices.find((o) => String(o.value) === cat.selected)?.label ?? cat.selected, field: byKey.get(sel!)!.title })}
    </p>
  ) : null
  if (mode === "workspace") {
    const v = layoutView(schema, layout, visible)
    return (
      <div className="flex flex-col gap-3 p-4" data-testid="preview-workspace">
        {hint}
        {v.pinned.length > 0 ? (
          <p className="flex flex-wrap gap-2 rounded-md bg-muted p-2 text-sm">
            <span className="font-medium">{t("admin.layout.pinnedPreview")}</span>
            {v.pinned.map((k) => (k === sel && cat ? control(k) : <span key={k}>{byKey.get(k)!.title}</span>))}
          </p>
        ) : null}
        {v.sections.map((s) => (
          <section key={s.key} className="flex flex-col gap-2">
            <h3 className="text-sm font-semibold">{s.key === "other" ? t("admin.layout.other") : s.title}</h3>
            {s.fields.map(control)}
          </section>
        ))}
      </div>
    )
  }
  const steps = portalView(schema, layout, visible) ?? []
  const n = Math.min(step, Math.max(0, steps.length - 1))
  const current = steps[n]
  return (
    <div className="flex flex-col gap-3 p-4" data-testid="preview-portal">
      {hint}
      {steps.length > 1 ? (
        <ol className="flex flex-wrap gap-3 text-sm" aria-label={t("admin.layout.previewSteps")}>
          {steps.map((s, i) => (
            <li key={s.key} {...(i === n ? { "aria-current": "step" as const } : {})} className={i === n ? "font-semibold" : "text-muted-foreground"}>
              {s.title}
            </li>
          ))}
        </ol>
      ) : null}
      {current ? current.fields.map(control) : <p className="text-sm text-muted-foreground">{t("admin.layout.previewEmpty")}</p>}
      {steps.length > 1 ? (
        <div className="flex justify-end gap-2">
          {n > 0 ? (
            <Button type="button" variant="outline" size="sm" onClick={() => setStep(n - 1)}>
              {t("admin.layout.previewBack")}
            </Button>
          ) : null}
          {n < steps.length - 1 ? (
            <Button type="button" size="sm" onClick={() => setStep(n + 1)}>
              {t("admin.layout.previewNext")}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

export function LayoutTab({ typeKey, version: opened, masked, locked, onReload, onDirty, onPublished, notice, onEdit }: { typeKey: string; version: EntityTypeVersion; masked: ReadonlySet<string>; locked: boolean; onReload: () => void; onDirty: (dirty: boolean) => void; onPublished: (saved: EntityTypeVersion) => void; notice: number | null; onEdit: () => void }) {
  // The whole version the tab opened with: the draft, the checks and the publish's If-Match all stay on it (the parent restarts the tab to move it).
  const [version] = React.useState(opened)
  const t = useT()
  const api = useApi()
  const key = useIdempotencyKey()
  // The tab reads `form_schema` (shared and category fields); the publish still sends `schema`, unchanged.
  const formSchema = React.useMemo(() => formSchemaOf(version as { form_schema?: unknown; schema?: unknown }) as Obj, [version])
  const categories = React.useMemo(() => parseCategories(version.categories), [version.categories])
  const catNames = React.useMemo((): CategoryNames | undefined => {
    if (!categories) return undefined
    const labels: Record<string, string> = {}
    for (const o of optionsOf((properties(formSchema)[categories.field] ?? {}) as JsonSchema) ?? []) labels[String(o.value)] = o.label
    return { required: Object.fromEntries(Object.entries(categories.items).map(([k, i]) => [k, i.required])), labels, fields: categoryFieldKeys(formSchema as JsonSchema, categories) }
  }, [categories, formSchema])
  const fields = React.useMemo(() => fieldsOf(formSchema, (version.fixed_columns ?? {}) as Obj, masked, catNames), [formSchema, version.fixed_columns, masked, catNames])
  const choices = React.useMemo(() => (categories ? categoryChoices(optionsOf((properties(formSchema)[categories.field] ?? {}) as JsonSchema) ?? [], categories) : []), [categories, formSchema])
  const [previewCat, setPreviewCat] = React.useState<string | undefined>(undefined)
  const previewCategory: PreviewCategory | undefined = categories && choices.length > 0 ? { categories, choices, selected: previewCat ?? String(choices[0]!.value), onSelect: setPreviewCat } : undefined
  const initial = React.useMemo(() => {
    const parsed = parseLayout(version.layout)
    return parsed ? fromWire({ format: 1, ...parsed } as never, fields) : startLayout(fields)
  }, [version.layout, fields])
  const [lay, setLay] = React.useState<Lay>(initial)
  const [mode, setMode] = React.useState<"portal" | "workspace">("portal")
  const [adding, setAdding] = React.useState<string | null>(null)
  const [renaming, setRenaming] = React.useState<{ key: string; title: string } | null>(null)
  const [refused, setRefused] = React.useState<{ byKey: Record<string, string>; top: string[] } | null>(null)
  const [publishing, setPublishing] = React.useState(false)
  const sectionName = React.useRef<HTMLInputElement>(null)
  React.useEffect(() => {
    if (adding === "") sectionName.current?.focus()
  }, [adding === null])
  const dirty = !sameLayout(lay, initial)
  useUnsavedWarning(dirty)
  React.useEffect(() => onDirty(dirty), [dirty])
  const problems = validate(lay, fields)
  const loose = unplaced(lay, fields)
  const hasLayout = version.layout !== null && version.layout !== undefined

  const apply = (next: Lay | null) => {
    if (!next) return
    setLay(normalise(next))
    setRefused(null)
    onEdit()
    key.renew()
  }
  const reset = () => {
    setLay(initial)
    setRefused(null)
    onEdit()
    key.renew()
  }
  const byKey = new Map(fields.map((f) => [f.key, f]))

  async function publish() {
    if (problems.length > 0 || publishing) return
    setPublishing(true)
    setRefused(null)
    const sent = lay
    try {
      // `categories` is left out of the request, which keeps the stored ones; so is everything but the layout.
      const d = definitionOf(version)
      const saved = await api.entityTypes.publish(typeKey, { definition: { schema: d.schema, fixed_columns: d.fixed_columns, states: d.states, layout: toWire(sent) } as never }, { version: version.version, idempotencyKey: key.current() })
      onPublished(saved)
    } catch (e) {
      key.refused(e)
      const p = problemOf(e)
      const out = { byKey: {} as Record<string, string>, top: [] as string[] }
      for (const f of p.fields) {
        const k = keyOfPointer(f.pointer, f.rule, sent)
        if (k && byKey.has(k)) out.byKey[k] = errorLine(f)
        else out.top.push(errorLine(f))
      }
      if (p.fields.length === 0) out.top.push(p.conflict ? t("admin.layout.stale") : p.detail)
      setRefused(out)
    } finally {
      setPublishing(false)
    }
  }

  const rows = (keys: string[], list: string[] | null, inPinned: boolean) =>
    keys.map((k) => <FieldRow key={k} t={t} f={byKey.get(k)!} lay={lay} list={list} sections={lay.sections} error={refused?.byKey[k] ?? problems.find((p) => p.key === k)?.message} apply={apply} fields={fields} inPinned={inPinned} />)

  return (
    <div className="flex flex-col gap-4" data-testid="layout-tab">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-lg font-semibold">{t("admin.layout.title")}</h2>
        <span className={tagClass}>{t("admin.versions.version", { n: version.version })}</span>
        {!hasLayout ? <span className={tagClass}>{t("admin.layout.noneYet")}</span> : null}
        <div className="ml-auto flex gap-2">
          <Button type="button" variant="outline" disabled={!dirty || publishing} onClick={reset}>
            {t("admin.layout.reset")}
          </Button>
          <Button type="button" disabled={!dirty || problems.length > 0 || publishing || locked} aria-describedby={problems.some((p) => !p.category) ? "layout-problems" : problems.length > 0 ? "category-blocked" : undefined} onClick={() => void publish()}>
            {t("admin.layout.publish")}
          </Button>
        </div>
      </div>
      <div role="status" aria-live="polite" data-testid="layout-status" className={notice !== null ? "rounded-md border bg-card p-3 text-sm" : "sr-only"}>
        {notice !== null ? t("admin.layout.published", { n: notice }) : ""}
      </div>
      {locked ? (
        <div role="status" data-testid="layout-locked" className="flex items-center gap-2 text-sm">
          <Button type="button" variant="outline" onClick={onReload}>
            {t("state.conflict.reload")}
          </Button>
        </div>
      ) : null}
      {refused ? <ErrorList testId="layout-refused" lines={refused.top.length > 0 ? refused.top : [t("admin.layout.refused")]} /> : null}
      {problems.some((p) => p.category) ? (
        <p role="alert" data-testid="category-blocked" className="rounded-md border border-destructive bg-destructive/5 p-3 text-sm text-destructive">
          {t("admin.layout.catBlocked", { n: problems.filter((p) => p.category).length })}
        </p>
      ) : null}
      {problems.some((p) => !p.category) ? (
        <ul id="layout-problems" data-testid="layout-problems" className="rounded-md border border-destructive/40 p-3 text-sm text-destructive">
          {problems.filter((p) => !p.category).map((p) => (
            <li key={p.pointer + p.message}>{p.message}</li>
          ))}
        </ul>
      ) : null}
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]">
        <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <h3 className="font-semibold">{t("admin.layout.structure")}</h3>
            <Button type="button" variant="outline" disabled={lay.sections.length >= MAX_SECTIONS} onClick={() => setAdding("")}>
              <PlusIcon aria-hidden="true" />
              {t("admin.layout.addSection")}
            </Button>
          </div>
          {adding !== null ? (
            <form
              className="flex items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                const next = addSection(lay, adding)
                if (next) {
                  apply(next)
                  setAdding(null)
                }
              }}
            >
              <label className="flex-1 text-sm">
                <span className="sr-only">{t("admin.layout.sectionTitle")}</span>
                <input ref={sectionName} className={inputClass} value={adding} maxLength={80} placeholder={t("admin.layout.sectionTitle")} onChange={(e) => setAdding(e.target.value)} />
              </label>
              <Button type="submit" disabled={!adding.trim()}>
                {t("admin.layout.add")}
              </Button>
              <Button type="button" variant="outline" onClick={() => setAdding(null)}>
                {t("admin.layout.cancel")}
              </Button>
            </form>
          ) : null}

          <section aria-labelledby="layout-pinned" data-testid="pinned" className="rounded-md border">
            <h4 id="layout-pinned" className="flex items-center gap-2 bg-muted/40 px-3 py-2 text-sm font-semibold">
              <PinIcon aria-hidden="true" className="size-4" />
              {t("admin.layout.pinned", { n: lay.pinned.length, max: MAX_PINNED })}
            </h4>
            {lay.pinned.length === 0 ? <p className="px-3 py-2 text-sm text-muted-foreground">{t("admin.layout.pinnedEmpty")}</p> : <ul>{rows(lay.pinned, lay.pinned, true)}</ul>}
          </section>

          {lay.sections.map((s, i) => {
            const stepNo = lay.portal.steps.indexOf(s.key) + 1
            return (
              <section key={s.key} aria-labelledby={`layout-sec-${s.key}`} data-testid={`section-${s.key}`} className="rounded-md border">
                <div className="flex flex-col gap-2 bg-muted/40 px-3 py-2">
                  <div className="flex flex-wrap items-center gap-2">
                    {renaming?.key === s.key ? (
                      <form
                        className="flex items-center gap-2"
                        onSubmit={(e) => {
                          e.preventDefault()
                          const next = renameSection(lay, s.key, renaming.title)
                          if (next) {
                            apply(next)
                            setRenaming(null)
                          }
                        }}
                      >
                        <label className="text-sm">
                          <span className="sr-only">{t("admin.layout.sectionTitle")}</span>
                          <input autoFocus className={inputClass} value={renaming.title} maxLength={80} onChange={(e) => setRenaming({ key: s.key, title: e.target.value })} />
                        </label>
                        <Button type="submit" size="sm" disabled={!renaming.title.trim()}>
                          {t("admin.layout.save")}
                        </Button>
                        <Button type="button" size="sm" variant="outline" onClick={() => setRenaming(null)}>
                          {t("admin.layout.cancel")}
                        </Button>
                      </form>
                    ) : (
                      <h4 id={`layout-sec-${s.key}`} className="font-semibold">
                        {s.title}
                      </h4>
                    )}
                    {stepNo > 0 ? <span className={tagClass}>{t("admin.layout.portalStep", { n: stepNo })}</span> : null}
                    <code className="text-xs text-muted-foreground">{t("admin.layout.keyIs", { key: s.key })}</code>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <label className="flex items-center gap-2 text-sm">
                      <input type="checkbox" className="size-4" checked={stepNo > 0} onChange={(e) => apply(setStep(lay, s.key, e.target.checked))} />
                      {t("admin.layout.includeStep")}
                    </label>
                    <Button type="button" variant="outline" className={btn} aria-label={t("admin.layout.renameLabel", { title: s.title })} onClick={() => setRenaming({ key: s.key, title: s.title })}>
                      {t("admin.layout.rename")}
                    </Button>
                    <Button type="button" variant="outline" className={`${btn} text-destructive`} aria-label={t("admin.layout.removeLabel", { title: s.title })} onClick={() => apply(removeSection(lay, s.key))}>
                      {t("admin.layout.remove")}
                    </Button>
                    <Button type="button" variant="outline" className={btn} disabled={i === 0} aria-label={t("admin.layout.sectionUpLabel", { title: s.title })} onClick={() => apply(moveSection(lay, s.key, -1))}>
                      <ArrowUpIcon aria-hidden="true" />
                      {t("admin.layout.up")}
                    </Button>
                    <Button type="button" variant="outline" className={btn} disabled={i === lay.sections.length - 1} aria-label={t("admin.layout.sectionDownLabel", { title: s.title })} onClick={() => apply(moveSection(lay, s.key, 1))}>
                      <ArrowDownIcon aria-hidden="true" />
                      {t("admin.layout.down")}
                    </Button>
                  </div>
                </div>
                {s.fields.length === 0 ? <p className="px-3 py-2 text-sm text-muted-foreground">{t("admin.layout.sectionEmpty")}</p> : <ul>{rows(s.fields, s.fields, false)}</ul>}
              </section>
            )
          })}

          <section aria-labelledby="layout-other" data-testid="section-other" className="rounded-md border">
            <h4 id="layout-other" className="bg-muted/40 px-3 py-2 text-sm font-semibold">
              {t("admin.layout.otherUnplaced")}
            </h4>
            {loose.length === 0 ? <p className="px-3 py-2 text-sm text-muted-foreground">{t("admin.layout.otherEmpty")}</p> : <ul>{rows(loose.map((f) => f.key), null, false)}</ul>}
          </section>
        </div>

        <section aria-labelledby="layout-preview" className="self-start rounded-md border" data-testid="preview">
          <div className="flex items-center justify-between border-b bg-muted/40 px-3 py-2">
            <h3 id="layout-preview" className="font-semibold">
              {t("admin.layout.preview")}
            </h3>
            <div role="group" aria-label={t("admin.layout.preview")} className="flex overflow-hidden rounded-md border">
              {(["portal", "workspace"] as const).map((m) => (
                <button key={m} type="button" aria-pressed={mode === m} className={`px-3 py-1 text-sm ${mode === m ? "bg-accent font-semibold" : "bg-card"}`} onClick={() => setMode(m)}>
                  {t(`admin.layout.mode.${m}`)}
                </button>
              ))}
            </div>
          </div>
          <Preview key={mode + lay.portal.steps.join(",")} t={t} lay={lay} fields={fields} schema={formSchema} mode={mode} cat={previewCategory} />
        </section>
      </div>
    </div>
  )
}
