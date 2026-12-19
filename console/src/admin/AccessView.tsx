// TICK-1429 (ADR-012-A1 A1-8): what an access request says, in full: rules, named conditions and masks, who and what.
// Shown to the approver as a before/after diff when the published version is the one the request was filed against,
// and as the request's stored content otherwise. Ids become group paths and names; no record value is ever here.
import type * as React from "react"
import type { AccessPolicy } from "@nava/sdk"

import { useT } from "~/i18n/i18n"
import { tone } from "./approvalUi"
import { shortId } from "~/hooks/names"
import { useIdLabels } from "./common"
import { diffAccess, type DiffLine } from "./approval"
import { draftOf, type Policy, type Who } from "./model"

const UUID_G = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi
const UUID_ONE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const idsIn = (...v: unknown[]) => [...new Set(JSON.stringify(v).match(UUID_G) ?? [])]

type Labels = ReturnType<typeof useIdLabels>

/** A group and a person are labelled apart everywhere: a person may call themselves anything, including a group's path. */
function useNames(labels: Labels) {
  const t = useT()
  const group = (id: string) => {
    const path = labels.group(id)
    return path === shortId(id) ? t("approval.view.unknownId", { id }) : t("approval.view.group", { name: path })
  }
  const person = (id: string) => t("approval.view.person", { name: labels.user(id) })
  /** An id outside a `groups` or `users` list: a group when it is one, else a person. */
  const any = (id: string) => (labels.group(id) !== shortId(id) ? group(id) : person(id))
  return { group, person, any }
}

/** Any JSON with its ids replaced by labelled names: ids in a `groups` list are groups, in a `users` list people. */
function JsonText({ value, labels }: { value: unknown; labels: Labels }) {
  const n = useNames(labels)
  const walk = (x: unknown, key?: string): unknown => {
    if (typeof x === "string") return UUID_ONE.test(x) ? (key === "groups" ? n.group(x) : key === "users" ? n.person(x) : n.any(x)) : x
    if (Array.isArray(x)) return x.map((y) => walk(y, key))
    if (x && typeof x === "object") return Object.fromEntries(Object.entries(x).map(([k, v]) => [k, walk(v, k)]))
    return x
  }
  return <pre className="max-w-full overflow-x-auto whitespace-pre-wrap rounded-md bg-secondary p-2 text-xs">{JSON.stringify(walk(value), null, 1)}</pre>
}

function WhoText({ w, labels }: { w: Who; labels: Labels }) {
  const t = useT()
  const n = useNames(labels)
  switch (w.kind) {
    case "member_of": return <>{t("admin.rule.who.memberOf", { names: [...w.groups.map(n.group), ...w.users.map(n.person)].join(", ") })}</>
    case "requester": return <>{t("admin.rule.who.requester")}</>
    case "assignee": return <>{t("admin.rule.who.assignee")}</>
    case "shared": return <>{t("admin.rule.who.shared")}</>
  }
}

type Cond = { name: string; expr?: unknown }
type Conds = ReadonlyMap<string, Cond>
const condsOf = (list: unknown): Conds => new Map(((Array.isArray(list) ? list : []) as Cond[]).filter((c) => c && typeof c.name === "string").map((c) => [c.name, c]))

/** The names a piece of rule JSON refers to with `{"ref": name}`. */
function refsIn(v: unknown, out: string[] = []): string[] {
  if (Array.isArray(v)) v.forEach((x) => refsIn(x, out))
  else if (v && typeof v === "object") {
    for (const [k, x] of Object.entries(v)) {
      if (k === "ref" && typeof x === "string") out.push(x)
      else refsIn(x, out)
    }
  }
  return out
}

/** Every named condition a rule uses, and every one those use in turn; a name no condition has comes back as `undefined`. */
function usedConditions(when: unknown, conds: Conds): [string, Cond | undefined][] {
  const seen = new Map<string, Cond | undefined>()
  const queue = refsIn(when)
  while (queue.length > 0) {
    const name = queue.shift()!
    if (seen.has(name)) continue
    const c = conds.get(name)
    seen.set(name, c)
    if (c) queue.push(...refsIn(c.expr))
  }
  return [...seen]
}

