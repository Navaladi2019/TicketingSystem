// The raise form of the console and the support page (TICK-1538 moved it here), drawn from an entity type's JSON Schema by @nava/forms-core (ADR-013 D1): which control
// a property gets, its options, and the SHOW/HIDE rules. Only properties the caller may write are offered.
import * as React from "react"
import { categoryChoices, categoryFieldKeys, fieldKind, isRecord, hiddenByRules, optionsOf, parseRule, portalView, requiredNames, ruleVisible, unsupportedRequired, type Categories, type JsonSchema, type Kind, type Layout, type Scalar } from "@nava/forms-core"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { instantToZonedText, zonedTextToInstant } from "./time"

/** The catalog ids the form asks its app for: each app's own copy. */
export type FormMessageId =
  | `form.${"choose" | "required" | "invalid" | "requiredMark"}`
  | `form.category.${"blocked" | "blockedHidden" | "shown" | "hidden"}`
  | "time.zoneCaption"
  | `portal.raise.${"submit" | "submitting" | "cancel" | "back" | "next" | "steps" | "stepOf" | "errors" | "failed"}`
  | `${"portal" | "workspace"}.raise.${"refused.banner"}`
  | `${"portal" | "workspace"}.raise.refused.${"reset" | "optional"}`
  | `workspace.raise.refused.${"groupReset" | "groupOptional"}`

export type FormTranslate = (id: FormMessageId, values?: Record<string, string | number>) => string

interface FormEnv {
  t: FormTranslate
  zone: string
  /** The prefix of every control's id, so an error summary can point at it. */
  uid: string
  /** While submitting: text read-only, choices disabled. */
  locked: boolean
}

const FormContext = React.createContext<FormEnv | null>(null)
const useForm = () => React.useContext(FormContext)!
const idOf = (uid: string, pointer: string) => `${uid}-${pointer.replace(/\//g, "-")}`

export type Values = Record<string, unknown>

interface Field {
  key: string
  schema: JsonSchema
  kind: Kind
  label: string
  required: boolean
  /** Readable but not writable (a type with categories): drawn disabled, never blocks the save. */
  disabled?: boolean
}

export const labelOfProperty = (key: string, schema: JsonSchema): string => (typeof schema.title === "string" && schema.title.trim() !== "" ? schema.title : key)

/** The fields of an object schema, in schema order, limited to `writable` (undefined = all) and to kinds the form can draw. */
export interface GroupChoice {
  id: string
  path: string
}

/** The property the platform maps to the record's assignment group (the one a caller may set only to a group of their own). */
export const ASSIGNMENT_GROUP = "assignment_group"

export function fieldsOf(schema: JsonSchema, depth: 0 | 1, writable?: readonly string[], groups?: readonly GroupChoice[]): Field[] {
  const props = isRecord(schema.properties) ? schema.properties : {}
  const required = Array.isArray(schema.required) ? schema.required : []
  const out: Field[] = []
  for (const [key, raw] of Object.entries(props)) {
    if (!isRecord(raw) || raw.readOnly === true) continue
    // With `groups` the assignment group is offered as a choice of the caller's own groups, never as a typed id.
    if (depth === 0 && groups && key === ASSIGNMENT_GROUP && writable?.includes(key)) {
      const choice = { ...raw, oneOf: groups.map((g) => ({ const: g.id, title: g.path.replace(/^\/+/, "") })) }
      delete (choice as Record<string, unknown>).enum
      out.push({ key, schema: choice, kind: "select", label: labelOfProperty(key, raw), required: required.includes(key) })
      continue
    }
    // An optional reference to a person or group (Requester, Assignee, Assignment group) is set by the platform, not typed as a UUID.
    if (raw.format === "uuid" && !required.includes(key)) continue
    if (depth === 0 && writable && !writable.includes(key)) continue
    const kind = fieldKind(raw, depth)
    if (kind === "unsupported") continue
    out.push({ key, schema: raw, kind, label: labelOfProperty(key, raw), required: required.includes(key) })
  }
  return out
}

