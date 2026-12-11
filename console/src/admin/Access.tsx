import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type AccessPolicy } from "@nava/sdk"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT, type Translate } from "~/i18n/i18n"
import { ApiErrorState, Spinner } from "~/states/states"
import { Explainer } from "./Explainer"
import { ErrorList, errorLine, IdSetEditor, inputClass, problemOf, tagClass, useIdLabels, useIdempotencyKey, useTenantId, useType, useUnsavedWarning } from "./common"
import {
  COLUMNS, docOf, draftOf, EMPTY_DOC, isUnknownField, maskDraftOf, masksOf, OPS, properties, ruleErrors, writeOutsideRead,
  type ApiFieldError, type Column, type Condition, type Doc, type Form, type MaskDraft, type Obj, type Policy, type RuleDraft, type Who,
} from "./model"

const OPERATORS = ["eq", "in"] as const

interface Loaded {
  version: number
  doc: Doc
  masks: unknown[]
}

function fromPolicy(p: AccessPolicy | null): Loaded {
  return p ? { version: p.version, doc: p.rules as unknown as Doc, masks: p.masks as unknown[] } : { version: 0, doc: EMPTY_DOC, masks: [] }
}

/** The policy, `null` when none is published (a 404 is not an error here). */
function useAccess(key: string) {
  const api = useApi()
  const tenant = useTenantId()
  return useQuery<AccessPolicy | null>({
    queryKey: ["admin", "access", tenant, key],
    queryFn: async () => {
      try {
        return await api.access.get(key)
      } catch (e) {
        if (e instanceof NavaProblem && e.status === 404) return null
        throw e
      }
    },
  })
}

function whoText(t: Translate, w: Who, label: ReturnType<typeof useIdLabels>): string {
  switch (w.kind) {
    case "member_of": return t("admin.rule.who.memberOf", { names: [...w.groups.map(label.group), ...w.users.map(label.user)].join(", ") })
    case "requester": return t("admin.rule.who.requester")
    case "assignee": return t("admin.rule.who.assignee")
    case "shared": return t("admin.rule.who.shared")
  }
}

function RuleSentence({ r }: { r: RuleDraft }) {
  const t = useT()
  const label = useIdLabels()
  if (!r.form) return <span>{t("admin.rule.json")}</span>
  const who = r.form.who.map((w) => whoText(t, w, label)).join(t("admin.rule.or"))
  const conds = r.form.conditions.map((c) => `${c.column} ${c.op} ${c.caller || c.values.join(", ")}`).join("; ")
  return <span>{conds ? t("admin.rule.sentenceWhen", { who, conds }) : t("admin.rule.sentence", { who })}</span>
}

function WhoEditor({ form, onChange }: { form: Form; onChange: (f: Form) => void }) {
  const t = useT()
  const has = (k: Who["kind"]) => form.who.some((w) => w.kind === k)
  const toggle = (k: "requester" | "assignee" | "shared", on: boolean) => onChange({ ...form, who: on ? [...form.who, { kind: k }] : form.who.filter((w) => w.kind !== k) })
  const member = form.who.find((w) => w.kind === "member_of")
  return (
    <fieldset className="flex flex-col gap-2 rounded-md border p-3">
      <legend className="px-1 text-sm font-medium">{t("admin.rule.whoLegend")}</legend>
      {(["requester", "assignee", "shared"] as const).map((k) => (
        <label key={k} className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={has(k)} onChange={(e) => toggle(k, e.target.checked)} />
          {t(`admin.rule.who.${k}`)}
        </label>
      ))}
      <IdSetEditor
        label={t("admin.rule.memberOf")}
        value={{ groups: member?.kind === "member_of" ? member.groups : [], users: member?.kind === "member_of" ? member.users : [] }}
        onChange={(v) => {
          const rest = form.who.filter((w) => w.kind !== "member_of")
          onChange({ ...form, who: v.groups.length + v.users.length === 0 ? rest : [{ kind: "member_of", ...v }, ...rest] })
        }}
      />
    </fieldset>
  )
}

