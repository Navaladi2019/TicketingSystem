// The entity type's Categories tab (S61): choose the drop-down that holds the category, give its values their own fields,
// require and retire them, and publish all of it as one new version (ADR-015). Every control is an edit of the draft;
// nothing changes until Publish.
import * as React from "react"
import { Link, useBlocker } from "@tanstack/react-router"
import { NavaProblem, type EntityTypeVersion } from "@nava/sdk"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"
import { LockIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { useT, type Translate } from "~/i18n/i18n"
import { AddField, FieldRow } from "./DefinitionEditor"
import { ErrorList, errorLine, inputClass, problemOf, tagClass, useIdempotencyKey, useUnsavedWarning } from "./common"
import {
  addCategory, addCategoryField, bringBack, canRequire, categoryNameProblem, chooseSelector, compatOf, definitionOfField, draftFrom,
  editCategoryField, fieldKeyProblem, isLocked, isPublishedCategory, isPublishedField, isPublishedValue, itemOf,
  MAX_CATEGORIES, placeOf, publishBody, removeCategory, removeCategoryField, retire, selectorCandidates, setCategoryRequired,
  setLocked, setUpCount, usedIn, valuesOf, type CategoryDraft,
} from "./categories"
import { kindOf, properties, TAGS, type ApiFieldError, type Obj } from "./model"

const NOTE = "rounded-md border bg-muted p-3 text-sm"
const DANGER = "rounded-md border border-destructive/40 p-3 text-sm text-destructive"

const titleOf = (name: string, p: Obj | undefined) => (typeof p?.title === "string" && p.title ? p.title : name)

interface Refusal {
  /** Messages per category, and per `category/field`. */
  categories: Record<string, string[]>
  fields: Record<string, string[]>
  top: string[]
  notEnabled: boolean
  /** Required category fields the portal layout doesn't place. */
  layout: string[]
}

// The maps are keyed by the admin's category names: without a prototype, "constructor" is just another name.
const noRefusal = (): Refusal => ({ categories: Object.create(null), fields: Object.create(null), top: [], notEnabled: false, layout: [] })

/** A refused publish, with the screen's own words for the codes it knows; other rules show as the field editor shows them. */
function refusalOf(e: unknown, d: CategoryDraft, t: Translate): Refusal {
  const p = problemOf(e)
  const code = e instanceof NavaProblem ? e.code : ""
  const out = noRefusal()
  if (code === "categories_not_enabled") return { ...out, notEnabled: true }
  if (code === "invalid_layout") {
    const layout = p.fields.flatMap((f) => (f.pointer === "/definition/layout/portal/fields" && f.rule?.startsWith("required:") ? [f.rule.slice("required:".length)] : []))
    const category = layout.filter((k) => isPublishedField(d, k))
    return category.length > 0 ? { ...out, layout: category } : { ...out, top: [p.detail] }
  }
  const byCode = code === "index_quota_exceeded" ? "admin.categories.error.quota" : code === "schema_breaking_change" ? "admin.categories.error.breaking" : null
  let explained = byCode !== null
  for (const f of p.fields as ApiFieldError[]) {
    const at = placeOf(f, d)
    let line = byCode ? t(byCode) : errorLine(f)
    if (f.rule === "category_field_conflict" && at?.field !== undefined) {
      // Two causes (ADR-015 D2): a shared field's name, or another category's different definition.
      line = t(Object.hasOwn(properties(d.schema), at.field) ? "admin.categories.field.shared" : "admin.categories.error.conflict", { key: at.field })
      explained = true
    }
    if (!at) out.top.push(line)
    else if (at.field === undefined) (out.categories[at.category] ??= []).push(line)
    else (out.fields[`${at.category}/${at.field}`] ??= []).push(line)
  }
  if (p.fields.length === 0) out.top.push(byCode ? t(byCode) : p.detail)
  // Anything else (a 403, a 500, a lost connection) reads as in the field editor: the server's text at the top.
  else if (!explained) out.top.unshift(p.detail)
  out.top = [...new Set(out.top)]
  return out
}

function SelectorCard({ typeKey, base, draft, onChange }: { typeKey: string; base: CategoryDraft; draft: CategoryDraft; onChange: (d: CategoryDraft) => void }) {
  const t = useT()
  const published = base.categories !== null
  const field = draft.categories?.field ?? ""
  const label = (k: string) => titleOf(k, properties(draft.schema)[k] as Obj | undefined)
  const locked = isLocked(draft)
  const [before, after] = t("admin.categories.maskHint", { selector: field ? label(field) : "", link: "\u0000" }).split("\u0000")
  return (
    <div className="grid gap-4 rounded-md border p-4 md:grid-cols-2">
      <div className="flex flex-col gap-2 text-sm">
        {published ? (
          <>
            <span className="font-medium">{t("admin.categories.selector")}</span>
            <p className="flex items-center gap-2">
              <LockIcon className="size-4" aria-hidden="true" />
              <span className="font-medium">{label(field)}</span>
              <code className="text-xs text-muted-foreground">({field})</code>
              <span className={tagClass}>{t("admin.categories.fixed")}</span>
            </p>
            <p className="text-muted-foreground">{t("admin.categories.selectorLocked")}</p>
          </>
        ) : (
          <>
            <label className="flex flex-col gap-1 font-medium">
              {t("admin.categories.selector")}
              <select className={inputClass} value={field} aria-describedby="selector-help" onChange={(e) => onChange(chooseSelector(base, e.target.value))}>
                <option value="">{t("admin.categories.selectorPick")}</option>
                {selectorCandidates(base).map((k) => (
                  <option key={k} value={k}>
                    {t("admin.mask.option", { title: label(k), key: k })}
                  </option>
                ))}
              </select>
            </label>
            <p id="selector-help" className="text-muted-foreground">
              {t("admin.categories.selectorHelp")}
            </p>
          </>
        )}
      </div>
      {field ? (
        <div className="flex items-start gap-3 text-sm">
          <button
            type="button"
            role="switch"
            aria-checked={!locked}
            aria-labelledby="lock-label"
            aria-describedby="lock-help"
            className={`flex h-6 w-11 shrink-0 items-center rounded-full border p-0.5 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 ${locked ? "justify-start bg-muted" : "justify-end bg-primary"}`}
            onClick={() => onChange(setLocked(draft, !locked))}
          >
            <span className="size-4 rounded-full border bg-background" />
          </button>
          <div className="flex flex-col gap-1">
            <span id="lock-label" className="font-medium">
              {t("admin.categories.lockSwitch")}
            </span>
            <div id="lock-help" className="flex flex-col gap-1 text-muted-foreground">
              {locked ? <p>{t("admin.categories.lockHelp")}</p> : null}
              <p>
                {before}
                <Link to="/admin/types/$key/access" params={{ key: typeKey }} className="underline">
                  {t("admin.type.access")}
                </Link>
                {after}
              </p>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  )
}

function Rail({ base, draft, selected, hasError, onSelect, onAdd }: { base: CategoryDraft; draft: CategoryDraft; selected: string; hasError: (c: string) => boolean; onSelect: (c: string) => void; onAdd: (name: string) => void }) {
  const t = useT()
  const [name, setName] = React.useState("")
  const [tried, setTried] = React.useState(false)
  const count = setUpCount(draft)
  const full = count >= MAX_CATEGORIES
  const why = categoryNameProblem(draft, name)
  // An empty name is only worth saying once Add was tried; a clash shows as it is typed.
  const message = why === "taken" ? t("admin.categories.duplicate", { name: name.trim() }) : why === "empty" && tried ? t("admin.categories.empty") : ""
  return (
    <section aria-label={t("admin.categories.title")} className="flex flex-col gap-2 self-start rounded-md border p-3">
      <div className="flex justify-between gap-2 text-sm">
        <h2 className="font-semibold">{t("admin.categories.title")}</h2>
        <span data-testid="category-count">{t(base.categories ? "admin.categories.count" : "admin.categories.countSetup", { count })}</span>
      </div>
      <ul className="flex max-h-96 flex-col gap-1 overflow-y-auto p-1">
        {valuesOf(draft).map((v) => {
          const item = itemOf(draft, v)
          return (
            <li key={v}>
              <button
                type="button"
                aria-current={v === selected ? "true" : undefined}
                className={`flex w-full items-center gap-2 rounded-md border p-2 text-left text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 ${v === selected ? "border-primary bg-muted" : "border-transparent"}`}
                onClick={() => onSelect(v)}
              >
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="font-medium break-words">{v}</span>
                  <span className="text-muted-foreground">{item ? t("admin.categories.fieldCount", { n: Object.keys(item.properties).length }) : t("admin.categories.sharedOnly")}</span>
                </span>
                {item?.retired ? <span className={tagClass}>{t("admin.categories.retired")}</span> : null}
                {item && !isPublishedCategory(base, v) ? <span className={tagClass}>{t("admin.categories.new")}</span> : null}
                {hasError(v) ? (
                  <>
                    <span className="size-2 rounded-full bg-destructive" aria-hidden="true" />
                    <span className="sr-only">{t("admin.categories.hasError")}</span>
                  </>
                ) : null}
              </button>
            </li>
          )
        })}
      </ul>
      <form
        className="flex flex-col gap-2 border-t pt-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (full) return
          if (why !== null) return setTried(true)
          onAdd(name.trim())
          setName("")
          setTried(false)
        }}
      >
        <input
          aria-label={t("admin.categories.add")}
          placeholder={t("admin.categories.add")}
          className={inputClass}
          value={name}
          disabled={full}
          aria-invalid={message !== ""}
          aria-describedby={full ? "category-limit" : "category-name-error"}
          onChange={(e) => {
            setName(e.target.value)
            setTried(false)
          }}
        />
        <span id="category-name-error" role={message ? "alert" : undefined} className="text-sm text-destructive">
          {message}
        </span>
        <Button type="submit" variant="outline" disabled={full}>
          {t("admin.categories.add")}
        </Button>
        {full ? (
          <p id="category-limit" className="text-sm text-muted-foreground">
            {t("admin.categories.limit")}
          </p>
        ) : null}
      </form>
    </section>
  )
}

function CategoryField({ base, draft, category, name, errors, onChange }: { base: CategoryDraft; draft: CategoryDraft; category: string; name: string; errors: string[]; onChange: (d: CategoryDraft) => void }) {
  const t = useT()
  const item = itemOf(draft, category)!
  const p = item.properties[name] as Obj
  const required = item.required?.includes(name) === true
  // Published in any category fixes the choices; published in this one is what existing tickets hold.
  const anywhere = isPublishedField(base, name)
  const published = Object.hasOwn(itemOf(base, category)?.properties ?? {}, name)
  const others = usedIn(draft, name, category)
  const fillable = canRequire(p)
  const kept = anywhere && kindOf(p) === "choice" ? (definitionOfField(base, name)!.enum as string[]) : undefined
  const turnedOn = published && required && itemOf(base, category)?.required?.includes(name) !== true
  const requiredNote = !fillable ? (
    required ? (
      <p className={DANGER}>{t("admin.categories.field.requiredStuck")}</p>
    ) : (
      <p className="text-muted-foreground">{t(kindOf(p) === "datetime" ? "admin.categories.field.noDateTime" : "admin.categories.field.noType")}</p>
    )
  ) : turnedOn || others.length > 0 ? (
    <div className="flex flex-col gap-1">
      {others.length > 0 ? <p className="text-muted-foreground">{t("admin.categories.field.requiredPer")}</p> : null}
      {turnedOn ? <p className={NOTE}>{t("admin.categories.field.requiredOn")}</p> : null}
    </div>
  ) : null
  return (
    <FieldRow
      name={name}
      p={p}
      errors={errors}
      required={required}
      tags={TAGS.filter((x) => x === "x-nava-filterable")}
      withDefault={false}
      keptChoices={kept}
      requiredDisabled={!fillable && !required}
      requiredNote={requiredNote}
      headerTags={others.length > 0 ? <span className={tagClass}>{t("admin.categories.field.sharedTag")}</span> : null}
      notice={others.length > 0 ? <p className={NOTE}>{t("admin.categories.field.alsoUsed", { categories: others.join(", "), count: others.length })}</p> : null}
      footer={
        published ? (
          t(!fillable && !required ? "admin.categories.field.publishedNoteShort" : "admin.categories.field.publishedNote")
        ) : (
          <Button type="button" variant="outline" onClick={() => onChange(removeCategoryField(draft, base, category, name))}>
            {t("admin.categories.field.remove", { name })}
          </Button>
        )
      }
      onEdit={(e) => onChange(editCategoryField(draft, name, e))}
      onRequired={(on) => onChange(setCategoryRequired(draft, category, name, on))}
    />
  )
}

function Panel({ base, draft, category, refusal, onChange }: { base: CategoryDraft; draft: CategoryDraft; category: string; refusal: Refusal; onChange: (d: CategoryDraft) => void }) {
  const t = useT()
  const item = itemOf(draft, category)
  const published = isPublishedCategory(base, category)
  // A value without an item gets one with its first field or its retirement: that would be the 51st.
  const full = !item && setUpCount(draft) >= MAX_CATEGORIES
  const badge = item?.retired ? "retired" : published ? "published" : item ? "new" : "sharedOnly"
  const fields = Object.keys(item?.properties ?? {})
  return (
    <section aria-label={category} className="flex min-w-0 flex-col gap-3 rounded-md border p-4" data-testid="category-panel">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-lg font-semibold break-words">{category}</h2>
        <span className={tagClass}>{t(`admin.categories.${badge}`)}</span>
        <div className="ml-auto flex gap-2">
          {!isPublishedValue(base, draft, category) ? (
            // Never on a ticket yet: it can only be removed, so there is nothing to retire.
            <Button type="button" variant="outline" aria-label={t("admin.categories.removeNamed", { name: category })} onClick={() => onChange(removeCategory(draft, category))}>
              {t("admin.categories.remove")}
            </Button>
          ) : item?.retired ? (
            <Button type="button" variant="outline" aria-label={t("admin.categories.bringBackNamed", { name: category })} onClick={() => onChange(bringBack(draft, category))}>
              {t("admin.categories.bringBack")}
            </Button>
          ) : (
            <Button type="button" variant="outline" disabled={full} aria-label={t("admin.categories.retireNamed", { name: category })} onClick={() => onChange(retire(draft, category))}>
              {t("admin.categories.retire")}
            </Button>
          )}
        </div>
      </div>
      <ErrorList testId="category-errors" lines={refusal.categories[category] ?? []} />
      {item?.retired ? <p className={NOTE}>{t("admin.categories.retiredBanner", { name: category })}</p> : null}
      {published && !item?.retired ? <p className={NOTE}>{t("admin.categories.publishedNote")}</p> : null}
      {full ? <p className="text-sm text-muted-foreground">{t("admin.categories.limit")}</p> : null}
      {fields.length === 0 ? (
        <>
          <p className="text-sm">{t("admin.categories.setupHint")}</p>
          <p className="rounded-md border border-dashed p-4 text-center text-sm text-muted-foreground">{t("admin.categories.noFields", { name: category })}</p>
        </>
      ) : (
        <ul className="flex flex-col gap-2" aria-label={t("admin.fields.title")}>
          {fields.map((f) => (
            <CategoryField key={`${category}/${f}`} base={base} draft={draft} category={category} name={f} errors={refusal.fields[`${category}/${f}`] ?? []} onChange={onChange} />
          ))}
        </ul>
      )}
      <AddField
        key={category}
        disabled={full}
        problem={(k) => {
          const why = fieldKeyProblem(draft, category, k)
          if (why === "shared") return t("admin.categories.field.shared", { key: k })
          return why === "pattern" ? t("admin.field.keyPattern") : why === "taken" ? t("admin.field.keyTaken") : ""
        }}
        reuse={(k) => {
          const other = usedIn(draft, k, category)[0]
          if (other === undefined) return null
          const kind = kindOf(definitionOfField(draft, k)!)
          return t("admin.categories.field.reuse", { category: other, kind: t(kind ? `admin.kind.${kind}` : "admin.kind.other") })
        }}
        onAdd={(k, kind, choices) => onChange(addCategoryField(draft, category, k, kind, choices))}
      />
    </section>
  )
}

interface Props {
  typeKey: string
  /** The version the tab mounted with: the `If-Match` one. A refetch never replaces it. */
  version: EntityTypeVersion
  /** "Load the latest version": discards the draft once the newest version has been read. */
  onReload: () => void
  /** Discards the draft and starts again from the version the publish returned. */
  onDirty: (dirty: boolean) => void
  onPublished: (version: EntityTypeVersion) => void
}

export function CategoriesTab({ typeKey, version, onReload, onDirty, onPublished }: Props) {
  const t = useT()
  const api = useApi()
  const [v] = React.useState(version)
  const [base] = React.useState(() => draftFrom(version))
  const [draft, setDraft] = React.useState(base)
  const [picked, setPicked] = React.useState<string | null>(null)
  const [busy, setBusy] = React.useState(false)
  const [conflict, setConflict] = React.useState(false)
  const [refusal, setRefusal] = React.useState<Refusal>(noRefusal)
  const key = useIdempotencyKey()
  const dirty = JSON.stringify(draft) !== JSON.stringify(base)
  useUnsavedWarning(dirty)
  React.useEffect(() => onDirty(dirty), [dirty])
  // In-app links would drop the draft without a word. Read at the moment of leaving: a publish clears it first.
  const unsent = React.useRef(dirty)
  const published = React.useRef(false)
  unsent.current = dirty
  const blocker = useBlocker({ shouldBlockFn: () => unsent.current && !published.current, enableBeforeUnload: false, withResolver: true })

  const change = (next: CategoryDraft) => {
    key.renew()
    setDraft(next)
  }

  if (base.categories === null && selectorCandidates(base).length === 0) {
    return (
      <div className="flex flex-col items-start gap-2 rounded-md border p-4" data-testid="categories-no-selector">
        <h2 className="text-lg font-semibold">{t("admin.categories.none.title")}</h2>
        <p className="text-sm">{t("admin.categories.none.body")}</p>
        <Button variant="outline" render={<Link to="/admin/types/$key/edit" params={{ key: typeKey }} />}>
          {t("admin.categories.none.link")}
        </Button>
      </div>
    )
  }

  const values = valuesOf(draft)
  const selected = picked !== null && values.includes(picked) ? picked : (values[0] ?? "")
  const reason = !draft.categories ? "needSelector" : base.categories === null && setUpCount(draft) === 0 ? "needCategory" : null
  const hasError = (c: string) => Object.hasOwn(refusal.categories, c) || Object.keys(refusal.fields).some((k) => k.startsWith(`${c}/`))

  async function publish() {
    setBusy(true)
    setRefusal(noRefusal())
    try {
      const next = await api.entityTypes.publish(typeKey, { definition: publishBody(draft) }, { version: v.version, idempotencyKey: key.current() })
      published.current = true
      onPublished(next)
    } catch (e) {
      key.refused(e)
      if (problemOf(e).conflict) setConflict(true)
      else {
        const next = refusalOf(e, draft, t)
        setRefusal(next)
        const first = Object.keys(next.categories)[0] ?? Object.keys(next.fields)[0]?.split("/")[0]
        if (first !== undefined) setPicked(first)
      }
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-4" data-testid="categories-tab">
      {conflict ? (
        <div role="alert" data-testid="conflict" className="flex flex-col gap-2 rounded-md border border-destructive/40 p-3">
          <p>{t("admin.conflict.body")}</p>
          <Button type="button" variant="outline" className="self-start" onClick={onReload}>
            {t("state.conflict.reload")}
          </Button>
        </div>
      ) : null}
      {refusal.notEnabled ? (
        <div role="alert" data-testid="publish-errors" className={DANGER}>
          <p className="font-medium">{t("admin.categories.error.notEnabledTitle")}</p>
          <p>{t("admin.categories.error.notEnabled")}</p>
        </div>
      ) : null}
      {refusal.layout.length > 0 ? (
        <div role="alert" data-testid="publish-errors" className={DANGER}>
          <p className="font-medium">{t("admin.categories.error.layoutTitle")}</p>
          {refusal.layout.map((k) => (
            <p key={k}>{t("admin.categories.error.layoutLead", { field: titleOf(k, definitionOfField(draft, k)) })}</p>
          ))}
          <ol className="list-decimal pl-5">
            <li>{t("admin.categories.error.layout1")}</li>
            <li>{t("admin.categories.error.layout2")}</li>
            <li>{t("admin.categories.error.layout3")}</li>
          </ol>
        </div>
      ) : null}
      <ErrorList testId="publish-errors" lines={refusal.top} />
      <SelectorCard typeKey={typeKey} base={base} draft={draft} onChange={change} />
      {draft.categories ? (
        <div className="grid gap-4 md:grid-cols-[16rem_1fr]">
          <Rail
            base={base}
            draft={draft}
            selected={selected}
            hasError={hasError}
            onSelect={setPicked}
            onAdd={(name) => {
              change(addCategory(draft, name))
              setPicked(name)
            }}
          />
          {selected ? <Panel base={base} draft={draft} category={selected} refusal={refusal} onChange={change} /> : null}
        </div>
      ) : null}
      <div className="flex flex-wrap items-center gap-3 border-t pt-3">
        {reason ? (
          <p id="publish-reason" role="status" className="text-sm">
            {t(`admin.categories.${reason}`)}
          </p>
        ) : (
          <p role="status" data-testid="compat" className="text-sm">
            {t(`admin.compat.${compatOf(base, draft)}`)}
          </p>
        )}
        <Button type="button" className="ml-auto" disabled={busy || reason !== null} aria-describedby={reason ? "publish-reason" : undefined} onClick={() => void publish()}>
          {t("admin.edit.publish")}
        </Button>
      </div>
      <Dialog open={blocker.status === "blocked"} onOpenChange={(open) => (open ? undefined : blocker.reset?.())}>
        <DialogContent data-testid="leave-dialog" className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("admin.categories.leave.title")}</DialogTitle>
            <DialogDescription>{t("admin.categories.leave.body")}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => blocker.proceed?.()}>
              {t("admin.categories.leave.leave")}
            </Button>
            <Button onClick={() => blocker.reset?.()}>{t("admin.categories.leave.stay")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
