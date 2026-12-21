// TICK-1429 (ADR-012-A1 A1-9): the dry-run impact of a draft or a change request. Keys and counts only: no value ever reaches here.
import type { AccessEvaluation } from "@nava/sdk"

import { useT } from "~/i18n/i18n"
import { tone } from "./approvalUi"
import { maskRows, opRows, reasonText } from "./approval"

export type EvalStatus = "idle" | "pending" | "ok" | "limited" | "failed"

const BADGE = { narrowing: tone("success"), widening: tone("warning"), initial: tone("neutral") } as const

export function ImpactPanel({ status, evaluation, policyName, titles }: { status: EvalStatus; evaluation: AccessEvaluation | null; policyName?: (i: number) => string | undefined; titles?: Record<string, string> }) {
  const t = useT()
  const blocked = evaluation !== null && evaluation.problems.length > 0
  const impact = evaluation?.impact ?? null
  const cls = evaluation?.classification ?? null
  return (
    <section aria-label={t("approval.impact.title")} aria-busy={status === "pending"} data-testid="impact" className="flex flex-col gap-3 rounded-md border bg-card p-3">
      <h2 className="text-lg font-semibold">{t("approval.impact.title")}</h2>
      <div role="status" className="text-sm text-muted-foreground">
        {status === "pending" ? t("approval.impact.checking") : null}
        {status === "limited" ? t("approval.impact.retry") : null}
        {status === "failed" ? t("approval.impact.failed") : null}
        {status === "idle" && evaluation === null ? t("approval.impact.idle") : null}
        {blocked ? t("approval.impact.blocked") : null}
      </div>
      {cls ? (
        <div className="flex flex-col gap-1" data-testid="classification">
          <span className={`inline-flex w-fit items-center rounded-md border px-2 py-0.5 text-sm font-medium ${BADGE[cls.kind]}`}>{t(`approval.badge.${cls.kind}`)}</span>
          <span className="text-sm">{t(`approval.badge.${cls.kind}Help`)}</span>
          {cls.reasons.length > 0 ? (
            <ul className="list-disc pl-5 text-sm" data-testid="reasons">
              {cls.reasons.map((r, i) => (
                <li key={i}>{reasonText(t, r, policyName)}</li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
      {impact ? (
        <>
          {impact.approximate ? (
            <p className={`rounded-md border p-2 text-sm ${tone("accent")}`} data-testid="approximate">
              {t("approval.impact.approximate")}
            </p>
          ) : null}
          <p className="text-sm text-muted-foreground">{t("approval.impact.total", { n: impact.principals_total })}</p>
          <table className="w-full text-left text-sm tabular-nums">
            <thead>
              <tr>
                <th scope="col" className="py-1">{t("approval.impact.op")}</th>
                <th scope="col">{t("approval.impact.before")}</th>
                <th scope="col">{t("approval.impact.after")}</th>
              </tr>
            </thead>
            <tbody>
              {opRows(t, impact).map((r) => (
                <tr key={r.op} data-testid={`impact-${r.op}`} className={r.changed ? "font-medium" : ""}>
                  <th scope="row" className="py-1 font-normal">{t(`approval.impact.op.${r.op}`)}</th>
                  <td>{r.before}</td>
                  <td>{r.after}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className="flex flex-col gap-1">
            <h3 className="text-sm font-medium">{t("approval.impact.masks")}</h3>
            {impact.masks.length === 0 ? <p className="text-sm text-muted-foreground">{t("approval.impact.noMasks")}</p> : null}
            <ul className="flex flex-col gap-1 text-sm tabular-nums">
              {maskRows(impact).map((m) => (
                <li key={m.field} data-testid={`impact-mask-${m.field}`}>
                  <strong>{titles?.[m.field] ?? m.field}</strong> <code>({m.field})</code>
                  {m.lines.map((l) => (
                    <div key={l.op}>{t(impact.approximate ? "approval.impact.maskLineAbout" : "approval.impact.maskLine", { op: t(`approval.impact.op.${l.op}`), before: l.before, after: l.after })}</div>
                  ))}
                </li>
              ))}
            </ul>
          </div>
        </>
      ) : null}
    </section>
  )
}