/** True when a required property of the schema is one the form cannot draw (the form would never validate). */
export function hasUnsupportedRequired(schema: JsonSchema, writable?: readonly string[], groups?: readonly GroupChoice[]): boolean {
  const missing = unsupportedRequired(schema, 0, "")
  const drawn = new Set(fieldsOf(schema, 0, writable, groups).map((f) => f.key))
  const required = Array.isArray(schema.required) ? schema.required.filter((r): r is string => typeof r === "string") : []
  return missing.length > 0 || required.some((r) => !drawn.has(r) && (!writable || writable.includes(r)))
}

/**
 * The fields the chosen category requires that this form can't fill in (ADR-015 D4): a `uuid`, a read-only field, or a
 * kind it can't draw. A required field the person may not write is left to the server, as before.
 */
export function categoryBlockers(schema: JsonSchema, categories: Categories, selected: unknown, readable: readonly string[], writable?: readonly string[]): string[] {
  // A category the person may not read is not on the form: a message would name its value.
  if (!readable.includes(categories.field)) return []
  const item = typeof selected === "string" && Object.hasOwn(categories.items, selected) ? categories.items[selected] : undefined
  const props = isRecord(schema.properties) ? schema.properties : {}
  return (item?.required ?? []).filter((k) => {
    // The server refuses a save without it, and the form never draws what the person may not read.
    if (!readable.includes(k)) return true
    if (writable && !writable.includes(k)) return false
    const p = props[k]
    if (!isRecord(p) || p.readOnly === true || p.format === "uuid") return true
    return unsupportedRequired({ properties: { [k]: p }, required: [k] }, 0, "").length > 0
  })
}

/** Every field a type with categories can draw. The caller's own groups are offered only for a writable assignment group. */
function categoryCandidates(schema: JsonSchema, writable: readonly string[] | undefined, groups?: readonly GroupChoice[]): Field[] {
  const all = groups && writable?.includes(ASSIGNMENT_GROUP) && isRecord(schema.properties) ? Object.keys(schema.properties) : undefined
  return fieldsOf(schema, 0, all, groups)
}

/**
 * The fields of a type with categories (ADR-015 D11): readable ones only, those not writable drawn disabled, the
 * required marks and the selector's choices following the selected category, category fields after the shared ones.
 */
export function categoryFieldsOf(schema: JsonSchema, categories: Categories, readable: readonly string[], writable: readonly string[] | undefined, selected: unknown, groups?: readonly GroupChoice[]): Field[] {
  const all = categoryCandidates(schema, writable, groups)
  const own = requiredNames(schema, categories, selected)
  const cat = categoryFieldKeys(schema, categories)
  const drawn = all
    .filter((f) => readable.includes(f.key))
    .map((f): Field => {
      let out: Field = { ...f, required: own.includes(f.key), ...(writable && !writable.includes(f.key) ? { disabled: true } : {}) }
      if (f.key === categories.field) {
        const opts = categoryChoices(optionsOf(f.schema) ?? [], categories)
        const { enum: _drop, ...rest } = f.schema
        out = { ...out, schema: { ...rest, oneOf: opts.map((o) => ({ const: o.value, title: o.label })) } }
      }
      return out
    })
  return [...drawn.filter((f) => !cat.has(f.key)), ...drawn.filter((f) => cat.has(f.key))]
}

const isEmpty = (v: unknown) => v === undefined || v === null || v === ""

/**
 * A value as the widget reads it: a number is a number (text that is not one stays text), an untouched checkbox is
 * false. Rules, required checks and the request body all use this, so the portal and the widget agree.
 */
function normalized(f: Field, v: unknown): unknown {
  if (f.kind === "boolean") return v === true
  if ((f.kind === "number" || f.kind === "integer") && typeof v === "string" && v !== "") {
    const n = Number(v)
    return Number.isNaN(n) ? v : n
  }
  return v
}

/** Whether `field` shows: its rule is read against the sibling's normalized value (same object level). */
function visible(field: Field, siblings: Field[], values: Values): boolean {
  const rule = parseRule(field.schema)
  if (!rule) return true
  const src = siblings.find((f) => f.key === rule.when.field)
  const v = values[rule.when.field]
  return ruleVisible(rule, src ? normalized(src, v) : v)
}

