// TICK-1429 (ADR-012-A1 A1-8): what an access request says, in full: rules, named conditions and masks, who and what.
// Shown to the approver as a before/after diff when the published version is the one the request was filed against,
// and as the request's stored content otherwise. Ids become group paths and names; no record value is ever here.
import type * as React from "react"
import type { AccessPolicy } from "@nava/sdk"

import { useT } from "~/i18n/i18n"
import { tone } from "./approvalUi"
import { useIdLabels } from "./common"
import { diffAccess, type DiffLine } from "./approval"
import { draftOf, type Policy, type Who } from "./model"

const UUID_G = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi
const idsIn = (...v: unknown[]) => [...new Set(JSON.stringify(v).match(UUID_G) ?? [])]

type Labels = ReturnType<typeof useIdLabels>

/** Any JSON with its ids replaced by names. */
function JsonText({ value, labels }: { value: unknown; labels: Labels }) {
  const text = JSON.stringify(value, null, 1).replace(UUID_G, (id) => labels.name(id))
  return <pre className="max-w-full overflow-x-auto whitespace-pre-wrap rounded-md bg-secondary p-2 text-xs">{text}</pre>
}

function WhoText({ w, labels }: { w: Who; labels: Labels }) {
  const t = useT()
  switch (w.kind) {
    case "member_of": return <>{t("admin.rule.who.memberOf", { names: [...w.groups.map(labels.group), ...w.users.map(labels.user)].join(", ") })}</>
    case "requester": return <>{t("admin.rule.who.requester")}</>
    case "assignee": return <>{t("admin.rule.who.assignee")}</>
    case "shared": return <>{t("admin.rule.who.shared")}</>
  }
}

/** One rule: its operations, the states it moves to, the fields it covers, who, and the conditions; raw JSON when it cannot be put in words. */
export function RuleView({ p, labels }: { p: Policy; labels: Labels }) {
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
      {fields ? <div>{t("approval.view.fields", { fields: fields.join(", ") })}</div> : null}
      {d.form ? (
        <div>
          {d.form.who.length > 0 ? (
            <div>
              {t("approval.view.who")}{" "}
              {d.form.who.map((w, i) => (
                <span key={i}>{i > 0 ? t("admin.rule.or") : ""}<WhoText w={w} labels={labels} /></span>
              ))}
            </div>
          ) : null}
          {d.form.conditions.length > 0 ? <div>{t("approval.view.when", { conds: d.form.conditions.map((c) => `${c.column} ${c.op} ${c.caller || c.values.join(", ")}`).join("; ") })}</div> : null}
        </div>
      ) : (
        <JsonText value={p.when} labels={labels} />
      )}
    </div>
  )
}

function ConditionView({ c, labels }: { c: { name: string; expr?: unknown }; labels: Labels }) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1 text-sm" data-testid={`view-condition-${c.name}`}>
      <strong>{t("approval.view.condition", { name: c.name })}</strong>
      <JsonText value={c.expr} labels={labels} />
    </div>
  )
}

function MaskView({ m, labels }: { m: { field?: string; read?: { groups?: string[]; users?: string[] }; write?: { groups?: string[]; users?: string[] } }; labels: Labels }) {
  const t = useT()
  const names = (s?: { groups?: string[]; users?: string[] }) => {
    const list = [...(s?.groups ?? []).map(labels.group), ...(s?.users ?? []).map(labels.user)]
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
  const ms = (Array.isArray(masks) ? masks : []) as Parameters<typeof MaskView>[0]["m"][]
  return (
    <section aria-label={title} className="flex flex-col gap-3" data-testid="snapshot">
      <h2 className="text-lg font-semibold">{title}</h2>
      <div className="flex flex-col gap-3">
        {(d.policies ?? []).map((p) => (
          <RuleView key={p.name} p={p} labels={labels} />
        ))}
        {(d.conditions ?? []).map((c) => (
          <ConditionView key={c.name} c={c} labels={labels} />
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

function ItemView({ of, v, labels }: { of: DiffLine["of"]; v: unknown; labels: Labels }) {
  if (of === "rule") return <RuleView p={v as Policy} labels={labels} />
  if (of === "condition") return <ConditionView c={v as { name: string; expr?: unknown }} labels={labels} />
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
          <div className="flex flex-col gap-3 sm:flex-row">
            {d.before !== undefined ? (
              <Side label={t("approval.detail.published")}>
                <ItemView of={d.of} v={d.before} labels={labels} />
              </Side>
            ) : null}
            {d.after !== undefined ? (
              <Side label={t("approval.detail.proposed")}>
                <ItemView of={d.of} v={d.after} labels={labels} />
              </Side>
            ) : null}
          </div>
        </li>
      ))}
    </ul>
  )
}
