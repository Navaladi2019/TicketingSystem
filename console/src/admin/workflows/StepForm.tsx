// A step's form in the side panel (Stitch "Step forms" 670dcdc659ca472a8fbdb123c937b16c), drawn from the form
// description of `GET /workflow-step-types`. Nothing here names a step type. A control is one of CONTROLS in ./form.
import * as React from "react"
import { Button } from "@nava/ui"
import { CircleAlertIcon, PlusIcon, Trash2Icon } from "lucide-react"

import type { MessageId, Translate } from "~/i18n/i18n"
import { isKept, type Control, type RecordField, type StepType } from "./client"
import { getAt, joinDuration, resultKey, setAt, splitDuration, durationSeconds, UNITS, type Unit } from "./form"
import { allowedTargets, literalNumber, literalText, notNumber, plainText, targetOf, writeBody, type Ref, type Step, type WorkflowBody } from "./model"
import { AddStepMenu, lineName, stepName } from "./parts"

export const input = "h-11 w-full rounded-md border border-input bg-card px-3 text-sm"
const link = "h-11 justify-self-start px-1 text-primary"

/** The help under a value that no form can edit, where it is set and where it is tested. */
const KEPT = {
  person: ["admin.wf.form.personInSet", "admin.wf.form.personInCondition"],
  value: ["admin.wf.form.valueInSet", "admin.wf.form.valueInCondition"],
  hidden: ["admin.wf.form.hiddenInSet", "admin.wf.form.hiddenInCondition"],
} as const

/** The fields to choose from: one that can't be edited only where the draft already holds it. */
const offered = (fields: RecordField[], held: (field: RecordField) => boolean) => fields.filter((f) => !isKept(f) || held(f))

export interface FormProps {
  t: Translate
  body: WorkflowBody
  labels: Record<string, string>
  resultLabels: Record<string, string>
  step: Step
  type: StepType
  fields: RecordField[]
  types: string[]
  /** `tag` joins the changes of one text box into one step back. */
  onChange(step: Step, tag?: string, resultLabels?: Record<string, string>): void
  onConnect(ref: Ref, to: string | undefined): void
  onAdd(ref: Ref, type: string): void
}

type Holder = Record<string, unknown>

/** The controls of one object: the step, or one item of a list. */
interface Scope {
  form: FormProps
  holder: Holder
  controls: Control[]
  write(holder: Holder, tag?: string): void
  /** The way out that a `step` control of this object sets. */
  way(path: string): string
  /** Distinguishes the undo tags of items. */
  at: string
}

export function StepForm(form: FormProps) {
  const scope: Scope = {
    form,
    holder: form.step,
    controls: form.type.form,
    write: (holder, tag) => form.onChange(holder as Step, tag),
    way: (path) => path.slice(1),
    at: form.step.key,
  }
  return form.type.form.map((control) => <Field key={control.path} scope={scope} control={control} />)
}

function Help({ id, text }: { id: string; text: string | undefined }) {
  return text ? (
    <p id={id} className="text-xs font-normal text-muted-foreground">
      {text}
    </p>
  ) : null
}