function ConditionEditor({ c, onChange, onRemove }: { c: Condition; onChange: (c: Condition) => void; onRemove: () => void }) {
  const t = useT()
  const mode = c.caller || "values"
  return (
    <div className="flex flex-wrap items-center gap-2">
      <select aria-label={t("admin.cond.column")} className={`${inputClass} w-auto`} value={c.column} onChange={(e) => onChange({ ...c, column: e.target.value as Column })}>
        {COLUMNS.map((x) => (
          <option key={x}>{x}</option>
        ))}
      </select>
      <select aria-label={t("admin.cond.op")} className={`${inputClass} w-auto`} value={c.op} onChange={(e) => onChange({ ...c, op: e.target.value as "eq" | "in" })}>
        {OPERATORS.map((o) => (
          <option key={o}>{o}</option>
        ))}
      </select>
      <select
        aria-label={t("admin.cond.value")}
        className={`${inputClass} w-auto`}
        value={mode}
        onChange={(e) => onChange({ ...c, caller: e.target.value === "values" ? "" : (e.target.value as "self" | "my_groups") })}
      >
        <option value="values">{t("admin.cond.values")}</option>
        <option value="self">{t("admin.cond.self")}</option>
        <option value="my_groups">{t("admin.cond.myGroups")}</option>
      </select>
      {!c.caller ? (
        <input aria-label={t("admin.cond.valuesList")} className={`${inputClass} w-64`} value={c.values.join(", ")} onChange={(e) => onChange({ ...c, values: e.target.value.split(",").map((s) => s.trim()).filter(Boolean) })} />
      ) : null}
      <Button type="button" variant="outline" onClick={onRemove}>
        {t("admin.cond.remove")}
      </Button>
    </div>
  )
}

function RuleForm({ r, all, states, errors, onChange }: { r: RuleDraft; all: RuleDraft[]; states: string[]; errors: string[]; onChange: (r: RuleDraft) => void }) {
  const t = useT()
  const set = (p: Partial<RuleDraft>) => onChange({ ...r, ...p, touched: true })
  const bad = ruleErrors(r, all)
  const transitionOnly = r.ops.length === 1 && r.ops[0] === "transition"
  return (
    <div className="flex flex-col gap-3 border-t pt-3" data-testid={`rule-form-${r.name}`}>
      <ErrorList lines={errors} />
      <label className="flex flex-col gap-1 text-sm">
        {t("admin.rule.name")}
        <input className={inputClass} aria-invalid={bad.includes("name") || bad.includes("duplicate")} value={r.name} onChange={(e) => set({ name: e.target.value })} />
        <span className="text-destructive">{bad.includes("name") ? t("admin.rule.nameBad") : bad.includes("duplicate") ? t("admin.rule.nameDup") : ""}</span>
      </label>
      <fieldset className="flex flex-wrap gap-4 text-sm">
        <legend className="mb-1 font-medium">{t("admin.rule.ops")}</legend>
        {OPS.map((o) => (
          <label key={o} className="flex items-center gap-2">
            <input type="checkbox" checked={r.ops.includes(o)} onChange={(e) => set({ ops: e.target.checked ? [...r.ops, o] : r.ops.filter((x) => x !== o) })} />
            {o}
          </label>
        ))}
        {bad.includes("transition-alone") ? <span className="w-full text-destructive">{t("admin.rule.transitionAlone")}</span> : null}
      </fieldset>
      {transitionOnly ? (
        <fieldset className="flex flex-wrap gap-4 text-sm">
          <legend className="mb-1 font-medium">{t("admin.rule.to")}</legend>
          {states.map((s) => (
            <label key={s} className="flex items-center gap-2">
              <input type="checkbox" checked={r.to.includes(s)} onChange={(e) => set({ to: e.target.checked ? [...r.to, s] : r.to.filter((x) => x !== s) })} />
              {s}
            </label>
          ))}
        </fieldset>
      ) : null}
      {r.form ? (
        <>
          <WhoEditor form={r.form} onChange={(form) => set({ form })} />
          {bad.includes("who") ? <p className="text-sm text-destructive">{t("admin.rule.whoRequired")}</p> : null}
          <div className="flex flex-col gap-2">
            <span className="text-sm font-medium">{t("admin.rule.conditions")}</span>
            {r.form.conditions.map((c, i) => (
              <ConditionEditor
                key={i}
                c={c}
                onChange={(n) => set({ form: { ...r.form!, conditions: r.form!.conditions.map((x, j) => (j === i ? n : x)) } })}
                onRemove={() => set({ form: { ...r.form!, conditions: r.form!.conditions.filter((_, j) => j !== i) } })}
              />
            ))}
            <Button type="button" variant="outline" className="self-start" onClick={() => set({ form: { ...r.form!, conditions: [...r.form!.conditions, { column: "state", op: "eq", values: [], caller: "" }] } })}>
              {t("admin.cond.add")}
            </Button>
          </div>
        </>
      ) : (
        <label className="flex flex-col gap-1 text-sm">
          {t("admin.rule.whenJson")}
          <textarea className={`${inputClass} h-40 font-mono`} aria-invalid={bad.includes("json")} value={r.whenText} onChange={(e) => set({ whenText: e.target.value })} />
          <span className="text-destructive" role={bad.includes("json") ? "alert" : undefined}>
            {bad.includes("json") ? t("admin.json.invalid") : ""}
          </span>
        </label>
      )}
    </div>
  )
}

