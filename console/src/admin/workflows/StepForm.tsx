// A step's form in the side panel (Stitch "Step forms" 670dcdc659ca472a8fbdb123c937b16c), drawn from the form
// description of `GET /workflow-step-types`. Nothing here names a step type. A control is one of CONTROLS in ./form.
import * as React from "react"
import { Button } from "@nava/ui"
import { PlusIcon, Trash2Icon } from "lucide-react"

import type { MessageId, Translate } from "~/i18n/i18n"
import type { Control, RecordField, StepType } from "./client"
import { getAt, joinDuration, resultKey, setAt, splitDuration, durationSeconds, UNITS, type Unit } from "./form"
import { allowedTargets, literalNumber, literalText, plainText, targetOf, type Ref, type Step, type WorkflowBody } from "./model"
import { AddStepMenu, lineName, stepName } from "./parts"

export const input = "h-11 w-full rounded-md border border-input bg-card px-3 text-sm"
const link = "h-11 justify-self-start px-1 text-primary"

/** The fields to choose from: a person only where the draft already holds it. */
const offered = (fields: RecordField[], held: (field: RecordField) => boolean) => fields.filter((f) => f.kind !== "person" || held(f))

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
    case "choice":
      return wrap(
        <select
          id={id}
          className={input}
          value={typeof value === "string" ? value : ""}
          onChange={(e) => {
            const chosen = e.target.value
            // "is one of" takes a list, and the others one value.
            const next = dependants((c) => c.many_if?.path).reduce((h, c) => {
              const held = getAt(h, c.path)
              if (held === undefined) return h
              const many = c.many_if!.equals === chosen
              return setAt(h, c.path, many === Array.isArray(held) ? held : many ? [held] : (held as unknown[])[0])
            }, holder)
            scope.write(setAt(next, control.path, chosen || undefined))
          }}
          {...describedBy}
        >
          <option value="">{t("admin.wf.form.choose")}</option>
          {(control.options ?? []).map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>,
      )
    case "record_value": {
      const field = form.fields.find((f) => `/${f.key}` === getAt(holder, control.field_path!))
      const write = (next: unknown, typed?: boolean) => scope.write(setAt(holder, control.path, next), typed ? tag : undefined)
      if (control.many_if && getAt(holder, control.many_if.path) === control.many_if.equals) {
        return <ManyValues t={t} label={control.label} field={field} value={Array.isArray(value) ? value : []} onChange={write} />
      }
      const person = field?.kind === "person"
      return wrap(
        <>
          <Literal t={t} id={id} field={field} value={value} describedBy={person ? `${id}-person` : undefined} onChange={(v, typed) => write(v === "" ? undefined : v, typed)} />
          {person ? <Help id={`${id}-person`} text={t("admin.wf.form.personInCondition")} /> : null}
        </>,
      )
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

function Literal({ t, id, field, value, onChange, label, describedBy }: { t: Translate; id?: string; field: RecordField | undefined; value: unknown; onChange(value: unknown, typed?: boolean): void; label?: string; describedBy?: string | undefined }) {
  const name = { ...(label ? { "aria-label": label } : {}), ...(describedBy ? { "aria-describedby": describedBy } : {}) }
  if (field?.kind === "choice") {
    const options = field.options ?? []
    const index = options.findIndex((o) => value !== undefined && value !== "" && same(o.value, value))
    const other = index < 0 && value !== undefined && value !== ""
    return (
      <select id={id} className={input} value={other ? "other" : index < 0 ? "" : String(index)} onChange={(e) => onChange(e.target.value === "" ? "" : options[Number(e.target.value)]?.value)} {...name}>
        <option value="">{t("admin.wf.form.choose")}</option>
        {options.map((o, i) => (
          <option key={i} value={i}>
            {o.label}
          </option>
        ))}
        {other ? <option value="other">{plainText(value)}</option> : null}
      </select>
    )
  }
  // A list or an object was written outside the builder: shown, and kept as it is.
  const structured = value !== null && typeof value === "object"
  // A person's id is kept too: typing over it would put another person there, or nobody.
  const kept = structured || field?.kind === "person"
  return (
    <input
      id={id}
      className={kept && field?.kind === "person" ? `${input} bg-muted text-muted-foreground` : input}
      readOnly={kept}
      inputMode={field?.kind === "number" ? "decimal" : "text"}
      value={structured ? JSON.stringify(value) : plainText(value)}
      onChange={(e) => onChange(field?.kind === "number" && e.target.value !== "" ? literalNumber(e.target.value) : literalText(e.target.value), true)}
      {...name}
    />
  )
}

function ManyValues({ t, label, field, value, onChange }: { t: Translate; label: string; field: RecordField | undefined; value: unknown[]; onChange(value: unknown[], typed?: boolean): void }) {
  const focus = useRowFocus()
  const help = React.useId()
  if (field?.kind === "person") {
    return (
      <fieldset className="col-span-full grid gap-1">
        <legend className="text-sm font-medium">{label}</legend>
        {value.map((v, i) => (
          <Literal key={i} t={t} field={field} value={v} label={t("admin.wf.form.valueN", { label, n: i + 1 })} describedBy={help} onChange={() => {}} />
        ))}
        <Help id={help} text={t("admin.wf.form.personInCondition")} />
      </fieldset>
    )
  }
  if (field?.kind === "choice") {
    const options = field.options ?? []
    const unknown = value.filter((v) => !options.some((o) => same(o.value, v)))
    const toggle = (option: unknown, on: boolean) => onChange([...options.map((o) => o.value).filter((v) => (same(v, option) ? on : value.some((x) => same(x, v)))), ...unknown])
    return (
      <fieldset className="col-span-full grid gap-1">
        <legend className="text-sm font-medium">{label}</legend>
        <div className={options.length > 8 ? "max-h-80 overflow-y-auto" : undefined}>
          {options.map((o) => (
            <label key={String(o.value)} className="flex min-h-11 items-center gap-2 text-sm">
              <input type="checkbox" className="size-4" checked={value.some((v) => same(v, o.value))} onChange={(e) => toggle(o.value, e.target.checked)} />
              {o.label}
            </label>
          ))}
        </div>
      </fieldset>
    )
  }
  const rows = value.length > 0 ? value : [""]
  return (
    <fieldset ref={focus.box} className="col-span-full grid gap-1">
      <legend className="text-sm font-medium">{label}</legend>
      {rows.map((v, i) => (
        <div key={i} data-row className="flex gap-1">
          <Literal t={t} field={field} value={v} label={t("admin.wf.form.valueN", { label, n: i + 1 })} onChange={(next, typed) => onChange(rows.map((x, n) => (n === i ? next : x)), typed)} />
          {rows.length > 1 ? (
            <Button variant="ghost" className="size-11 shrink-0" aria-label={t("admin.wf.form.removeValue", { n: i + 1 })} onClick={() => {
              focus.removed(i)
              onChange(rows.filter((_, n) => n !== i))
            }}>
              <Trash2Icon aria-hidden="true" />
            </Button>
          ) : null}
        </div>
      ))}
      <Button variant="ghost" className={link} disabled={rows.length >= 100} onClick={() => {
        focus.added(rows.length)
        onChange([...rows, ""])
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
            {key !== null ? <Literal t={t} field={field} value={set[key]} label={t("admin.wf.form.value")} describedBy={field?.kind === "person" ? `${help}-${key}` : undefined} onChange={(v, typed) => write({ ...set, [key]: v }, typed ? `form:${scope.at}:${control.path}/${key}` : undefined)} /> : null}
            {field?.kind === "person" ? <Help id={`${help}-${key}`} text={t("admin.wf.form.personInSet")} /> : null}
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