/**
 * The starting values: each property's `default`, nested objects included (as the widget does). A date-time default
 * (an instant) becomes the wall-clock text of `zone`, because the form keeps what the person sees and types.
 */
export function defaultsOf(fields: Field[], zone: string): Values {
  const out: Values = {}
  for (const f of fields) {
    if (f.kind === "object") {
      const inner = defaultsOf(fieldsOf(f.schema, 1), zone)
      if (Object.keys(inner).length > 0) out[f.key] = inner
    } else if (f.schema.default !== undefined) {
      out[f.key] = f.kind === "date-time" && typeof f.schema.default === "string" ? instantToZonedText(f.schema.default, zone) : f.schema.default
    }
  }
  return out
}

/**
 * The request body for the values: hidden and empty fields are left out, numbers are numbers. A date-time is kept as
 * the wall-clock text the person typed and becomes an instant here, once, in the zone the portal shows times in.
 */
export function toData(fields: Field[], values: Values, zone = "UTC"): Values {
  const out: Values = {}
  for (const f of fields) {
    const v = normalized(f, values[f.key])
    if (f.disabled || !visible(f, fields, values)) continue
    if (f.kind === "object") {
      const inner = toData(fieldsOf(f.schema, 1), (values[f.key] as Values) ?? {}, zone)
      if (Object.keys(inner).length > 0) out[f.key] = inner
      continue
    }
    if (isEmpty(v)) continue
    if (f.kind === "number" || f.kind === "integer") out[f.key] = v
    else if (f.kind === "date-time") {
      const instant = zonedTextToInstant(String(v), zone)
      if (instant !== "") out[f.key] = instant
    } else out[f.key] = v
  }
  return out
}

/**
 * The request body (ADR-010-E5 E5-1): `toData`, less every top-level field whose schema has a `default` and whose
 * normalized current value equals its normalized seed (the values the form started with; never recomputed here).
 * The server stores the same default for an absent key. Fields with no default are sent as `toData` sends them.
 */
export function dataToSend(fields: Field[], values: Values, seed: Values, zone = "UTC"): Values {
  const out = toData(fields, values, zone)
  for (const f of fields) {
    if (f.kind === "object" || f.schema.default === undefined) continue
    if (isEqual(normalized(f, values[f.key]), normalized(f, seed[f.key]))) delete out[f.key]
  }
  return out
}

const isEqual = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/** Visible fields by pointer, nested objects included. */
function visibleByPointer(fields: Field[], values: Values, base = ""): Map<string, Field> {
  const out = new Map<string, Field>()
  for (const f of fields) {
    if (!visible(f, fields, values)) continue
    if (f.kind === "object") for (const [k, v] of visibleByPointer(fieldsOf(f.schema, 1), (values[f.key] as Values) ?? {}, `${base}/${f.key}`)) out.set(k, v)
    else out.set(`${base}/${f.key}`, f)
  }
  return out
}

/** Pointers (`/title`, `/a/b`) of the visible required fields with no value. */
export function missingRequired(fields: Field[], values: Values, base = ""): string[] {
  const out: string[] = []
  for (const f of fields) {
    if (f.disabled || !visible(f, fields, values)) continue
    const v = values[f.key]
    if (f.kind === "object") out.push(...missingRequired(fieldsOf(f.schema, 1), (v as Values) ?? {}, `${base}/${f.key}`))
    // A required checkbox only means "present": false is a value, so it never blocks.
    else if (f.required && f.kind !== "boolean" && isEmpty(v)) out.push(`${base}/${f.key}`)
  }
  return out
}

/** Pointers of the visible date-times whose text is not a date the portal can turn into an instant. */
export function invalidDates(fields: Field[], values: Values, zone: string, base = ""): string[] {
  const out: string[] = []
  for (const f of fields) {
    if (!visible(f, fields, values)) continue
    const v = values[f.key]
    if (f.kind === "object") out.push(...invalidDates(fieldsOf(f.schema, 1), (v as Values) ?? {}, zone, `${base}/${f.key}`))
    else if (f.kind === "date-time" && !isEmpty(v) && zonedTextToInstant(String(v), zone) === "") out.push(`${base}/${f.key}`)
  }
  return out
}

