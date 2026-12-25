import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type AccessChangeReason, type AccessChangeRequest, type AccessEvaluation, type AccessPolicy } from "@nava/sdk"
import { Button } from "@nava/ui"
import { formSchemaOf } from "@nava/forms-core"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT, type Translate } from "~/i18n/i18n"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner } from "~/states/states"
import { hasProblems, reasonText } from "./approval"
import { tone, ZoneCaption } from "./approvalUi"
import { ImpactPanel, type EvalStatus } from "./ImpactPanel"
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

/** A server message with the id of the rule or mask its pointer names (`null`: names none, or none that was sent). */
interface Tagged { line: ApiFieldError; target: string | null }

function tag(list: readonly ApiFieldError[], ruleIds: readonly string[], maskIds: readonly string[]): Tagged[] {
  return list.flatMap((line): Tagged[] => {
    const ptr = line.pointer ?? ""
    const rule = /\/policies\/(\d+)(?:\/|$)/.exec(ptr)
    const mask = /\/masks\/(\d+)(?:\/|$)/.exec(ptr)
    if (!rule && !mask) return [{ line, target: null }]
    const id = rule ? ruleIds[Number(rule[1])] : maskIds[Number(mask![1])]
    return [{ line, target: id ?? null }]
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

function RuleSentence({ r, label }: { r: RuleDraft; label: ReturnType<typeof useIdLabels> }) {
  const t = useT()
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

const splitValues = (s: string) => s.split(",").map((x) => x.trim()).filter(Boolean)

function ConditionEditor({ c, onChange, onRemove }: { c: Condition; onChange: (c: Condition) => void; onRemove: () => void }) {
  const t = useT()
  const mode = c.caller || "values"
  // The typed text stays as typed (a comma at the end is not lost); the rule gets the split, trimmed values.
  const [text, setText] = React.useState(c.values.join(", "))
  // The values this input last sent: the text is rebuilt only when the values changed some other way (a removed condition shifts the rows).
  const sent = React.useRef(c.values)
  if (JSON.stringify(c.values) !== JSON.stringify(sent.current)) {
    sent.current = c.values
    setText(c.values.join(", "))
  }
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
        <input aria-label={t("admin.cond.valuesList")} className={`${inputClass} w-64`} value={text} onChange={(e) => { const values = splitValues(e.target.value); sent.current = values; setText(e.target.value); onChange({ ...c, values }) }} />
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

/** A field a mask may name; `category` ones come from the form schema (ADR-015 D7). */
interface MaskField {
  key: string
  title: string
  category: boolean
}

function MaskOptions({ fields }: { fields: MaskField[] }) {
  const t = useT()
  const category = fields.filter((f) => f.category)
  // A type without categories lists plain keys, as before.
  if (category.length === 0) return fields.map((f) => <option key={f.key}>{f.key}</option>)
  const option = (f: MaskField) => (
    <option key={f.key} value={f.key}>
      {t(f.category ? "admin.mask.categoryOption" : "admin.mask.option", { title: f.title, key: f.key })}
    </option>
  )
  return (
    <>
      <optgroup label={t("admin.mask.sharedGroup")}>{fields.filter((f) => !f.category).map(option)}</optgroup>
      <optgroup label={t("admin.mask.categoryGroup")}>{category.map(option)}</optgroup>
    </>
  )
}

function MaskEditor({ m, fields, errors, onChange }: { m: MaskDraft; fields: MaskField[]; errors: string[]; onChange: (m: MaskDraft) => void }) {
  const t = useT()
  const unknown = isUnknownField(m, { properties: Object.fromEntries(fields.map((f) => [f.key, {}])) })
  const category = fields.find((f) => f.key === m.field && f.category)
  const outside = writeOutsideRead(m)
  return (
    <li className="flex flex-col gap-2 rounded-md border bg-card p-3" data-testid={`mask-${m.field}`}>
      <ErrorList lines={errors} />
      <div className="flex flex-wrap items-center gap-3">
        {m.orig !== null ? (
          // A mask the server returned keeps its field: moving it would unmask the old field. Remove it and add a new one instead.
          <span>
            {category ? <span className="mr-1 font-medium">{category.title}</span> : null}
            <code>{m.field}</code> {category ? <span className={tagClass}>{t("admin.mask.categoryTag")}</span> : null} {unknown ? <span className={tagClass}>{t("admin.mask.unknown")}</span> : null}
          </span>
        ) : (
          <label className="flex items-center gap-2 text-sm">
            {t("admin.mask.field")}
            <select className={`${inputClass} w-auto`} value={m.field} onChange={(e) => onChange({ ...m, field: e.target.value })}>
              <option value="">{t("admin.mask.pick")}</option>
              <MaskOptions fields={fields} />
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

function Editor({ typeKey, loaded, onReload, filed, onFiled, onEdit }: { typeKey: string; loaded: Loaded; onReload: () => void; filed: AccessChangeRequest | null; onFiled: (r: AccessChangeRequest) => void; onEdit: () => void }) {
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
  const [errors, setErrors] = React.useState<Tagged[]>([])
  const [warnings, setWarnings] = React.useState<Tagged[]>([])
  const [saved, setSaved] = React.useState(false)
  // The second-approval refusal (409) of the last publish: why the change widens access.
  const [needed, setNeeded] = React.useState<readonly AccessChangeReason[] | null>(null)
  const [evaluation, setEvaluation] = React.useState<AccessEvaluation | null>(null)
  const [evalStatus, setEvalStatus] = React.useState<EvalStatus>("idle")
  const filing = useIdempotencyKey()
  const neededRef = React.useRef<HTMLDivElement>(null)
  useUnsavedWarning(dirty)
  React.useEffect(() => {
    if (needed) neededRef.current?.focus()
  }, [needed])

  const touch = () => {
    idem.renew()
    filing.renew()
    setNeeded(null)
    onEdit()
    setDirty(true)
    setSaved(false)
  }
  const shared = properties((type.data?.schema ?? {}) as Obj)
  const fields: MaskField[] = Object.entries(properties(formSchemaOf(type.data))).map(([key, p]) => {
    const title = (p as Obj).title
    return { key, title: typeof title === "string" && title ? title : key, category: !Object.hasOwn(shared, key) }
  })
  const states = ((type.data?.states as { states?: string[] } | undefined)?.states ?? []) as string[]
  const live = masks.filter((m) => !m.removed)
  // Names of the people the rules mention, looked up once for all the sentences.
  const labels = useIdLabels(rules.flatMap((r) => r.form?.who.flatMap((w) => (w.kind === "member_of" ? w.users : [])) ?? []))

  const condBad = (() => {
    if (condText === null) return false
    try { return !Array.isArray(JSON.parse(condText)) } catch { return true }
  })()
  const invalid = condBad || rules.some((r) => r.touched && ruleErrors(r, rules).length > 0) || live.some((m) => m.field === "" || writeOutsideRead(m))

  // The live dry run (A1-9): while the draft is edited, 300 ms after the last change. A failed or rate-limited check never blocks editing.
  const skipEval = !dirty || condBad || conflict || live.some((m) => m.field === "")
  React.useEffect(() => {
    if (skipEval) {
      setEvalStatus("idle")
      if (!dirty) setEvaluation(null)
      return
    }
    let alive = true
    const timer = setTimeout(() => {
      setEvalStatus("pending")
      let body: { document: unknown; masks: unknown }
      try {
        body = { document: docOf(base, rules, condText), masks: masksOf(masks) }
      } catch {
        setEvalStatus("idle")
        return
      }
      api.access
        .evaluate(typeKey, body, { version })
        .then((out) => {
          if (!alive) return
          setEvaluation(out)
          setEvalStatus("ok")
        })
        .catch((e: unknown) => {
          if (!alive) return
          if (e instanceof NavaProblem && e.status === 412) setConflict(true)
          setEvalStatus(e instanceof NavaProblem && e.status === 429 ? "limited" : "failed")
        })
    }, 300)
    return () => {
      alive = false
      clearTimeout(timer)
    }
  }, [api, typeKey, base, rules, masks, condText, version, dirty, skipEval])
  // The server's sentence is shown as it is, without its JSON pointer: the pointer only says which card to put it on.
  const evalProblems = evaluation && evalStatus !== "pending" ? tag(evaluation.problems.map((p) => ({ pointer: p.pointer, message: p.message })), rules.map((r) => r.id), live.map((m) => m.id)).map((m) => ({ ...m, line: { message: m.line.message } })) : []

  // A message belongs to the rule or mask it was returned for, whatever its position is now. One whose
  // rule or mask is gone is dropped; one that names neither goes at the top.
  const on = (id: string) => [...errors, ...warnings, ...evalProblems].filter((m) => m.target === id).map((m) => errorLine(m.line))
  const topLines = [...(top ? [top] : []), ...[...errors, ...warnings, ...evalProblems].filter((m) => m.target === null).map((m) => errorLine(m.line))]

  async function save() {
    setBusy(true)
    setTop(null)
    setErrors([])
    setWarnings([])
    // Pointers count what is sent: every rule, and the masks not removed.
    const sentRules = rules.map((r) => r.id)
    const sentMasks = live.map((m) => m.id)
    try {
      const out = await api.access.put(typeKey, { rules: docOf(base, rules, condText), masks: masksOf(masks) }, { version, idempotencyKey: idem.current() })
      const next = fromPolicy(out)
      const nextRules = next.doc.policies.map(draftOf)
      const nextMasks = next.masks.map(maskDraftOf)
      setVersion(next.version)
      setBase(next.doc)
      setRules(nextRules)
      setMasks(nextMasks)
      setCondText(null)
      setNeeded(null)
      setEvaluation(null)
      setWarnings(tag(out.warnings ?? [], nextRules.map((r) => r.id), nextMasks.map((m) => m.id)))
      setDirty(false)
      setSaved(true)
      setOpen(null)
      qc.setQueryData(["admin", "access", tenant, typeKey], out)
      await qc.invalidateQueries({ queryKey: ["admin", "access-masks"] })
    } catch (e) {
      idem.refused(e)
      const p = problemOf(e)
      if (p.conflict) setConflict(true)
      else if (e instanceof NavaProblem && e.status === 409 && e.code === "second_approval_required") setNeeded(e.reasons ?? [])
      else {
        setTop(p.detail)
        setErrors(tag(p.fields, sentRules, sentMasks))
      }
    } finally {
      setBusy(false)
    }
  }

  async function requestApproval() {
    setBusy(true)
    setTop(null)
    try {
      const req = await api.accessChangeRequests.fileAcl(typeKey, { document: docOf(base, rules, condText), masks: masksOf(masks), base_acl_version: version }, { idempotencyKey: filing.current() })
      void qc.invalidateQueries({ queryKey: ["admin", "access-requests"] })
      onFiled(req)
    } catch (e) {
      filing.refused(e)
      const p = problemOf(e)
      if (p.conflict) setConflict(true)
      else setTop(p.detail)
    } finally {
      setBusy(false)
    }
  }
  const titles = Object.fromEntries(fields.map((f) => [f.key, f.title]))

  return (
    <div className="flex flex-col gap-6">
      {filed ? (
        <div role="status" data-testid="request-filed" className={`flex flex-col gap-1 rounded-md border p-3 ${tone("success")}`}>
          <strong>{t("approval.filed.title")}</strong>
          <p className="text-sm">{t("approval.filed.body")} <TenantDateTime value={filed.expires_at} /></p>
          <ZoneCaption />
          <Link to="/admin/access-change-requests/$id" params={{ id: filed.id }} className="w-fit text-sm underline">
            {t("approval.filed.view")}
          </Link>
        </div>
      ) : null}
      {needed ? (
        <div ref={neededRef} tabIndex={-1} role="alert" data-testid="needs-approval" className={`flex flex-col gap-2 rounded-md border p-3 ${tone("warning")}`}>
          <strong>{t("approval.needed.title")}</strong>
          <p className="text-sm">{t("approval.needed.body")}</p>
          <ul className="list-disc pl-5 text-sm">
            {needed.map((r, i) => (
              <li key={i}>{reasonText(t, r, (n) => rules[n]?.name)}</li>
            ))}
          </ul>
          <div className="flex gap-2">
            <Button type="button" disabled={busy} onClick={() => void requestApproval()}>
              {t("approval.needed.request")}
            </Button>
            <Button type="button" variant="outline" onClick={() => setNeeded(null)}>
              {t("approval.needed.keep")}
            </Button>
          </div>
        </div>
      ) : null}
      {loaded.version === 0 && version === 0 ? <p data-testid="no-policy" role="status">{t("admin.access.none")}</p> : null}
      {conflict ? (
        <div role="alert" data-testid="conflict" className={`flex flex-col gap-2 rounded-md border p-3 ${tone("danger")}`}>
          <p>{t("admin.conflict.body")}</p>
          <Button type="button" variant="outline" className="self-start" onClick={onReload}>
            {t("state.conflict.reload")}
          </Button>
        </div>
      ) : null}
      <ErrorList testId="save-errors" lines={topLines} />
      {saved ? <p role="status">{t("admin.access.saved", { version })}</p> : null}

      <div className="grid gap-6 lg:grid-cols-12">
      <div className="flex min-w-0 flex-col gap-6 lg:col-span-7">
      <section aria-label={t("admin.access.rules")} className="flex flex-col gap-3">
        <h2 className="text-lg font-semibold">{t("admin.access.rules")}</h2>
        <ul className="flex flex-col gap-2">
          {rules.map((r) => (
            <li key={r.id} className="flex flex-col gap-2 rounded-md border bg-card p-3" data-testid={`rule-${r.name || "new"}`}>
              <div className="flex flex-wrap items-center gap-2">
                <strong>{r.name || t("admin.rule.unnamed")}</strong>
                {r.ops.map((o) => (
                  <span key={o} className={tagClass}>
                    {o}
                  </span>
                ))}
                <RuleSentence r={r} label={labels} />
                <span className="ml-auto flex min-w-0 flex-wrap justify-end gap-2">
                  <Button type="button" variant="outline" aria-expanded={open === r.id} onClick={() => setOpen(open === r.id ? null : r.id)}>
                    {t("admin.rule.edit", { name: r.name || "?" })}
                  </Button>
                  <Button type="button" variant="outline" onClick={() => { touch(); setRules(rules.filter((x) => x.id !== r.id)) }}>
                    {t("admin.rule.remove", { name: r.name || "?" })}
                  </Button>
                </span>
              </div>
              {open !== r.id && on(r.id).length > 0 ? <ErrorList lines={on(r.id)} /> : null}
              {open === r.id ? (
                <RuleForm r={r} all={rules} states={states} errors={on(r.id)} onChange={(n) => { touch(); setRules(rules.map((x) => (x.id === r.id ? n : x))) }} />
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
            <MaskEditor key={m.id} m={m} fields={fields} errors={on(m.id)} onChange={(n) => { touch(); setMasks(masks.map((x) => (x.id === m.id ? n : x))) }} />
          ))}
        </ul>
        <Button type="button" variant="outline" className="self-start" onClick={() => { touch(); setMasks([...masks, maskDraftOf(null)]) }}>
          {t("admin.mask.add")}
        </Button>
      </section>

      <div className="flex items-center gap-3 border-t pt-3">
        <Button type="button" disabled={busy || invalid || hasProblems(evaluation) && evalStatus !== "pending"} onClick={() => void save()}>
          {t("admin.access.save")}
        </Button>
        {invalid ? <span className="text-sm text-muted-foreground">{t("admin.access.fixFirst")}</span> : null}
      </div>

      <Explainer typeKey={typeKey} unsaved={dirty} version={version} />
      </div>
      <div className="min-w-0 lg:sticky lg:top-6 lg:col-span-5 lg:self-start">
        <ImpactPanel status={evalStatus} evaluation={evaluation} policyName={(n) => rules[n]?.name} titles={titles} />
      </div>
      </div>
    </div>
  )
}

export function Access({ typeKey }: { typeKey: string }) {
  const t = useT()
  const q = useAccess(typeKey)
  const [loads, setLoads] = React.useState(0)
  const [filed, setFiled] = React.useState<AccessChangeRequest | null>(null)
  if (q.isPending) return <Spinner />
  // A failed background refresh keeps the editor and its unsaved draft on screen (see isBlocking).
  if (isBlocking(q.error, q.data !== undefined)) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  if (q.data === undefined) return <Spinner />
  return (
    <div className="flex max-w-6xl flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{t("admin.access.title", { key: typeKey })}</h1>
        <Link to="/admin/types/$key" params={{ key: typeKey }} className="text-sm underline">
          {t("admin.access.back")}
        </Link>
      </div>
      <Editor key={loads} typeKey={typeKey} loaded={fromPolicy(q.data)} filed={filed} onFiled={(r) => { setFiled(r); setLoads((n) => n + 1) }} onEdit={() => setFiled(null)} onReload={() => void q.refetch().then(() => { setFiled(null); setLoads((n) => n + 1) })} />
    </div>
  )
}

export type { Policy }