function MaskEditor({ m, fields, errors, onChange }: { m: MaskDraft; fields: string[]; errors: string[]; onChange: (m: MaskDraft) => void }) {
  const t = useT()
  const unknown = isUnknownField(m, { properties: Object.fromEntries(fields.map((f) => [f, {}])) })
  const outside = writeOutsideRead(m)
  return (
    <li className="flex flex-col gap-2 rounded-md border p-3" data-testid={`mask-${m.field}`}>
      <ErrorList lines={errors} />
      <div className="flex flex-wrap items-center gap-3">
        {m.orig !== null ? (
          // A mask the server returned keeps its field: moving it would unmask the old field. Remove it and add a new one instead.
          <span>
            <code>{m.field}</code> {unknown ? <span className={tagClass}>{t("admin.mask.unknown")}</span> : null}
          </span>
        ) : (
          <label className="flex items-center gap-2 text-sm">
            {t("admin.mask.field")}
            <select className={`${inputClass} w-auto`} value={m.field} onChange={(e) => onChange({ ...m, field: e.target.value })}>
              <option value="">{t("admin.mask.pick")}</option>
              {fields.map((f) => (
                <option key={f}>{f}</option>
              ))}
            </select>
          </label>
        )}
        <Button type="button" variant="outline" className="ml-auto" onClick={() => onChange({ ...m, removed: true })}>
          {t("admin.mask.remove", { field: m.field || "?" })}
        </Button>
      </div>
      <IdSetEditor label={t("admin.mask.read", { field: m.field || "?" })} value={m.read} onChange={(read) => onChange({ ...m, read })} />
      <IdSetEditor label={t("admin.mask.write", { field: m.field || "?" })} value={m.write} onChange={(write) => onChange({ ...m, write })} />
      {outside ? <p className="text-sm text-destructive">{t("admin.mask.writeOutside")}</p> : null}
    </li>
  )
}