function Field({ scope, control, hidden }: { scope: Scope; control: Control; hidden?: boolean }) {
  const { form, holder } = scope
  const { t } = form
  const id = React.useId()
  const value = getAt(holder, control.path)
  const label = control.required || control.control === "step" ? control.label : t("admin.wf.form.optionalLabel", { label: control.label })
  const describedBy = control.help ? { "aria-describedby": `${id}-help` } : {}
  const tag = `form:${scope.at}:${control.path}`
  const heading = (
    <label htmlFor={id} className={hidden ? "sr-only" : "text-sm font-medium"}>
      {label}
    </label>
  )
  const wrap = (body: React.ReactNode) => (
    <div className="grid content-start gap-1">
      {heading}
      {body}
      <Help id={`${id}-help`} text={control.help} />
    </div>
  )
  /** The record values that depend on this control. */
  const dependants = (member: (c: Control) => string | undefined) => scope.controls.filter((c) => c.control === "record_value" && member(c) === control.path)

  switch (control.control) {
    case "record_field": {
      const chosen = typeof value === "string" ? value : ""
      return wrap(
        <select
          id={id}
          className={input}
          value={chosen}
          onChange={(e) => {
            // A value of one field means nothing for another.
            const next = dependants((c) => c.field_path).reduce((h, c) => setAt(h, c.path, undefined), holder)
            scope.write(setAt(next, control.path, e.target.value || undefined))
          }}
          {...describedBy}
        >
          <option value="">{t("admin.wf.form.choose")}</option>
          {offered(form.fields, (f) => `/${f.key}` === chosen).map((f) => (
            <option key={f.key} value={`/${f.key}`}>
              {f.label}
            </option>
          ))}
          {chosen && !form.fields.some((f) => `/${f.key}` === chosen) ? <option value={chosen}>{plainText(chosen)}</option> : null}
        </select>,
      )
    }
    case "choice": {
      // For an operator: the value controls that depend on it, and whether one holds a value that can't be edited.
      const tested = dependants((c) => c.many_if?.path)
      const kept = tested.find((c) => getAt(holder, c.path) !== undefined && form.fields.some((f) => isKept(f) && `/${f.key}` === getAt(holder, c.field_path!)))
      // An operator the form doesn't know reads "Choose…", not as the first one.
      const chosenNow = control.options?.find((o) => o.value === value)?.value ?? ""
      // Such a value never changes its shape: a list stays under "is one of", and one value under the others.
      const many = kept ? (chosenNow ? chosenNow === kept.many_if!.equals : Array.isArray(getAt(holder, kept.path))) : false
      const options = (control.options ?? []).filter((o) => !kept || (o.value === kept.many_if!.equals) === many)
      return wrap(
        <select
          id={id}
          className={input}
          value={chosenNow}
          onChange={(e) => {
            const chosen = e.target.value
            // "is one of" takes a list, and the others one value.
            const next = (kept ? [] : tested).reduce((h, c) => {
              const held = getAt(h, c.path)
              if (held === undefined) return h
              const list = c.many_if!.equals === chosen
              if (list === Array.isArray(held)) return h
              return setAt(h, c.path, list ? [held] : (held as unknown[])[0])
            }, holder)
            scope.write(setAt(next, control.path, chosen || undefined))
          }}
          {...describedBy}
        >
          {kept && chosenNow ? null : <option value="">{t("admin.wf.form.choose")}</option>}
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>,
      )
    }
    case "record_value": {
      const field = form.fields.find((f) => `/${f.key}` === getAt(holder, control.field_path!))
      const write = (next: unknown, typed?: boolean) => scope.write(setAt(holder, control.path, next), typed ? tag : undefined)
      if (control.many_if && getAt(holder, control.many_if.path) === control.many_if.equals) {
        return <ManyValues key={field?.key} t={t} label={control.label} field={field} value={Array.isArray(value) ? value : []} onChange={write} />
      }
      if (field && isKept(field)) {
        return wrap(
          <>
            <Kept t={t} id={id} field={field} value={value} describedBy={`${id}-kept`} />
            <Help id={`${id}-kept`} text={t(KEPT[field.kind][1])} />
          </>,
        )
      }
      return wrap(<Literal t={t} id={id} field={field} value={value} onChange={(v, typed) => write(v === "" ? undefined : v, typed)} />)
    }
    case "field_values":
      return <FieldValues scope={scope} control={control} />
    case "duration":
      return <Duration t={t} control={control} value={value} label={label} onChange={(next) => scope.write(setAt(holder, control.path, next), tag)} />
    case "key":
      return wrap(
        <input id={id} className={input} value={plainText(value)} pattern={control.pattern} maxLength={40} spellCheck={false} autoComplete="off" onChange={(e) => scope.write(setAt(holder, control.path, literalText(e.target.value) || undefined), tag)} {...describedBy} />,
      )
    case "result":
      return wrap(<Result scope={scope} control={control} id={id} describedBy={control.help ? `${id}-help` : undefined} />)
    case "step": {
      const ref: Ref = { from: form.step.key, way: scope.way(control.path) }
      return (
        <div className="col-span-full grid gap-1">
          {heading}
          <select id={id} className={input} value={targetOf(form.body, ref) ?? ""} onChange={(e) => form.onConnect(ref, e.target.value || undefined)} {...describedBy}>
            <option value="">{t(control.required ? "admin.wf.panel.noStep" : "admin.wf.form.optional")}</option>
            {allowedTargets(form.body, ref).map((key) => (
              <option key={key} value={key}>
                {stepName(form.labels, key)}
              </option>
            ))}
          </select>
          <Help id={`${id}-help`} text={control.help} />
          <AddStepMenu
            t={t}
            body={form.body}
            refTo={ref}
            types={form.types}
            onAdd={form.onAdd}
            label={`${t("admin.wf.add.new")}. ${lineName(t, form.body, form.labels, ref)}`}
            trigger={
              <Button variant="ghost" className={link}>
                <PlusIcon aria-hidden="true" />
                {t("admin.wf.add.new")}
              </Button>
            }
          />
        </div>
      )
    }
    case "list":
      return <List scope={scope} control={control} />
    default:
      return null
  }
}