const CONTROL = "h-8 w-full min-w-0 rounded-lg border border-input bg-transparent px-2.5 py-1 text-base md:text-sm aria-invalid:border-destructive"

interface FieldViewProps {
  field: Field
  id: string
  value: unknown
  error: string | undefined
  onChange: (v: unknown) => void
}

function FieldControl({ field, id, value, error, onChange }: FieldViewProps) {
  const { t, locked } = useForm()
  const choiceOff = field.disabled || locked || undefined
  const common = { id, readOnly: locked || undefined, disabled: field.disabled || undefined, "aria-invalid": error ? true : undefined, "aria-describedby": error ? `${id}-error` : undefined, "aria-required": field.required || undefined }
  const text = typeof value === "string" || typeof value === "number" ? String(value) : ""
  switch (field.kind) {
    case "textarea":
      return <Textarea {...common} value={text} onChange={(e) => onChange(e.target.value)} />
    case "select": {
      const options = optionsOf(field.schema) ?? []
      return (
        <select {...common} disabled={choiceOff} className={CONTROL} value={value === undefined ? "" : String(value)} onChange={(e) => onChange(options.find((o) => String(o.value) === e.target.value)?.value ?? "")}>
          <option value="">{t("form.choose")}</option>
          {options.map((o) => (
            <option key={String(o.value)} value={String(o.value)}>
              {o.label}
            </option>
          ))}
        </select>
      )
    }
    case "boolean":
      return <input {...common} disabled={choiceOff} type="checkbox" className="size-5" checked={value === true} onChange={(e) => onChange(e.target.checked)} />
    case "number":
    case "integer":
      return <Input {...common} type="number" inputMode="decimal" step={field.kind === "integer" ? 1 : "any"} value={text} onChange={(e) => onChange(e.target.value)} />
    case "date":
      return <Input {...common} type="date" value={text} onChange={(e) => onChange(e.target.value)} />
    case "date-time":
      return <Input {...common} type="datetime-local" value={text.slice(0, 16)} onChange={(e) => onChange(e.target.value)} />
    case "email":
      return <Input {...common} type="email" value={text} onChange={(e) => onChange(e.target.value)} />
    default:
      return <Input {...common} type="text" value={text} onChange={(e) => onChange(e.target.value)} />
  }
}

function Fields({ fields, siblings, values, errors, base, onChange, after }: { fields: Field[]; siblings?: Field[]; values: Values; errors: Record<string, string>; base: string; onChange: (key: string, v: unknown) => void; after?: { key: string; node: React.ReactNode } | undefined }) {
  const { t, zone, uid } = useForm()
  return (
    <>
      {fields
        .filter((f) => visible(f, siblings ?? fields, values))
        .map((f) => {
          const pointer = `${base}/${f.key}`
          const id = idOf(uid, pointer)
          if (f.kind === "object") {
            return (
              <fieldset key={f.key} className="flex flex-col gap-4 rounded-lg border p-4">
                <legend className="px-1 font-medium">{f.label}</legend>
                <Fields fields={fieldsOf(f.schema, 1)} values={(values[f.key] as Values) ?? {}} errors={errors} base={pointer} onChange={(k, v) => onChange(f.key, { ...((values[f.key] as Values) ?? {}), [k]: v })} />
              </fieldset>
            )
          }
          const error = errors[pointer]
          const control = (
            <div key={f.key} className={f.kind === "boolean" ? "flex flex-row-reverse items-center justify-end gap-3 max-md:min-h-11" : "flex flex-col gap-1.5"}>
              <Label htmlFor={id}>
                {f.label}
                {f.required ? <span className="ml-1 text-muted-foreground">({t("form.requiredMark")})</span> : null}
              </Label>
              <FieldControl field={f} id={id} value={values[f.key]} error={error} onChange={(v) => onChange(f.key, v)} />
              {f.kind === "date-time" ? <p className="text-sm text-muted-foreground">{t("time.zoneCaption", { zone })}</p> : null}
              {error ? (
                <p id={`${id}-error`} role="alert" className="text-sm text-destructive">
                  {error}
                </p>
              ) : null}
            </div>
          )
          if (after?.key !== f.key) return control
          return (
            <React.Fragment key={f.key}>
              {control}
              {after.node}
            </React.Fragment>
          )
        })}
    </>
  )
}