function Editor({ typeKey, loaded, onReload }: { typeKey: string; loaded: Loaded; onReload: () => void }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const type = useType(typeKey)
  const tenant = useTenantId()
  const idem = useIdempotencyKey()
  const [version, setVersion] = React.useState(loaded.version)
  const [base, setBase] = React.useState(loaded.doc)
  const [rules, setRules] = React.useState<RuleDraft[]>(() => loaded.doc.policies.map(draftOf))
  const [masks, setMasks] = React.useState<MaskDraft[]>(() => loaded.masks.map(maskDraftOf))
  const [condText, setCondText] = React.useState<string | null>(null)
  const [open, setOpen] = React.useState<string | null>(null)
  const [dirty, setDirty] = React.useState(false)
  const [busy, setBusy] = React.useState(false)
  const [conflict, setConflict] = React.useState(false)
  const [top, setTop] = React.useState<string | null>(null)
  const [errors, setErrors] = React.useState<ApiFieldError[]>([])
  const [warnings, setWarnings] = React.useState<{ pointer: string; code: string }[]>([])
  const [saved, setSaved] = React.useState(false)
  useUnsavedWarning(dirty)

  const touch = () => {
    idem.renew()
    setDirty(true)
    setSaved(false)
  }
  const fields = Object.keys(properties((type.data?.schema ?? {}) as Obj))
  const states = ((type.data?.states as { states?: string[] } | undefined)?.states ?? []) as string[]
  const live = masks.filter((m) => !m.removed)

  const condBad = (() => {
    if (condText === null) return false
    try { return !Array.isArray(JSON.parse(condText)) } catch { return true }
  })()
  const invalid = condBad || rules.some((r) => r.touched && ruleErrors(r, rules).length > 0) || live.some((m) => m.field === "" || writeOutsideRead(m))

  // Server errors and warnings by the rule or mask their pointer names.
  const forRule = (i: number, list: { pointer?: string }[]) => list.filter((e) => new RegExp(`/policies/${i}(/|$)`).test(e.pointer ?? ""))
  const forMask = (i: number, list: { pointer?: string }[]) => list.filter((e) => new RegExp(`/masks/${i}(/|$)`).test(e.pointer ?? ""))
  const lineOf = (e: { pointer?: string; rule?: string; code?: string }) => errorLine(e)
  const named = new Set<unknown>()
  for (const e of [...errors, ...warnings]) {
    if (/\/policies\/\d+/.test(e.pointer ?? "") || /\/masks\/\d+/.test(e.pointer ?? "")) named.add(e)
  }
  const topLines = [...(top ? [top] : []), ...errors.filter((e) => !named.has(e)).map(errorLine), ...warnings.filter((e) => !named.has(e)).map(lineOf)]

  async function save() {
    setBusy(true)
    setTop(null)
    setErrors([])
    setWarnings([])
    try {
      const out = await api.access.put(typeKey, { rules: docOf(base, rules, condText), masks: masksOf(masks) }, { version, idempotencyKey: idem.current() })
      const next = fromPolicy(out)
      setVersion(next.version)
      setBase(next.doc)
      setRules(next.doc.policies.map(draftOf))
      setMasks(next.masks.map(maskDraftOf))
      setCondText(null)
      setWarnings(out.warnings ?? [])
      setDirty(false)
      setSaved(true)
      setOpen(null)
      qc.setQueryData(["admin", "access", tenant, typeKey], out)
      await qc.invalidateQueries({ queryKey: ["admin", "access-masks"] })
    } catch (e) {
      const p = problemOf(e)
      if (p.conflict) setConflict(true)
      else {
        setTop(p.detail)
        setErrors(p.fields)
      }
    } finally {
      setBusy(false)
    }
  }

  const rulesWarn = (i: number) => [...forRule(i, errors).map((e) => lineOf(e as ApiFieldError)), ...forRule(i, warnings).map((e) => lineOf(e as ApiFieldError))]
  const masksWarn = (i: number) => [...forMask(i, errors).map((e) => lineOf(e as ApiFieldError)), ...forMask(i, warnings).map((e) => lineOf(e as ApiFieldError))]
  // Mask pointers count the masks as sent: the ones not removed, in order.
  const liveIndex = new Map(live.map((m, i) => [m.id, i]))

  return (
    <div className="flex flex-col gap-6">
      {loaded.version === 0 && version === 0 ? <p data-testid="no-policy" role="status">{t("admin.access.none")}</p> : null}
      {conflict ? (
        <div role="alert" data-testid="conflict" className="flex flex-col gap-2 rounded-md border border-destructive/40 p-3">
          <p>{t("admin.conflict.body")}</p>
          <Button type="button" variant="outline" className="self-start" onClick={onReload}>
            {t("state.conflict.reload")}
          </Button>
        </div>
      ) : null}
      <ErrorList testId="save-errors" lines={topLines} />
      {saved ? <p role="status">{t("admin.access.saved", { version })}</p> : null}

      <section aria-label={t("admin.access.rules")} className="flex flex-col gap-3">
        <h2 className="text-lg font-semibold">{t("admin.access.rules")}</h2>
        <ul className="flex flex-col gap-2">
          {rules.map((r, i) => (
            <li key={r.id} className="flex flex-col gap-2 rounded-md border p-3" data-testid={`rule-${r.name || "new"}`}>
              <div className="flex flex-wrap items-center gap-2">
                <strong>{r.name || t("admin.rule.unnamed")}</strong>
                {r.ops.map((o) => (
                  <span key={o} className={tagClass}>
                    {o}
                  </span>
                ))}
                <RuleSentence r={r} />
                <span className="ml-auto flex gap-2">
                  <Button type="button" variant="outline" aria-expanded={open === r.id} onClick={() => setOpen(open === r.id ? null : r.id)}>
                    {t("admin.rule.edit", { name: r.name || "?" })}
                  </Button>
                  <Button type="button" variant="outline" onClick={() => { touch(); setRules(rules.filter((x) => x.id !== r.id)) }}>
                    {t("admin.rule.remove", { name: r.name || "?" })}
                  </Button>
                </span>
              </div>
              {open !== r.id && rulesWarn(i).length > 0 ? <ErrorList lines={rulesWarn(i)} /> : null}
              {open === r.id ? (
                <RuleForm r={r} all={rules} states={states} errors={rulesWarn(i)} onChange={(n) => { touch(); setRules(rules.map((x) => (x.id === r.id ? n : x))) }} />
              ) : null}
            </li>
          ))}
        </ul>
        <Button type="button" variant="outline" className="self-start" onClick={() => { const d = draftOf(null); touch(); setRules([...rules, d]); setOpen(d.id) }}>
          {t("admin.rule.add")}
        </Button>
        <details>
          <summary className="cursor-pointer text-sm">{t("admin.access.namedConditions")}</summary>
          <label className="mt-2 flex flex-col gap-1 text-sm">
            {t("admin.access.namedConditionsJson")}
            <textarea
              className={`${inputClass} h-32 font-mono`}
              aria-invalid={condBad}
              value={condText ?? JSON.stringify(base.conditions, null, 2)}
              onChange={(e) => { touch(); setCondText(e.target.value) }}
            />
            <span className="text-destructive" role={condBad ? "alert" : undefined}>{condBad ? t("admin.json.invalid") : ""}</span>
          </label>
        </details>
      </section>

      <section aria-label={t("admin.access.masks")} className="flex flex-col gap-3">
        <h2 className="text-lg font-semibold">{t("admin.access.masks")}</h2>
        <p className="text-sm text-muted-foreground">{t("admin.access.masksHelp")}</p>
        <ul className="flex flex-col gap-2">
          {live.map((m) => (
            <MaskEditor key={m.id} m={m} fields={fields} errors={masksWarn(liveIndex.get(m.id) ?? -1)} onChange={(n) => { touch(); setMasks(masks.map((x) => (x.id === m.id ? n : x))) }} />
          ))}
        </ul>
        <Button type="button" variant="outline" className="self-start" onClick={() => { touch(); setMasks([...masks, maskDraftOf(null)]) }}>
          {t("admin.mask.add")}
        </Button>
      </section>

      <div className="flex items-center gap-3 border-t pt-3">
        <Button type="button" disabled={busy || invalid} onClick={() => void save()}>
          {t("admin.access.save")}
        </Button>
        {invalid ? <span className="text-sm text-muted-foreground">{t("admin.access.fixFirst")}</span> : null}
      </div>

      <Explainer typeKey={typeKey} unsaved={dirty} />
    </div>
  )
}

export function Access({ typeKey }: { typeKey: string }) {
  const t = useT()
  const q = useAccess(typeKey)
  const [loads, setLoads] = React.useState(0)
  if (q.isPending) return <Spinner />
  if (q.error && q.data === undefined) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  if (q.data === undefined) return <Spinner />
  return (
    <div className="flex max-w-4xl flex-col gap-4">
      <div className="flex items-center gap-3">
        <h1 className="text-xl font-semibold">{t("admin.access.title", { key: typeKey })}</h1>
        <Link to="/admin/types/$key" params={{ key: typeKey }} className="text-sm underline">
          {t("admin.access.back")}
        </Link>
      </div>
      <Editor key={loads} typeKey={typeKey} loaded={fromPolicy(q.data)} onReload={() => void q.refetch().then(() => setLoads((n) => n + 1))} />
    </div>
  )
}

export type { Policy }