/** Keyboard focus follows the rows of a list: to a new row's first control, and after a removal to the row before. */
function useRowFocus() {
  const box = React.useRef<HTMLFieldSetElement>(null)
  const wanted = React.useRef<number | null>(null)
  React.useEffect(() => {
    if (wanted.current === null) return
    const control = box.current?.querySelectorAll("[data-row]")[wanted.current]?.querySelector<HTMLElement>("input, select")
    if (!control) return
    wanted.current = null
    control.focus()
  })
  return {
    box,
    added: (rows: number) => void (wanted.current = rows),
    removed: (row: number) => void (wanted.current = Math.max(row - 1, 0)),
  }
}

/** A value as the body holds it, compared as text so a number and a yes/no match their option. */
const same = (a: unknown, b: unknown) => plainText(a) === plainText(b)

function Literal({ t, id, field, value, onChange, label, describedBy, clears }: { t: Translate; id?: string; field: RecordField | undefined; value: unknown; onChange(value: unknown, typed?: boolean): void; label?: string; describedBy?: string | undefined; clears?: boolean }) {
  const note = React.useId()
  const bad = field?.kind === "number" && notNumber(value)
  // Said once the person leaves the box, and at once where the form opens with such a value.
  const [left, setLeft] = React.useState(bad)
  if (left && !bad) setLeft(false)
  const name = { ...(label ? { "aria-label": label } : {}), ...(describedBy ? { "aria-describedby": describedBy } : {}) }
  if (field?.kind === "choice") {
    const options = field.options ?? []
    const index = options.findIndex((o) => value !== undefined && value !== "" && same(o.value, value))
    const other = index < 0 && value !== undefined && value !== null && value !== ""
    return (
      <select id={id} className={input} value={other ? "other" : index < 0 ? "" : String(index)} onChange={(e) => onChange(e.target.value === "" ? "" : options[Number(e.target.value)]?.value)} {...name}>
        <option value="">{t("admin.wf.form.choose")}</option>
        {options.map((o, i) => (
          <option key={i} value={i}>
            {o.label}
          </option>
        ))}
        {other ? <option value="other">{t("admin.wf.form.oldOption", { value: plainText(value) })}</option> : null}
      </select>
    )
  }
  // A list or an object was written outside the builder: shown, and kept as it is.
  const structured = value !== null && typeof value === "object"
  const hint = clears && field?.clears && value === ""
  const described = [describedBy, left || hint ? note : undefined].filter(Boolean).join(" ")
  return (
    <div className="grid min-w-0 flex-1 gap-1">
      <input
        id={id}
        className={`${input} aria-invalid:border-destructive`}
        readOnly={structured}
        inputMode={field?.kind === "number" ? "decimal" : "text"}
        value={structured ? JSON.stringify(value) : plainText(value)}
        onChange={(e) => onChange(field?.kind === "number" && e.target.value !== "" ? literalNumber(e.target.value) : literalText(e.target.value), true)}
        onBlur={() => setLeft(bad)}
        aria-invalid={left || undefined}
        {...name}
        {...(described ? { "aria-describedby": described } : {})}
      />
      {left ? (
        <p id={note} className="flex items-center gap-1 text-xs text-destructive">
          <CircleAlertIcon aria-hidden="true" className="size-4 shrink-0" />
          {t("admin.wf.form.notNumber")}
        </p>
      ) : (
        <Help id={note} text={hint ? t("admin.wf.form.clears") : undefined} />
      )}
    </div>
  )
}

