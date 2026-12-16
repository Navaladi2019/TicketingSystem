import * as React from "react"
import { NavaProblem, type AccessExplanation } from "@nava/sdk"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { useT } from "~/i18n/i18n"
import { inputClass } from "./common"
import { UUID_RE } from "./model"

type Answer = { data: AccessExplanation; error?: undefined } | { error: unknown; data?: undefined } | null

/** `version` is the saved rules' version: the answer belongs to the rules it was asked about, so a save clears it. */
export function Explainer({ typeKey, unsaved, version }: { typeKey: string; unsaved: boolean; version: number }) {
  const t = useT()
  const api = useApi()
  const [record, setRecord] = React.useState("")
  const [user, setUser] = React.useState("")
  const [answer, setAnswer] = React.useState<Answer>(null)
  const [pending, setPending] = React.useState(false)
  // Each ask gets a number; an answer that comes back after the ids or the rules changed is not shown.
  const asked = React.useRef(0)
  const clear = () => {
    asked.current++
    setAnswer(null)
    setPending(false)
  }
  React.useEffect(clear, [version])
  const run = async () => {
    const n = ++asked.current
    setPending(true)
    setAnswer(null)
    let out: Answer
    try {
      out = { data: await api.access.explain({ entity: typeKey, record: record.trim(), user: user.trim() }) }
    } catch (e) {
      out = { error: e }
    }
    if (n !== asked.current) return
    setAnswer(out)
    setPending(false)
  }
  const m = { isError: answer?.error !== undefined, error: answer?.error, data: answer?.data, isPending: pending }
  const recBad = record !== "" && !UUID_RE.test(record.trim())
  const userBad = user !== "" && !UUID_RE.test(user.trim())
  const ok = UUID_RE.test(record.trim()) && UUID_RE.test(user.trim())
  const r = m.data
  return (
    <section aria-label={t("admin.explain.title")} className="flex flex-col gap-3 border-t pt-4">
      <h2 className="text-lg font-semibold">{t("admin.explain.title")}</h2>
      {unsaved ? <p className="text-sm">{t("admin.explain.unsaved")}</p> : null}
      <div className="flex flex-wrap items-start gap-3">
        <label className="flex flex-col gap-1 text-sm">
          {t("admin.explain.record")}
          <input className={`${inputClass} w-80`} aria-invalid={recBad} value={record} onChange={(e) => { clear(); setRecord(e.target.value) }} />
          <span className="text-destructive">{recBad ? t("admin.ids.notUuid") : ""}</span>
        </label>
        <label className="flex flex-col gap-1 text-sm">
          {t("admin.explain.user")}
          <input className={`${inputClass} w-80`} aria-invalid={userBad} value={user} onChange={(e) => { clear(); setUser(e.target.value) }} />
          <span className="text-destructive">{userBad ? t("admin.ids.notUuid") : ""}</span>
        </label>
        <Button type="button" className="mt-6" disabled={!ok || m.isPending} onClick={() => void run()}>
          {t("admin.explain.run")}
        </Button>
      </div>
      <div aria-live="polite" data-testid="explain-result">
        {m.isError ? (
          <p>{m.error instanceof NavaProblem && m.error.status === 404 ? t("admin.explain.notFound") : t("admin.explain.failed")}</p>
        ) : null}
        {r ? (
          <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-sm">
            <dt>{t("admin.explain.decision")}</dt>
            <dd>{r.decision}</dd>
            <dt>{t("admin.explain.policy")}</dt>
            <dd>{r.policy ?? "-"}</dd>
            <dt>{t("admin.explain.masked")}</dt>
            <dd>{r.masked_fields.length ? r.masked_fields.join(", ") : "-"}</dd>
            <dt>{t("admin.explain.internal")}</dt>
            <dd>{r.internal === undefined ? "-" : r.internal ? t("admin.yes") : t("admin.no")}</dd>
            <dt>{t("admin.explain.aclVersion")}</dt>
            <dd>{r.acl_version}</dd>
            <dt>{t("admin.explain.trace")}</dt>
            <dd>
              <ul>
                {(r.trace ?? []).map((x, i) => (
                  <li key={i}>
                    {x.policy} / {x.condition}: {String(x.value)}
                  </li>
                ))}
              </ul>
            </dd>
            {r.invalid && r.invalid.length > 0 ? (
              <>
                <dt>{t("admin.explain.invalid")}</dt>
                <dd>
                  <ul>
                    {r.invalid.map((x, i) => (
                      <li key={i}>
                        {x.policy}: {x.code} ({x.pointer})
                      </li>
                    ))}
                  </ul>
                </dd>
              </>
            ) : null}
          </dl>
        ) : null}
      </div>
    </section>
  )
}