export interface SchemaFormProps {
  schema: JsonSchema
  /** Top-level properties the caller may write (capabilities.writable); undefined offers all of them. */
  writable?: readonly string[]
  /** Type with categories (ADR-015 D11): the form follows the selected category; `readable` hides, `writable` disables. */
  categories?: Categories
  readable?: readonly string[]
  /** The caller's own groups: when given, a writable assignment group is a choice among them. */
  groups?: readonly GroupChoice[]
  /** ADR-014 layout: with `portal` it draws the portal fields, in steps when it lists them. Null draws every field. */
  layout?: Layout | null
  submitting: boolean
  /** Field errors from the server, by schema pointer (`/title`), already mapped with schemaPointer. */
  serverErrors?: Record<string, string>
  /** A 422 `field_not_writable` (ADR-010-E5 E5-3): the schema pointers the server named, possibly none. */
  refusal?: readonly string[]
  /** How many submissions the server has refused with a 422, so focus returns to the summary on each one. */
  rejections?: number
  onSubmit: (data: Values) => void
  onCancel?: () => void
  /** Called when a value changes, so the page can start a new Idempotency-Key. */
  onEdit?: () => void
  t: FormTranslate
  /** The zone date-times are typed and shown in. */
  zone: string
  /** Shown in place of a form with nothing to ask. */
  renderNoFields: (noun: "portal" | "workspace") => React.ReactNode
  /** The message of a field the browser refuses; the default is `form.required` or `form.invalid`. */
  fieldError?: (kind: "required" | "invalid", label: string) => string
  /** The error summary links to each marked field. */
  summaryLinks?: boolean
  /** While submitting: fields read-only, Cancel off, and the busy button keeps focus. */
  lockWhileSubmitting?: boolean
  /** Draw only fields the person may write: none is drawn disabled. */
  writableOnly?: boolean
  /** Said to a screen reader after the busy text, with `lockWhileSubmitting`. */
  busyHint?: string
  /** Drawn before the busy button's text. */
  busyIcon?: React.ReactNode
  /** Said instead of "try again" when the server refuses over a field that is not on the form. */
  offForm?: React.ReactNode
}