/** A value as a person reads it: a list of plain values with commas, anything else with a shape as JSON. */
function readable(value: unknown): string {
  const plain = (v: unknown) => v === null || typeof v !== "object"
  if (plain(value)) return plainText(value)
  return Array.isArray(value) && value.every(plain) ? value.map(plainText).join(", ") : writeBody(value as WorkflowBody)
}

/** A value that is set and can't be edited: Tab reaches it, the box grows with it, and a secret is never in it. */
function Kept({ t, id, field, value, label, describedBy }: { t: Translate; id?: string; field: RecordField; value: unknown; label?: string; describedBy: string }) {
  const box = React.useRef<HTMLTextAreaElement>(null)
  const shown = field.kind === "hidden" ? t("admin.wf.form.hiddenValue") : value === null ? t("admin.wf.form.emptyValue") : readable(value)
  React.useLayoutEffect(() => {
    const el = box.current!
    el.style.height = "auto"
    el.style.height = `${el.scrollHeight + el.offsetHeight - el.clientHeight}px`
  }, [shown])
  return (
    <textarea
      ref={box}
      id={id}
      rows={1}
      readOnly
      className={`min-h-11 w-full resize-none overflow-hidden rounded-md border border-input bg-muted px-3 py-2.5 text-sm break-words text-muted-foreground ${field.kind === "hidden" ? "italic" : ""}`}
      value={shown}
      aria-describedby={describedBy}
      {...(label ? { "aria-label": label } : {})}
    />
  )
}

/** The values of a list that say something: a blank row is on screen only. */
const filled = (list: unknown[]) => list.filter((v) => plainText(v).trim() !== "")

