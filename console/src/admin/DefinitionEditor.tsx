import * as React from "react"
import { Button } from "@nava/ui"

import { useT } from "~/i18n/i18n"
import { ErrorList, errorLine, inputClass, problemOf, tagClass, useIdempotencyKey, useUnsavedWarning } from "./common"
import {
  addField, checkFieldKey, clone, editField, fieldOfPointer, kindOf, predictCompat, properties, requiredOf, TAGS, KINDS,
  type ApiFieldError, type Definition, type FieldKind, type Obj,
} from "./model"

interface Props {
  initial: Definition
  /** The published definition the hint compares against; `null` on a create (no hint). */
  base: Definition | null
  submitLabel: string
  /** Publishes. A 412 is handled here: the edits stay and "Load the latest version" is offered. */
  onSubmit: (def: Definition, idempotencyKey: string) => Promise<void>
  /** Discards the edits and loads the newest version. */
  onReload?: () => void
  /** Disables Publish (the caller has something invalid outside this editor). */
  disabled?: boolean
  /** Changes whenever something the caller owns changes: the next publish then uses a new idempotency key. */
  renewOn?: string
  /** Sees a refused publish first. It returns the errors the editor still has to show (the caller showed the rest itself), or `null` to leave all of it to the editor. */
  onRefused?: (e: unknown) => ApiFieldError[] | null
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

function FieldRow({ name, def, errors, onChange }: { name: string; def: Definition; errors: string[]; onChange: (d: Definition) => void }) {
  const t = useT()
  const p = properties(def.schema)[name] as Obj
  const kind = kindOf(p)
  const [open, setOpen] = React.useState(false)
  const [defText, setDefText] = React.useState(p.default === undefined ? "" : String(p.default))
  const [choiceText, setChoiceText] = React.useState(Array.isArray(p.enum) ? (p.enum as unknown[]).join("\n") : "")
  const numeric = kind === "integer" || kind === "number"
  const defBad = defText !== "" && numeric && !Number.isFinite(Number(defText))
  const required = requiredOf(def.schema).includes(name)
  const id = `field-${name}`
  return (
    <li className="flex flex-col gap-2 rounded-md border p-3" data-testid={`field-${name}`}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{typeof p.title === "string" && p.title ? p.title : name}</span>
        <code className="text-xs text-muted-foreground">{name}</code>
        <span className={tagClass}>{kind ? t(`admin.kind.${kind}`) : t("admin.kind.other")}</span>
        {required ? <span className={tagClass}>{t("admin.tag.required")}</span> : null}
        {TAGS.filter((x) => p[x] === true).map((x) => (
          <span key={x} className={tagClass}>
            {t(`admin.tag.${x}`)}
          </span>
        ))}
        <Button type="button" variant="outline" className="ml-auto" aria-expanded={open} aria-controls={`${id}-form`} onClick={() => setOpen(!open)}>
          {t("admin.field.edit", { name })}
        </Button>
      </div>
      {errors.length > 0 ? <ErrorList lines={errors} testId={`${id}-errors`} /> : null}
      {open ? (
        <div id={`${id}-form`} className="grid gap-3 md:grid-cols-2">
          <label className="flex flex-col gap-1 text-sm">
            {t("admin.field.title")}
            <input className={inputClass} value={typeof p.title === "string" ? p.title : ""} onChange={(e) => onChange(editField(def, name, { title: e.target.value }))} />
          </label>
          <label className="flex flex-col gap-1 text-sm">
            {t("admin.field.description")}
            <input className={inputClass} value={typeof p.description === "string" ? p.description : ""} onChange={(e) => onChange(editField(def, name, { description: e.target.value }))} />
          </label>
          {kind === "choice" ? (
            <label className="flex flex-col gap-1 text-sm">
              {t("admin.field.choices")}
              <textarea
                className={`${inputClass} h-24`}
                value={choiceText}
                onChange={(e) => {
                  setChoiceText(e.target.value)
                  onChange(editField(def, name, { choices: e.target.value.split("\n").map((s) => s.trim()).filter(Boolean) }))
                }}
              />
            </label>
          ) : null}
          <label className="flex flex-col gap-1 text-sm">
            {t("admin.field.default")}
            <input
              className={inputClass}
              aria-invalid={defBad}
              value={defText}
              onChange={(e) => {
                setDefText(e.target.value)
                const bad = e.target.value !== "" && numeric && !Number.isFinite(Number(e.target.value))
                if (!bad) onChange(editField(def, name, { default: e.target.value }))
              }}
            />
            {defBad ? <span className="text-destructive">{t("admin.field.defaultBad")}</span> : null}
          </label>
          <div className="flex flex-wrap gap-4 text-sm md:col-span-2">
            <label className="flex items-center gap-2">
              <input type="checkbox" checked={required} onChange={(e) => onChange(editField(def, name, { required: e.target.checked }))} />
              {t("admin.tag.required")}
            </label>
            {TAGS.map((x) => (
              <label key={x} className="flex items-center gap-2">
                <input type="checkbox" checked={p[x] === true} onChange={(e) => onChange(editField(def, name, { tags: { [x]: e.target.checked } }))} />
                {t(`admin.tag.${x}`)}
              </label>
            ))}
          </div>
        </div>
      ) : null}
    </li>
  )
}

function AddField({ def, onAdd }: { def: Definition; onAdd: (key: string, kind: FieldKind, choices: string[]) => void }) {
  const t = useT()
  const [key, setKey] = React.useState("")
  const [kind, setKind] = React.useState<FieldKind>("text")
  const [choices, setChoices] = React.useState("")
  const problem = key === "" ? null : checkFieldKey(key, def.schema)
  const list = choices.split("\n").map((s) => s.trim()).filter(Boolean)
  const ok = key !== "" && problem === null && (kind !== "choice" || list.length > 0)
  return (
    <fieldset className="flex flex-col gap-3 rounded-md border p-3">
      <legend className="px-1 text-sm font-medium">{t("admin.field.add")}</legend>
      <div className="flex flex-wrap items-start gap-3">
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.field.key")}
            <input className={inputClass} aria-invalid={problem !== null} aria-describedby="add-key-error" value={key} onChange={(e) => setKey(e.target.value)} />
          </label>
          <span id="add-key-error" className="text-destructive">
            {problem === "pattern" ? t("admin.field.keyPattern") : problem === "taken" ? t("admin.field.keyTaken") : ""}
          </span>
        </div>
        <label className="flex flex-col gap-1 text-sm">
          {t("admin.field.kind")}
          <select className={inputClass} value={kind} onChange={(e) => setKind(e.target.value as FieldKind)}>
            {KINDS.map((k) => (
              <option key={k} value={k}>
                {t(`admin.kind.${k}`)}
              </option>
            ))}
          </select>
        </label>
        {kind === "choice" ? (
          <label className="flex flex-col gap-1 text-sm">
            {t("admin.field.choices")}
            <textarea className={`${inputClass} h-20`} value={choices} onChange={(e) => setChoices(e.target.value)} />
          </label>
        ) : null}
      </div>
      <Button
        type="button"
        variant="outline"
        className="self-start"
        disabled={!ok}
        onClick={() => {
          onAdd(key, kind, list)
          setKey("")
          setChoices("")
        }}
      >
        {t("admin.field.addButton")}
      </Button>
    </fieldset>
  )
}

/** The field editor: used to create a type (no base) and to publish the next version of one. */
export function DefinitionEditor({ initial, base, submitLabel, onSubmit, onReload, disabled, renewOn, onRefused }: Props) {
  const t = useT()
  const [def, setDef] = React.useState<Definition>(() => clone(initial))
  const [busy, setBusy] = React.useState(false)
  const [errors, setErrors] = React.useState<ApiFieldError[]>([])
  const [top, setTop] = React.useState<string | null>(null)
  const [conflict, setConflict] = React.useState(false)
  const key = useIdempotencyKey()
  const lastRenew = React.useRef(renewOn)
  if (lastRenew.current !== renewOn) {
    lastRenew.current = renewOn
    key.renew()
  }
  const dirty = !same(def, initial)
  useUnsavedWarning(dirty)

  const edit = (next: Definition) => {
    key.renew()
    setDef(next)
  }
  const names = Object.keys(properties(def.schema))
  const byField = new Map<string, string[]>()
  const topLines: string[] = []
  for (const e of errors) {
    const f = fieldOfPointer(e.pointer, names)
    if (f) byField.set(f, [...(byField.get(f) ?? []), errorLine(e)])
    else topLines.push(errorLine(e))
  }
  const compat = base ? predictCompat(base, def) : null

  async function submit() {
    setBusy(true)
    setErrors([])
    setTop(null)
    try {
      await onSubmit(def, key.current())
    } catch (e) {
      const p = problemOf(e)
      const rest = p.conflict ? null : (onRefused?.(e) ?? null)
      if (rest) {
        setErrors(rest)
      } else if (p.conflict) setConflict(true)
      else {
        setErrors(p.fields)
        setTop(p.detail)
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-col gap-4">
      {conflict ? (
        <div role="alert" data-testid="conflict" className="flex flex-col gap-2 rounded-md border border-destructive/40 p-3">
          <p>{t("admin.conflict.body")}</p>
          {onReload ? (
            <Button type="button" variant="outline" className="self-start" onClick={onReload}>
              {t("state.conflict.reload")}
            </Button>
          ) : null}
        </div>
      ) : null}
      {top !== null || topLines.length > 0 ? <ErrorList testId="publish-errors" lines={[...(top ? [top] : []), ...topLines]} /> : null}
      <ul className="flex flex-col gap-2" aria-label={t("admin.fields.title")}>
        {names.map((n) => (
          <FieldRow key={n} name={n} def={def} errors={byField.get(n) ?? []} onChange={edit} />
        ))}
      </ul>
      <AddField def={def} onAdd={(k, kind, choices) => edit(addField(def, k, kind, choices))} />
      <div className="flex flex-wrap items-center gap-3 border-t pt-3">
        {compat ? (
          <p role="status" data-testid="compat" className="text-sm">
            {t(`admin.compat.${compat}`)}
          </p>
        ) : null}
        <Button type="button" className="ml-auto" disabled={busy || disabled === true} onClick={() => void submit()}>
          {submitLabel}
        </Button>
      </div>
    </div>
  )
}