export function SchemaForm({ schema, writable, categories, readable, groups, layout = null, submitting, serverErrors = {}, refusal, rejections = 0, onSubmit, onCancel, onEdit, t, zone, renderNoFields, fieldError, summaryLinks = false, lockWhileSubmitting = false, writableOnly = false, busyIcon, busyHint, offForm }: SchemaFormProps) {
  const uid = React.useId()
  const locked = lockWhileSubmitting && submitting
  const catMode = categories !== undefined && readable !== undefined
  // The seed is captured once, with the values (TA-42-2): a zone changed later must not move it. With categories it
  // holds every category's fields, so one that appears later follows the same E5-1 rule.
  const [seed] = React.useState<Values>(() => defaultsOf(catMode ? categoryCandidates(schema, writable, groups) : fieldsOf(schema, 0, writable, groups), zone))
  const [values, setValues] = React.useState<Values>(seed)
  const selected = categories ? values[categories.field] : undefined
  const fields = React.useMemo(
    () => (catMode ? categoryFieldsOf(schema, categories, readable, writable, selected, groups).filter((f) => !writableOnly || !f.disabled) : fieldsOf(schema, 0, writable, groups)),
    [catMode, schema, categories, readable, writable, selected, groups, writableOnly],
  )
  const [announce, setAnnounce] = React.useState("")
  const [clientErrors, setClientErrors] = React.useState<Record<string, string>>({})
  const [attempts, setAttempts] = React.useState(0)
  const summary = React.useRef<HTMLElement>(null)
  const summaryRef = (el: HTMLElement | null) => void (summary.current = el)
  const [stepNo, setStepNo] = React.useState(0)
  // ADR-014: the portal's fields and steps, worked out from the live values: a step whose fields are all hidden by a
  // category rule (`x-nava-rule`) drops out of the count. Only fields the caller may write and read are named (L4).
  const keys = new Set(fields.map((f) => f.key))
  const hidden = hiddenByRules(schema, Object.fromEntries(fields.map((f) => [f.key, normalized(f, values[f.key])])))
  const steps = portalView(schema, layout, (k) => keys.has(k) && !hidden.has(k) && (readable === undefined || readable.includes(k)))
  const byKey = new Map(fields.map((f) => [f.key, f]))
  const stepList = steps?.map((s) => ({ ...s, items: s.fields.flatMap((k) => (byKey.has(k) ? [byKey.get(k)!] : [])) })) ?? null
  const last = stepList ? stepList.length - 1 : 0
  // The step index is clamped when the count shrinks.
  const at = Math.min(stepNo, last)
  const drawn = stepList ? stepList.flatMap((s) => s.items) : fields
  const drawnKeys = new Set(drawn.map((f) => f.key))
  // E5-3b/c: a refused field is marked only when the server named it and it is shown; the rest is a form-level banner.
  // With a layout only a drawn field is marked or sent: a field left off the portal is neither (a Yes/No would go as "No").
  const shown = new Map([...visibleByPointer(fields, values)].filter(([p]) => drawnKeys.has(p.split("/")[1] ?? "")))
  const matched = (refusal ?? []).filter((p) => shown.has(p))
  const banner = refusal !== undefined && (refusal.length === 0 || matched.length < refusal.length)
  // E5-3e: only when the group control is drawn as a choice of the caller's own groups and is still empty.
  const hint = !!groups?.length && !!writable?.includes(ASSIGNMENT_GROUP) && shown.has(`/${ASSIGNMENT_GROUP}`) && isEmpty(values[ASSIGNMENT_GROUP])
  const noun = groups ? "workspace" : "portal"
  const refusedErrors = Object.fromEntries(
    matched.map((p) => {
      const f = shown.get(p)!
      const reset = f.required && f.schema.default !== undefined
      return [p, t(hint ? `workspace.raise.refused.${reset ? "groupReset" : "groupOptional"}` : `${noun}.raise.refused.${reset ? "reset" : "optional"}`)]
    }),
  )
  // E5-3c: the summary counts only marked fields. A 422 that names none of them still needs a message.
  const fromServer = Object.entries(serverErrors)
  const marked = fromServer.filter(([p]) => shown.has(p))
  const unplaced = fromServer.length > 0 && marked.length === 0
  const errors = { ...Object.fromEntries(marked), ...refusedErrors, ...clientErrors }
  const count = Object.keys(errors).length
  const onForm = new Set([...shown.keys()].map((p) => p.split("/")[1]))
  const missed = offForm !== undefined && [...fromServer.map(([p]) => p), ...(refusal ?? [])].some((p) => p !== "" && !onForm.has(p.split("/")[1]))

  // Focus follows every submission (client errors) and every 422 (server errors), not a change in `count`.
  React.useEffect(() => {
    if (count > 0 || banner || unplaced || missed) summary.current?.focus()
  }, [attempts, rejections])

  // A refusal on Submit that names a field on an earlier step opens the first step with a refused field (values stay).
  React.useEffect(() => {
    if (!stepList || rejections === 0) return
    const refused = new Set([...Object.keys(serverErrors), ...(refusal ?? [])].map((p) => p.split("/")[1] ?? ""))
    const first = stepList.findIndex((s) => s.items.some((f) => refused.has(f.key)))
    if (first >= 0) setStepNo(first)
  }, [rejections])

  // ADR-015: the chosen category may require a field this form can't fill in. Say so instead of sending.
  const blockedId = React.useId()
  const stuck = catMode ? categoryBlockers(schema, categories, selected, readable, writable) : []
  const named = stuck.find((k) => readable?.includes(k) === true)
  const blocked =
    catMode && stuck.length > 0
      ? {
          key: categories.field,
          node: (
            <p id={blockedId} role="alert" className="rounded-lg border border-destructive p-3 text-destructive">
              {named
                ? t("form.category.blocked", { category: String(selected), field: labelOfProperty(named, (isRecord(schema.properties) ? schema.properties[named] : {}) as JsonSchema) })
                : t("form.category.blockedHidden", { category: String(selected) })}
            </p>
          ),
        }
      : undefined

  /** Required fields with no value among `list`, and the date-times that are not dates. */
  function problemsIn(list: Field[]) {
    const keys = new Set(list.map((f) => f.key))
    const inList = (p: string) => keys.has(p.split("/")[1] ?? "")
    const missing = missingRequired(fields, values).filter(inList)
    const invalid = invalidDates(fields, values, zone).filter((p) => inList(p) && !missing.includes(p))
    return { missing, invalid }
  }
  function show({ missing, invalid }: { missing: string[]; invalid: string[] }) {
    setAttempts((n) => n + 1)
    const say = (kind: "required" | "invalid") => (p: string) => [p, fieldError ? fieldError(kind, visibleByPointer(fields, values).get(p)?.label ?? "") : t(`form.${kind}`)]
    setClientErrors({ ...Object.fromEntries(invalid.map(say("invalid"))), ...Object.fromEntries(missing.map(say("required"))) })
    return missing.length === 0 && invalid.length === 0
  }

  function next() {
    if (stepList && show(problemsIn(stepList[at]!.items))) {
      setStepNo(at + 1)
      setClientErrors({})
    }
  }

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (submitting || blocked) return
    if (stepList && at < last) return next()
    const p = problemsIn(drawn)
    if (show(p)) {
      // The body is built from every field (a rule may read a field that is not drawn), then the undrawn keys are dropped.
      const body = dataToSend(fields, values, seed, zone)
      return onSubmit(stepList ? Object.fromEntries(Object.entries(body).filter(([k]) => drawnKeys.has(k))) : body)
    }
    if (stepList) {
      const bad = new Set([...p.missing, ...p.invalid].map((x) => x.split("/")[1] ?? ""))
      const first = stepList.findIndex((s) => s.items.some((f) => bad.has(f.key)))
      if (first >= 0) setStepNo(first)
    }
  }

  // Nothing left to ask for (every field masked, or none on the portal): no form and no Submit, and no field is named.
  if (drawn.length === 0) {
    return <>{renderNoFields(noun)}</>
  }
  return (
    <FormContext.Provider value={{ t, zone, uid, locked }}>
    <form onSubmit={submit} noValidate className="flex max-w-xl flex-col gap-5">
      {missed ? (
        <div ref={count > 0 ? undefined : summaryRef} tabIndex={-1} role="alert" className="rounded-lg border border-destructive bg-nava-danger-subtle p-4 text-sm text-destructive">
          {offForm}
        </div>
      ) : null}
      {banner && !missed ? (
        <p ref={count > 0 ? undefined : summaryRef} tabIndex={-1} role="alert" className="rounded-lg border border-destructive p-3 text-destructive">
          {t(`${noun}.raise.refused.banner`)}
        </p>
      ) : null}
      {unplaced && !missed ? (
        <p ref={count > 0 ? undefined : summaryRef} tabIndex={-1} role="alert" className="rounded-lg border border-destructive p-3 text-destructive">
          {t("portal.raise.failed")}
        </p>
      ) : null}
      {count > 0 && !summaryLinks ? (
        <p ref={summaryRef} tabIndex={-1} role="alert" className="rounded-lg border border-destructive p-3 text-destructive">
          {t("portal.raise.errors", { count })}
        </p>
      ) : null}
      {count > 0 && summaryLinks ? (
        <div ref={summaryRef} tabIndex={-1} role="alert" data-testid="error-summary" className="rounded-lg border border-destructive bg-nava-danger-subtle p-4 text-destructive">
          <p className="font-semibold">{t("portal.raise.errors", { count })}</p>
          <ul>
            {[...shown].filter(([p]) => errors[p]).map(([p, f]) => (
              <li key={p}>
                <a
                  href={`#${idOf(uid, p)}`}
                  className="inline-flex min-h-11 items-center underline"
                  onClick={(e) => {
                    e.preventDefault()
                    document.getElementById(idOf(uid, p))?.focus()
                  }}
                >
                  {f.label}
                </a>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {stepList ? (
        <nav aria-label={t("portal.raise.steps")}>
          <ol className="flex flex-wrap items-center gap-3">
            {stepList.map((s, i) => (
              <li key={s.key || i} {...(i === at ? { "aria-current": "step" as const } : {})} className={`flex items-center gap-2 ${i === at ? "font-semibold" : "text-muted-foreground"}`}>
                <span aria-hidden="true" className={`inline-flex size-7 items-center justify-center rounded-full text-sm ${i === at ? "bg-primary text-primary-foreground" : "bg-muted"}`}>
                  {i + 1}
                </span>
                {s.title}
              </li>
            ))}
          </ol>
          <p data-testid="step-of" className="mt-1 text-sm text-muted-foreground">
            {t("portal.raise.stepOf", { n: at + 1, total: stepList.length })}
          </p>
        </nav>
      ) : null}
      {stepList && stepList[at]!.title ? <h2 className="text-lg font-semibold">{stepList[at]!.title}</h2> : null}
      <Fields
        fields={stepList ? stepList[at]!.items : fields}
        {...(stepList ? { siblings: fields } : {})}
        values={values}
        errors={errors}
        base=""
        after={blocked}
        onChange={(k, v) => {
          if (catMode && k === categories.field) {
            const names = (vals: Values) => categoryFieldsOf(schema, categories, readable, writable, vals[categories.field], groups).filter((f) => visible(f, fields, vals) && (!layout?.portal || layout.portal.fields.includes(f.key))).map((f) => f.label)
            const before = names(values)
            const after = names({ ...values, [k]: v })
            const added = after.filter((n) => !before.includes(n))
            const gone = before.filter((n) => !after.includes(n))
            setAnnounce([added.length ? t("form.category.shown", { fields: added.join(", ") }) : "", gone.length ? t("form.category.hidden", { fields: gone.join(", ") }) : ""].filter(Boolean).join(" "))
          }
          setValues((prev) => ({ ...prev, [k]: v }))
          setClientErrors({})
          onEdit?.()
        }}
      />
      <div role="status" aria-live="polite" className="sr-only" data-testid="category-live">
        {announce}
      </div>
      <div className="flex gap-3">
        {stepList && at > 0 ? (
          <Button type="button" variant="outline" className="max-md:min-h-11" onClick={() => { setStepNo(at - 1); setClientErrors({}) }}>
            {t("portal.raise.back")}
          </Button>
        ) : null}
        {stepList && at < last ? (
          <Button key="next" type="button" className="max-md:min-h-11" onClick={next}>
            {t("portal.raise.next", { title: stepList[at + 1]!.title })}
          </Button>
        ) : (
          <Button key="submit" type="submit" className="max-md:min-h-11" disabled={(submitting && !lockWhileSubmitting) || blocked !== undefined} aria-disabled={submitting || blocked !== undefined} aria-describedby={blocked ? blockedId : undefined}>
            {submitting && busyIcon}
            {submitting ? t("portal.raise.submitting") : t("portal.raise.submit")}
          </Button>
        )}
        {onCancel ? (
          <Button type="button" variant="outline" className="max-md:min-h-11" disabled={locked} onClick={onCancel}>
            {t("portal.raise.cancel")}
          </Button>
        ) : null}
      </div>
      {lockWhileSubmitting ? (
        <p role="status" className="sr-only">
          {submitting ? [t("portal.raise.submitting"), busyHint].filter(Boolean).join(" ") : ""}
        </p>
      ) : null}
    </form>
    </FormContext.Provider>
  )
}

export type { Scalar }