function ManyValues({ t, label, field, value, onChange }: { t: Translate; label: string; field: RecordField | undefined; value: unknown[]; onChange(value: unknown[] | undefined, typed?: boolean): void }) {
  const focus = useRowFocus()
  const help = React.useId()
  const options = field?.kind === "choice" ? (field.options ?? []) : []
  // A value that is no option any more stays on screen once unticked, so it can be ticked again.
  const gone = field?.kind === "choice" ? value.filter((v) => v !== null && !options.some((o) => same(o.value, v))) : []
  const [seen, setSeen] = React.useState(gone)
  const old = [...seen, ...gone.filter((v) => !seen.some((x) => same(x, v)))]
  if (old.length > seen.length) setSeen(old)
  const [typed, setTyped] = React.useState(value)
  // Follows a change from elsewhere (Undo).
  const agrees = JSON.stringify(filled(typed)) === JSON.stringify(filled(value))
  const shown = agrees ? typed : value
  /** The body takes no blank value, and no empty list: the check then asks for the value. */
  const write = (next: unknown[], typing?: boolean) => {
    setTyped(next)
    const kept = filled(next)
    if (JSON.stringify(kept) !== JSON.stringify(value)) onChange(kept.length > 0 ? kept : undefined, typing)
  }
  if (field && isKept(field)) {
    return (
      <fieldset className="col-span-full grid gap-1">
        <legend className="text-sm font-medium">{label}</legend>
        {/* One box for a secret, so the number of values stays hidden too. */}
        {field.kind === "hidden" ? (
          <Kept t={t} field={field} value={value} label={label} describedBy={help} />
        ) : (
          value.map((v, i) => <Kept key={i} t={t} field={field} value={v} label={t("admin.wf.form.valueN", { label, n: i + 1 })} describedBy={help} />)
        )}
        <Help id={help} text={t(KEPT[field.kind][1])} />
      </fieldset>
    )
  }
  if (field?.kind === "choice") {
    // `null` stays until its own box is unticked; that box then goes away, and the first one left takes the focus.
    const holdsNull = value.includes(null)
    const put = (next: unknown[]) => onChange(next.length > 0 ? next : undefined)
    const toggle = (option: unknown, on: boolean) => put([...(holdsNull ? [null] : []), ...filled([...options.map((o) => o.value), ...old]).filter((v) => (same(v, option) ? on : value.some((x) => x !== null && same(x, v))))])
    const removeNull = () => {
      focus.removed(0)
      put(filled(value))
    }
    const box = (key: string, option: unknown, name: string) => (
      <label key={key} data-row className="flex min-h-11 items-center gap-2 text-sm">
        <input type="checkbox" className="size-4 shrink-0" checked={value.some((v) => (option === null ? v === null : v !== null && same(v, option)))} onChange={(e) => (option === null ? removeNull() : toggle(option, e.target.checked))} />
        <span className="min-w-0 break-words">{name}</span>
      </label>
    )
    return (
      <fieldset ref={focus.box} className="col-span-full grid gap-1">
        <legend className="text-sm font-medium">{label}</legend>
        {holdsNull ? box("null", null, t("admin.wf.form.emptyValue")) : null}
        {old.map((v, i) => box(`old-${i}`, v, t("admin.wf.form.oldOption", { value: plainText(v) })))}
        <div className={options.length > 8 ? "max-h-80 overflow-y-auto" : undefined}>{options.map((o) => box(String(o.value), o.value, o.label))}</div>
      </fieldset>
    )
  }
  const rows = shown.length > 0 ? shown : [""]
  return (
    <fieldset ref={focus.box} className="col-span-full grid gap-1">
      <legend className="text-sm font-medium">{label}</legend>
      {rows.map((v, i) => (
        <div key={i} data-row className="flex gap-1">
          <Literal t={t} field={field} value={v} label={t("admin.wf.form.valueN", { label, n: i + 1 })} onChange={(next, typing) => write(rows.map((x, n) => (n === i ? next : x)), typing)} />
          {rows.length > 1 ? (
            <Button variant="ghost" className="size-11 shrink-0" aria-label={t("admin.wf.form.removeValue", { n: i + 1 })} onClick={() => {
              focus.removed(i)
              write(rows.filter((_, n) => n !== i))
            }}>
              <Trash2Icon aria-hidden="true" />
            </Button>
          ) : null}
        </div>
      ))}
      <Button variant="ghost" className={link} disabled={rows.length >= 100} onClick={() => {
        focus.added(rows.length)
        write([...rows, ""])
      }}>
        <PlusIcon aria-hidden="true" />
        {t("admin.wf.form.addValue")}
      </Button>
    </fieldset>
  )
}