/** One rule: its operations, the states it moves to, the fields it covers, who, and the conditions; raw JSON when it cannot be put in words. */
export function RuleView({ p, labels, conds = new Map() }: { p: Policy; labels: Labels; conds?: Conds }) {
  const t = useT()
  const d = draftOf(p)
  const fields = Array.isArray((p as { fields?: unknown }).fields) ? ((p as unknown as { fields: string[] }).fields) : null
  return (
    <div className="flex flex-col gap-1 text-sm" data-testid={`view-rule-${p.name}`}>
      <div className="flex flex-wrap items-center gap-2">
        <strong>{p.name}</strong>
        {p.ops.map((o) => (
          <span key={o} className="inline-flex rounded-md border px-2 text-xs">{o}</span>
        ))}
      </div>
      {d.to.length > 0 ? <div>{t("approval.view.to", { states: d.to.join(", ") })}</div> : null}
      <div>{fields ? t("approval.view.fields", { fields: fields.join(", ") }) : t("approval.view.allFields")}</div>
      {d.form ? (
        <div>
          {d.form.who.length > 0 ? (
            <div>
              {t("approval.view.who")}{" "}
              {d.form.who.map((w, i) => (
                <span key={i}>{i > 0 ? t("admin.rule.or") : ""}<WhoText w={w} labels={labels} /></span>
              ))}
            </div>
          ) : (
            <div data-testid="view-everyone">{t("approval.view.everyone")}</div>
          )}
          {d.form.conditions.length > 0 ? <div>{t("approval.view.when", { conds: d.form.conditions.map((c) => `${c.column} ${c.op} ${c.caller || c.values.join(", ")}`).join("; ") })}</div> : null}
        </div>
      ) : (
        <JsonText value={p.when} labels={labels} />
      )}
      <UsedConditions when={p.when} conds={conds} labels={labels} />
    </div>
  )
}

/** The definitions of the named conditions a rule or condition uses: what a `ref` lets in is part of the change. */
function UsedConditions({ when, conds, labels }: { when: unknown; conds: Conds; labels: Labels }) {
  const t = useT()
  const used = usedConditions(when, conds)
  if (used.length === 0) return null
  return (
    <div className="ml-3 flex flex-col gap-2 border-l pl-3">
      {used.map(([name, c]) =>
        c ? (
          <div key={name} className="flex flex-col gap-1" data-testid={`view-used-${name}`}>
            <strong>{t("approval.view.condition", { name })}</strong>
            <JsonText value={c.expr} labels={labels} />
          </div>
        ) : (
          <div key={name} data-testid={`view-used-${name}`}>{t("approval.view.conditionMissing", { name })}</div>
        ),
      )}
    </div>
  )
}

function ConditionView({ c, labels, conds = new Map() }: { c: Cond; labels: Labels; conds?: Conds }) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1 text-sm" data-testid={`view-condition-${c.name}`}>
      <strong>{t("approval.view.condition", { name: c.name })}</strong>
      <JsonText value={c.expr} labels={labels} />
      <UsedConditions when={c.expr} conds={conds} labels={labels} />
    </div>
  )
}

function MaskView({ m, labels }: { m: { field?: string; read?: { groups?: string[]; users?: string[] }; write?: { groups?: string[]; users?: string[] } }; labels: Labels }) {
  const t = useT()
  const n = useNames(labels)
  const names = (s?: { groups?: string[]; users?: string[] }) => {
    const list = [...(s?.groups ?? []).map(n.group), ...(s?.users ?? []).map(n.person)]
    return list.length ? list.join(", ") : t("approval.view.nobody")
  }
  return (
    <div className="text-sm" data-testid={`view-mask-${m.field ?? ""}`}>
      <strong>{m.field}</strong>
      <div>{t("approval.view.canRead", { names: names(m.read) })}</div>
      <div>{t("approval.view.canWrite", { names: names(m.write) })}</div>
    </div>
  )
}