function FieldValues({ scope, control }: { scope: Scope; control: Control }) {
  const { form, holder } = scope
  const { t } = form
  const set = (getAt(holder, control.path) ?? {}) as Holder
  const keys = Object.keys(set)
  const [adding, setAdding] = React.useState(false)
  const focus = useRowFocus()
  const help = React.useId()
  const write = (next: Holder, tag?: string) => scope.write(setAt(holder, control.path, next), tag)
  // A field joins the body once it is chosen; until then its row is only on screen.
  const rows: Array<string | null> = adding || keys.length === 0 ? [...keys, null] : keys
  const choose = (old: string | null, key: string) => {
    if (!key) return
    setAdding(false)
    write(old === null ? { ...set, [key]: "" } : Object.fromEntries(Object.entries(set).map(([k, v]) => (k === old ? [key, ""] : [k, v]))))
  }
  return (
    <fieldset ref={focus.box} className="grid gap-2">
      <legend className="mb-1 text-sm font-medium">{control.label}</legend>
      {rows.map((key, i) => {
        const field = form.fields.find((f) => f.key === key)
        const name = t("admin.wf.form.fieldN", { n: i + 1 })
        return (
          <div key={i} data-row role="group" aria-label={name} className="grid gap-2 rounded-lg border bg-muted/40 p-3">
            <div className="flex gap-1">
              <select className={input} aria-label={t("admin.wf.form.field")} value={key ?? ""} onChange={(e) => choose(key, e.target.value)}>
                <option value="">{t("admin.wf.form.choose")}</option>
                {offered(form.fields, (f) => f.key === key)
                  .filter((f) => f.key === key || !keys.includes(f.key))
                  .map((f) => (
                    <option key={f.key} value={f.key}>
                      {f.label}
                    </option>
                  ))}
                {key !== null && !field ? <option value={key}>{plainText(key)}</option> : null}
              </select>
              {rows.length > (control.min ?? 0) ? (
                <Button
                  variant="ghost"
                  className="size-11 shrink-0"
                  aria-label={t("admin.wf.form.remove", { item: name })}
                  onClick={() => {
                    focus.removed(i)
                    if (key === null) return setAdding(false)
                    write(Object.fromEntries(Object.entries(set).filter(([k]) => k !== key)))
                  }}
                >
                  <Trash2Icon aria-hidden="true" />
                </Button>
              ) : null}
            </div>
            {key === null ? null : field && isKept(field) ? (
              <>
                <Kept t={t} field={field} value={set[key]} label={t("admin.wf.form.value")} describedBy={`${help}-${key}`} />
                <Help id={`${help}-${key}`} text={t(KEPT[field.kind][0])} />
              </>
            ) : (
              <Literal key={key} clears t={t} field={field} value={set[key]} label={t("admin.wf.form.value")} onChange={(v, typed) => write({ ...set, [key]: v }, typed ? `form:${scope.at}:${control.path}/${key}` : undefined)} />
            )}
          </div>
        )
      })}
      <Button variant="ghost" className={link} disabled={rows.includes(null) || keys.length >= Math.min(control.max ?? Infinity, offered(form.fields, (f) => keys.includes(f.key)).length)} onClick={() => {
        focus.added(rows.length)
        setAdding(true)
      }}>
        <PlusIcon aria-hidden="true" />
        {control.add_label}
      </Button>
    </fieldset>
  )
}

function Duration({ t, control, value, label, onChange }: { t: Translate; control: Control; value: unknown; label: string; onChange(value: string | undefined): void }) {
  const id = React.useId()
  const [typed, setTyped] = React.useState(() => splitDuration(value))
  // Keeps "60 minutes" as typed; follows a change from elsewhere (Undo).
  const agrees = typed.amount === "" ? value === undefined : durationSeconds(joinDuration(typed.amount, typed.unit)) === durationSeconds(value)
  const shown = agrees ? typed : splitDuration(value)
  const write = (amount: string, unit: Unit) => {
    setTyped({ amount, unit })
    onChange(amount === "" ? undefined : joinDuration(amount, unit))
  }
  return (
    <fieldset className="grid gap-1">
      <legend className="mb-1 text-sm font-medium">{label}</legend>
      <div className="grid grid-cols-[2fr_3fr] gap-2">
        <input className={input} inputMode="numeric" aria-label={label} aria-describedby={control.help ? id : undefined} value={shown.amount} onChange={(e) => (/^\d{0,7}$/.test(e.target.value) ? write(e.target.value, shown.unit) : undefined)} />
        <select className={input} aria-label={t("admin.wf.form.unitLabel", { label })} value={shown.unit} onChange={(e) => write(shown.amount, e.target.value as Unit)}>
          {UNITS.map((u) => (
            <option key={u.unit} value={u.unit}>
              {t(`admin.wf.form.unit.${u.unit}` as MessageId)}
            </option>
          ))}
        </select>
      </div>
      <Help id={id} text={control.help} />
    </fieldset>
  )
}

/** The result's label is typed; the body holds a key made from it, and the label sits beside the body. */
function Result({ scope, control, id, describedBy }: { scope: Scope; control: Control; id: string; describedBy: string | undefined }) {
  const { form, holder } = scope
  const key = getAt(holder, control.path)
  const held = typeof key === "string" ? (form.resultLabels[key] ?? key) : ""
  const [typed, setTyped] = React.useState(held)
  const shown = typed.trim() === held ? typed : held
  const change = (text: string) => {
    setTyped(text)
    const label = text.trim()
    const labels = { ...form.resultLabels }
    // The old label goes unless another step ends with the same result.
    if (typeof key === "string" && !form.body.steps.some((s) => s.key !== form.step.key && getAt(s, control.path) === key)) delete labels[key]
    const next = label ? resultKey(label, labels) : undefined
    if (next) labels[next] = label
    form.onChange(setAt(holder, control.path, next) as Step, `form:${scope.at}:${control.path}`, labels)
  }
  return <input id={id} className={input} maxLength={120} value={shown} onChange={(e) => change(e.target.value)} aria-describedby={describedBy} />
}

function List({ scope, control }: { scope: Scope; control: Control }) {
  const { form, holder } = scope
  const { t } = form
  const items = (getAt(holder, control.path) ?? []) as Holder[]
  const write = (next: Holder[], tag?: string) => scope.write(setAt(holder, control.path, next), tag)
  const focus = useRowFocus()
  const nameOf = (i: number) => (control.item_label ?? "{n}").replace("{n}", String(i + 1))
  const blank = () => structuredClone(((getAt(form.type.defaults, control.path) ?? []) as Holder[])[0] ?? {})
  return (
    <fieldset ref={focus.box} className="grid gap-3">
      <legend className="mb-1 text-sm font-medium">{control.label}</legend>
      {items.map((item, i) => {
        const inner: Scope = {
          form,
          holder: item,
          controls: control.items ?? [],
          write: (next, tag) => write(items.map((x, n) => (n === i ? next : x)), tag),
          way: () => `${control.path.slice(1)}/${i}`,
          at: `${scope.at}${control.path}/${i}`,
        }
        return (
          <div key={i} data-row role="group" aria-label={nameOf(i)} className="grid gap-2 rounded-lg border bg-muted/40 p-3">
            <div className="flex items-center justify-between">
              <span aria-hidden="true" className="text-xs font-medium text-muted-foreground">
                {nameOf(i)}
              </span>
              {items.length > (control.min ?? 0) ? (
                <Button variant="ghost" className="size-11" aria-label={t("admin.wf.form.remove", { item: nameOf(i) })} onClick={() => {
                  focus.removed(i)
                  write(items.filter((_, n) => n !== i))
                }}>
                  <Trash2Icon aria-hidden="true" />
                </Button>
              ) : null}
            </div>
            <div className="grid grid-cols-2 gap-2">
              {inner.controls.map((c) => (
                <div key={c.path} className={c.control === "record_field" || c.control === "choice" ? "" : "col-span-2"}>
                  <Field scope={inner} control={c} hidden />
                </div>
              ))}
            </div>
          </div>
        )
      })}
      <Button variant="ghost" className={link} disabled={items.length >= (control.max ?? Infinity)} onClick={() => {
        focus.added(items.length)
        write([...items, blank()])
      }}>
        <PlusIcon aria-hidden="true" />
        {control.add_label}
      </Button>
    </fieldset>
  )
}