interface Doc2 {
  policies?: Policy[]
  conditions?: { name: string; expr?: unknown }[]
}
const docOf = (d: unknown) => (d && typeof d === "object" ? (d as Doc2) : {})

/** Every rule, named condition and mask of a request or a published version, as stored. */
export function Snapshot({ document, masks, title }: { document: unknown; masks: unknown; title: string }) {
  const t = useT()
  const labels = useIdLabels(idsIn(document, masks))
  const d = docOf(document)
  const conds = condsOf(d.conditions)
  const ms = (Array.isArray(masks) ? masks : []) as Parameters<typeof MaskView>[0]["m"][]
  return (
    <section aria-label={title} className="flex flex-col gap-3" data-testid="snapshot">
      <h3 className="text-sm font-medium text-muted-foreground">{title}</h3>
      <div className="flex flex-col gap-3">
        {(d.policies ?? []).map((p) => (
          <RuleView key={p.name} p={p} labels={labels} conds={conds} />
        ))}
        {(d.conditions ?? []).map((c) => (
          <ConditionView key={c.name} c={c} labels={labels} conds={conds} />
        ))}
        {ms.map((m, i) => (
          <MaskView key={i} m={m} labels={labels} />
        ))}
        {(d.policies ?? []).length + (d.conditions ?? []).length + ms.length === 0 ? <p className="text-sm">{t("approval.view.empty")}</p> : null}
      </div>
    </section>
  )
}

const KIND_TONE = { added: "success", removed: "danger", changed: "warning" } as const

function Side({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-1">
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
      {children}
    </div>
  )
}

function ItemView({ of, v, labels, conds }: { of: DiffLine["of"]; v: unknown; labels: Labels; conds: Conds }) {
  if (of === "rule") return <RuleView p={v as Policy} labels={labels} conds={conds} />
  if (of === "condition") return <ConditionView c={v as Cond} labels={labels} conds={conds} />
  return (
    <div className="flex flex-col gap-2">
      {(v as Parameters<typeof MaskView>[0]["m"][]).map((m, i) => (
        <MaskView key={i} m={m} labels={labels} />
      ))}
    </div>
  )
}

/** The request against what is published: for each rule, condition and mask that differs, the whole before and the whole after. */
export function DiffView({ current, document, masks }: { current: Pick<AccessPolicy, "rules" | "masks"> | null; document: unknown; masks: unknown }) {
  const t = useT()
  const labels = useIdLabels(idsIn(current, document, masks))
  const diff = diffAccess(current, { document, masks })
  // Each side reads the named conditions of its own document: a rule's `ref` means what its side defines.
  const was = condsOf(docOf(current?.rules).conditions)
  const now = condsOf(docOf(document).conditions)
  if (diff.length === 0) {
    // A widening request is never shown as "no difference": the stored content is what there is to read.
    return (
      <div className="flex flex-col gap-3">
        <p className="text-sm" data-testid="diff-fallback">{t("approval.detail.diff.fallback")}</p>
        <Snapshot document={document} masks={masks} title={t("approval.detail.proposed")} />
      </div>
    )
  }
  return (
    <ul className="flex flex-col gap-3" data-testid="diff">
      {diff.map((d) => (
        <li key={`${d.of}-${d.name}`} className={`flex flex-col gap-2 rounded-md border p-3 ${tone(KIND_TONE[d.kind])}`} data-testid={`diff-${d.of}-${d.name}`}>
          <strong className="text-sm">{t(`approval.detail.diff.${d.kind}.${d.of}`, { name: d.name })}</strong>
          <div className="flex flex-col gap-3">
            {d.before !== undefined ? (
              <Side label={t("approval.detail.published")}>
                <ItemView of={d.of} v={d.before} labels={labels} conds={was} />
              </Side>
            ) : null}
            {d.after !== undefined ? (
              <Side label={t("approval.detail.proposed")}>
                <ItemView of={d.of} v={d.after} labels={labels} conds={now} />
              </Side>
            ) : null}
          </div>
        </li>
      ))}
    </ul>
  )
}
