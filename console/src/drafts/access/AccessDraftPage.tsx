// Draft 4 (S57-T3): Admin / Access Policy, AI draft and dry-run impact (Stitch "Access Policy – AI Draft & Dry-Run Impact").
// It runs on an AccessClient (client.ts), which the route gives it. The safety behaviour is real even on the mock:
// a widening draft offers Request approval and never Publish, and the requester cannot approve their own request.
import * as React from "react"
import { Button, Input } from "@nava/ui"
import { AlertTriangleIcon, ArrowRightIcon, LockIcon, ShieldIcon, SparklesIcon } from "lucide-react"

import { Spinner } from "~/states/states"
import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftTranslate } from "../i18n"
import { AccessApiError, type AccessClient } from "./client"
import type { AccessDocument, AccessEntity, AccessMask, AccessPolicy, AccessWhen, Admin, ChangeRequest, DraftResponse, GroupRef, Reach } from "./types"

const HEAD = "text-[11px] font-semibold uppercase tracking-wider text-muted-foreground"
const CMP = { eq: "=", neq: "!=", gt: ">", gte: ">=", lt: "<", lte: "<=" } as const

type Phase = "empty" | "generating" | "ready" | "failed" | "ai_off" | "published"
type Failure = "invalid" | "other"

function whenText(t: DraftTranslate, name: (id: string) => string, w: AccessWhen): string {
  if ("member_of" in w) return t("drafts.access.when.memberOf", { groups: w.member_of.map(name).join(", ") })
  if ("cmp" in w) return `${w.cmp.field} ${CMP[w.cmp.op]} ${w.cmp.value}`
  return w.all.map((p) => whenText(t, name, p)).join(" && ")
}

function opsText(t: DraftTranslate, p: AccessPolicy) {
  return p.ops.map((op) => (op === "transition" && p.to ? `${t("drafts.access.op.transition")}(${p.to.join(", ")})` : t(`drafts.access.op.${op}`))).join(", ")
}

const code = "rounded bg-muted px-1.5 py-0.5 font-mono text-xs"

function PolicyRow({ t, n, p, name }: { t: DraftTranslate; n: number; p: AccessPolicy; name: (id: string) => string }) {
  const kind = p.ops.includes("transition") ? "transition_guard" : "role_policy"
  return (
    <li className="flex flex-col gap-1 border-b px-4 py-3 last:border-b-0">
      <div className="flex items-center justify-between gap-2">
        <span className={HEAD}>{t("drafts.access.rules.policy", { n })}</span>
        <span className="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">{t(`drafts.access.rules.kind.${kind}`)}</span>
      </div>
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <span className={`${code} font-semibold`}>{p.name}</span>
        <span className={`${code} text-primary`}>{whenText(t, name, p.when)}</span>
        <ArrowRightIcon aria-hidden="true" className="size-3.5 text-muted-foreground" />
        <span className="rounded bg-accent px-1.5 py-0.5 font-mono text-xs text-accent-foreground">{opsText(t, p)}</span>
      </p>
      {p.fields ? (
        <p className="break-words text-xs text-muted-foreground">
          {t("drafts.access.rules.mayWrite")}{" "}
          {p.fields.length ? <span className="font-mono">{p.fields.join(", ")}</span> : t("drafts.access.rules.mayWriteNone")}
        </p>
      ) : null}
    </li>
  )
}

function MaskRow({ t, m, name }: { t: DraftTranslate; m: AccessMask; name: (id: string) => string }) {
  const who = (ids: string[]) => (ids.length ? ids.map(name).join(", ") : t("drafts.access.rules.nobody"))
  return (
    <li className="flex flex-col gap-1 border-b px-4 py-3 last:border-b-0">
      <div className="flex items-center justify-between gap-2">
        <span className={HEAD}>{t("drafts.access.rules.mask")}</span>
        <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
          <LockIcon aria-hidden="true" className="size-3" />
          {t("drafts.access.rules.kind.field_acl")}
        </span>
      </div>
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <span className={`${code} font-semibold`}>{m.field}</span>
        <ArrowRightIcon aria-hidden="true" className="size-3.5 text-muted-foreground" />
        <span>{t("drafts.access.rules.maskText", { read: who(m.read), write: who(m.write) })}</span>
      </p>
    </li>
  )
}

function Count({ t, r }: { t: DraftTranslate; r: Reach }) {
  return (
    <span className="tabular-nums">
      {t("drafts.access.impact.people", { n: r.principals })} <span className="text-xs text-muted-foreground">({t(`drafts.access.impact.reachKind.${r.kind}`)})</span>
    </span>
  )
}

function Impact({ t, draft }: { t: DraftTranslate; draft: DraftResponse }) {
  const { impact } = draft.evaluate
  return (
    <div className="overflow-hidden rounded-md border">
      <table className="w-full text-sm">
        <thead className="bg-muted">
          <tr>
            <th scope="col" className={`${HEAD} px-3 py-2 text-left`}>
              {t("drafts.access.impact.capability")}
            </th>
            <th scope="col" className={`${HEAD} px-3 py-2 text-right`}>
              {t("drafts.access.impact.reach")}
            </th>
          </tr>
        </thead>
        <tbody>
          {impact.ops.map((o) => (
            <tr key={`${o.op}:${o.to ?? ""}`} className="border-t" data-testid={`impact-${o.op}`}>
              <th scope="row" className="px-3 py-2 text-left font-medium">
                {o.to ? t("drafts.access.impact.op.transition", { to: o.to }) : t(`drafts.access.impact.op.${o.op}`)}
              </th>
              <td className="px-3 py-2 text-right">
                <span className="inline-flex flex-wrap items-center justify-end gap-1.5">
                  <Count t={t} r={o.before} />
                  <ArrowRightIcon aria-hidden="true" className="size-3.5 text-muted-foreground" />
                  <span className="sr-only">{t("drafts.access.impact.to")}</span>
                  <strong>
                    <Count t={t} r={o.after} />
                  </strong>
                </span>
              </td>
            </tr>
          ))}
          {impact.masks.map((m) => (
            <tr key={m.field} className="border-t" data-testid={`impact-mask-${m.field}`}>
              <th scope="row" className="px-3 py-2 text-left font-mono text-xs font-medium">
                {t("drafts.access.impact.mask", { field: m.field })}
              </th>
              <td className="px-3 py-2 text-right font-semibold tabular-nums">{t("drafts.access.impact.hidden", { n: Math.max(0, impact.principals - m.after) })}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function stateOf(r: ChangeRequest) {
  return r.state === "pending" ? (r.expired ? "expired" : r.stale ? "stale" : "pending") : r.state
}

export function AccessDraftPage({ client }: { client: AccessClient }) {
  const t = useDraftT()
  const [entity, setEntity] = React.useState<AccessEntity | null>(null)
  const [groups, setGroups] = React.useState<GroupRef[]>([])
  const [me, setMe] = React.useState<Admin | null>(null)
  const [prompt, setPrompt] = React.useState("")
  const [phase, setPhase] = React.useState<Phase>("empty")
  const [failure, setFailure] = React.useState<Failure>("other")
  const [draft, setDraft] = React.useState<DraftResponse | null>(null)
  const [answers, setAnswers] = React.useState<Record<string, string>>({})
  const [request, setRequest] = React.useState<ChangeRequest | null>(null)
  const [notice, setNotice] = React.useState<{ text: string; alert?: boolean } | null>(null)
  const [lateWidening, setLateWidening] = React.useState<string[] | null>(null)
  const [published, setPublished] = React.useState<number | null>(null)
  const [busy, setBusy] = React.useState(false)
  const alive = React.useRef(true)
  React.useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // The ACL version moves when a request is approved or the policy is published: read it again, or the next
  // request is sent against the old version and the server answers 412 (TICK-1453).
  const loadEntity = React.useCallback(() => void client.entity().then((e) => alive.current && setEntity(e), () => {}), [client])

  React.useEffect(() => {
    loadEntity()
    void client.whoami().then((a) => alive.current && setMe(a), () => {})
    void client.groups().then((g) => alive.current && setGroups(g.items), () => {})
  }, [client, loadEntity])

  const name = (id: string) => groups.find((g) => g.id === id)?.name ?? id
  const admins = client.admins?.() ?? []

  async function generate(withAnswers: Record<string, string> | undefined) {
    const text = prompt.trim()
    if (!text) return
    setPhase("generating")
    setNotice(null)
    setLateWidening(null)
    if (!withAnswers) {
      setRequest(null)
      setPublished(null)
    }
    try {
      const res = await client.draft({ prompt: text, previous: draft ? { document: draft.document, masks: draft.masks } : undefined, answers: withAnswers })
      if (!alive.current) return
      setDraft(res)
      if (!withAnswers) setAnswers({})
      setPhase("ready")
    } catch (e) {
      if (!alive.current) return
      if (e instanceof AccessApiError && e.code === "ai_disabled") setPhase("ai_off")
      else {
        setFailure(e instanceof AccessApiError && e.code === "ai_output_invalid" ? "invalid" : "other")
        setPhase("failed")
      }
    }
  }

  function reset() {
    loadEntity()
    setDraft(null)
    setRequest(null)
    setPhase("empty")
    setPrompt("")
    setAnswers({})
    setNotice(null)
    setLateWidening(null)
    setPublished(null)
  }

  async function act(fn: () => Promise<void>) {
    setBusy(true)
    setNotice(null)
    try {
      await fn()
    } catch (e) {
      if (!alive.current) return
      if (e instanceof AccessApiError && e.code === "second_approval_required") {
        setLateWidening(e.reasons)
        return
      }
      const key = e instanceof AccessApiError && e.code !== "ai_disabled" && e.code !== "ai_output_invalid" && e.code !== "second_approval_required" ? e.code : "other"
      setNotice({ text: t(`drafts.access.error.${key}`), alert: true })
      if (request) void client.getRequest(request.id).then((r) => alive.current && setRequest(r), () => {})
    } finally {
      if (alive.current) {
        setBusy(false)
        loadEntity() // an approval, a publish or a stale/412 answer all mean the ACL version may have moved
      }
    }
  }

  const widening = draft ? draft.evaluate.classification === "widening" || lateWidening !== null : false
  const unanswered = draft ? draft.questions.filter((q) => !answers[q.id]) : []
  const problems = draft?.evaluate.problems ?? []
  const blocked = unanswered.length > 0 || problems.length > 0
  const status = request ? stateOf(request) : null
  // An expired or stale request is still "pending" on the wire but can no longer be decided: the prompt is free again.
  const locked = status === "pending" || phase === "generating"
  const isRequester = !!(me && request && request.requested_by.id === me.id)

  const refresh = (r: ChangeRequest) => setRequest(r)

  return (
    <section aria-labelledby="drafts-access-title" className="flex flex-col gap-4">
      <div>
        <p className="text-sm text-muted-foreground">
          {t("drafts.access.breadcrumb")} <span aria-hidden="true">›</span> <span className="font-mono">{entity?.key}</span>
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <h1 id="drafts-access-title" className="text-xl font-semibold">
            {entity?.title ?? ""}
          </h1>
          <DraftTag />
          {entity ? <span className="rounded-full bg-muted px-2 py-0.5 font-mono text-xs text-muted-foreground">{t("drafts.access.keyBadge", { key: entity.key })}</span> : null}
          {entity ? <span className="rounded-full bg-accent px-2 py-0.5 text-xs font-medium text-accent-foreground">{t("drafts.access.aclCurrent", { version: entity.acl_version })}</span> : null}
          <div className="flex-1" />
          {admins.length > 0 && me ? (
            <label className="flex items-center gap-2 text-sm">
              {t("drafts.access.viewAs")}
              <select
                className="h-8 rounded-md border bg-background px-2 text-sm"
                value={me.id}
                onChange={(e) => {
                  client.actAs?.(e.target.value)
                  void client.whoami().then((a) => alive.current && setMe(a))
                }}
              >
                {admins.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.name}
                  </option>
                ))}
              </select>
            </label>
          ) : null}
        </div>
      </div>

      <form
        onSubmit={(e) => {
          e.preventDefault()
          void generate(undefined)
        }}
        className="flex flex-col gap-3 rounded-xl border-2 border-primary bg-card p-4 shadow-sm"
        data-testid="describe-box"
      >
        <div className="flex flex-wrap items-center gap-2">
          <SparklesIcon aria-hidden="true" className="size-4 text-primary" />
          <h2 className="font-semibold">{t("drafts.access.describe.title")}</h2>
          <span className="text-sm text-muted-foreground">{t("drafts.access.describe.inert")}</span>
          <div className="flex-1" />
          <span className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs text-muted-foreground">
            <ShieldIcon aria-hidden="true" className="size-3" />
            {t("drafts.access.describe.zeroData")}
          </span>
        </div>
        <div className="flex gap-2">
          <label className="flex-1">
            <span className="sr-only">{t("drafts.access.describe.label")}</span>
            <Input value={prompt} maxLength={2000} disabled={locked || phase === "ai_off" || phase === "published"} onChange={(e) => setPrompt(e.target.value)} placeholder={t("drafts.access.describe.placeholder")} autoComplete="off" />
          </label>
          <Button type="submit" disabled={locked || busy || !prompt.trim() || phase === "ai_off" || phase === "published"}>
            <SparklesIcon aria-hidden="true" />
            {t(draft ? "drafts.access.describe.regenerate" : "drafts.access.describe.generate")}
          </Button>
        </div>
      </form>

      <div role="status" aria-live="polite" data-testid="access-status" className={notice && !notice.alert ? "rounded-lg border bg-card px-3 py-2 text-sm" : "sr-only"}>
        {notice && !notice.alert ? notice.text : null}
      </div>
      {notice?.alert ? (
        <div role="alert" data-testid="access-notice" className="rounded-lg border border-destructive px-3 py-2 text-sm text-destructive">
          {notice.text}
        </div>
      ) : null}

      {phase === "empty" ? (
        <div data-testid="access-empty" role="status" className="rounded-xl border border-dashed p-8 text-center">
          <h2 className="font-semibold">{t("drafts.access.empty.title")}</h2>
          <p className="mx-auto mt-1 max-w-xl text-sm text-muted-foreground">{t("drafts.access.empty.body")}</p>
        </div>
      ) : null}
      {phase === "generating" ? (
        <div data-testid="access-generating" className="flex justify-center p-8">
          <Spinner />
          <span className="ml-2 text-sm text-muted-foreground">{t("drafts.access.generating")}</span>
        </div>
      ) : null}
      {phase === "failed" ? (
        <div role="alert" data-testid="access-failed" className="rounded-xl border border-destructive p-4">
          <h2 className="font-semibold">{t(failure === "invalid" ? "drafts.access.failed.invalid.title" : "drafts.access.failed.other.title")}</h2>
          <p className="text-sm text-muted-foreground">{t(failure === "invalid" ? "drafts.access.failed.invalid.body" : "drafts.access.failed.other.body")}</p>
          <Button className="mt-2" variant="outline" size="sm" onClick={() => void generate(undefined)}>
            {t("drafts.access.retry")}
          </Button>
        </div>
      ) : null}
      {phase === "ai_off" ? (
        <div role="alert" data-testid="access-ai-off" className="rounded-xl border p-4">
          <h2 className="font-semibold">{t("drafts.access.failed.off.title")}</h2>
          <p className="text-sm text-muted-foreground">{t("drafts.access.failed.off.body")}</p>
        </div>
      ) : null}

      {draft && (phase === "ready" || phase === "published") ? (
        <>
          {draft.questions.length > 0 ? (
            <section aria-labelledby="drafts-access-questions" data-testid="access-questions" className="flex flex-col gap-3 rounded-xl border bg-card p-4">
              <h2 id="drafts-access-questions" className="font-semibold">
                {t("drafts.access.questions.title")}
              </h2>
              {draft.questions.map((q) => (
                <fieldset key={q.id} className="flex flex-col gap-1">
                  <legend className="text-sm font-medium">{t("drafts.access.questions.legend", { phrase: q.phrase })}</legend>
                  {q.choices.map((c) => (
                    <label key={c.id} className="flex items-center gap-2 text-sm">
                      <input type="radio" name={q.id} value={c.id} checked={answers[q.id] === c.id} onChange={() => setAnswers({ ...answers, [q.id]: c.id })} />
                      {t("drafts.access.questions.choice", { name: c.name, path: c.path })}
                    </label>
                  ))}
                </fieldset>
              ))}
              <div>
                <Button size="sm" disabled={unanswered.length > 0 || busy} onClick={() => void generate(answers)}>
                  {t("drafts.access.questions.apply")}
                </Button>
              </div>
            </section>
          ) : null}

          <div className="grid items-start gap-4 lg:grid-cols-2">
            <section aria-labelledby="drafts-access-rules" className="overflow-hidden rounded-xl border bg-card">
              <div className="flex flex-wrap items-center gap-2 border-b px-4 py-3">
                <h2 id="drafts-access-rules" className="font-semibold">
                  {t("drafts.access.rules.title")}
                </h2>
                <span className="rounded bg-accent px-1.5 py-0.5 font-mono text-xs text-accent-foreground">{t("drafts.access.rules.draftId", { id: draft.ai_run_id })}</span>
                <div className="flex-1" />
                <span className="text-sm tabular-nums text-muted-foreground">{t("drafts.access.rules.changes", { n: draft.changes.length })}</span>
              </div>
              {draft.document.policies.length + draft.masks.length === 0 ? (
                <p className="px-4 py-3 text-sm text-muted-foreground">{t("drafts.access.rules.noRules")}</p>
              ) : (
                <ul>
                  {draft.document.policies.map((p, i) => (
                    <PolicyRow key={p.name} t={t} n={i + 1} p={p} name={name} />
                  ))}
                  {draft.masks.map((m) => (
                    <MaskRow key={m.field} t={t} m={m} name={name} />
                  ))}
                </ul>
              )}
            </section>

            <section aria-labelledby="drafts-access-impact" className="flex flex-col overflow-hidden rounded-xl border bg-card">
              <div className="flex flex-wrap items-center gap-2 border-b px-4 py-3">
                <h2 id="drafts-access-impact" className="font-semibold">
                  {t("drafts.access.impact.title")}
                </h2>
                <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">{t("drafts.access.impact.endpoint")}</span>
                <div className="flex-1" />
                <span className="text-sm text-muted-foreground">{t("drafts.access.impact.reads")}</span>
              </div>
              <div className="flex flex-col gap-3 px-4 py-4">
                {widening ? (
                  <div role="note" data-testid="widening-warning" className="flex items-start gap-2 rounded-md border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] px-3 py-2 text-sm font-semibold text-[var(--nava-color-warning)]">
                    <AlertTriangleIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                    <span>{lateWidening ? t("drafts.access.wideningLate", { reasons: lateWidening.join(", ") }) : t("drafts.access.widening")}</span>
                  </div>
                ) : (
                  <p data-testid="narrowing-note" className="text-sm text-muted-foreground">
                    {t("drafts.access.impact.narrowing")}
                  </p>
                )}
                {problems.length > 0 ? (
                  <ul role="alert" className="list-disc pl-5 text-sm text-destructive">
                    <li className="list-none">{t("drafts.access.problems")}</li>
                    {problems.map((p) => (
                      <li key={p.pointer + p.code}>
                        {p.pointer}: {p.message}
                      </li>
                    ))}
                  </ul>
                ) : null}
                <Impact t={t} draft={draft} />
                {draft.evaluate.impact.approximate ? <p className="text-xs text-muted-foreground">{t("drafts.access.impact.approximate")}</p> : null}
              </div>

              <div className="flex flex-col gap-2 border-t bg-muted/40 px-4 py-3" data-testid="access-actions">
                {phase === "published" && published !== null ? (
                  <>
                    <p role="status" data-testid="access-published" className="text-sm">
                      {t("drafts.access.published", { version: published })}
                    </p>
                    <div>
                      <Button variant="outline" onClick={reset}>
                        {t("drafts.access.startOver")}
                      </Button>
                    </div>
                  </>
                ) : request ? (
                  <RequestPanel
                    t={t}
                    request={request}
                    status={status ?? "pending"}
                    isRequester={isRequester}
                    userKnown={me !== null}
                    busy={busy}
                    onRefresh={() => void act(async () => refresh(await client.getRequest(request.id)))}
                    onApprove={() => void act(async () => refresh(await client.approve(request.id)))}
                    onReject={() => void act(async () => refresh(await client.reject(request.id)))}
                    onWithdraw={() => void act(async () => refresh(await client.withdraw(request.id)))}
                    onStartOver={reset}
                  />
                ) : (
                  <>
                    {blocked && unanswered.length > 0 ? (
                      <p id="drafts-access-blocked" className="text-sm text-muted-foreground">
                        {t("drafts.access.questions.blocked")}
                      </p>
                    ) : null}
                    <div className="flex flex-wrap justify-end gap-2">
                      <Button variant="outline" onClick={reset} disabled={busy}>
                        {t("drafts.access.discard")}
                      </Button>
                      {widening ? (
                        <Button
                          disabled={blocked || busy}
                          aria-describedby={blocked ? "drafts-access-blocked" : undefined}
                          onClick={() =>
                            void act(async () => {
                              if (!entity) return
                              refresh(await client.createRequest({ document: draft.document as AccessDocument, masks: draft.masks, ai_run_id: draft.ai_run_id, base_acl_version: entity.acl_version }))
                            })
                          }
                        >
                          {t("drafts.access.requestApproval")}
                        </Button>
                      ) : (
                        <Button
                          disabled={blocked || busy}
                          aria-describedby={blocked ? "drafts-access-blocked" : undefined}
                          onClick={() =>
                            void act(async () => {
                              const done = await client.publish({ document: draft.document, masks: draft.masks, ai_run_id: draft.ai_run_id })
                              setPublished(done.version)
                              setEntity((e) => (e ? { ...e, acl_version: done.version } : e))
                              setPhase("published")
                            })
                          }
                        >
                          {t("drafts.access.publish")}
                        </Button>
                      )}
                    </div>
                  </>
                )}
              </div>
            </section>
          </div>
        </>
      ) : null}
    </section>
  )
}

function RequestPanel(props: {
  t: DraftTranslate
  request: ChangeRequest
  status: "pending" | "approved" | "rejected" | "withdrawn" | "expired" | "stale"
  isRequester: boolean
  /** False until whoami() answered: nobody may decide a request before the page knows who they are (story rule 4). */
  userKnown: boolean
  busy: boolean
  onRefresh(): void
  onApprove(): void
  onReject(): void
  onWithdraw(): void
  onStartOver(): void
}) {
  const { t, request: r, status } = props
  const pending = status === "pending"
  const body =
    status === "approved"
      ? t("drafts.access.request.approvedBody", { name: r.decided_by?.name ?? "", version: r.applied_version ?? "" })
      : status === "rejected"
        ? t("drafts.access.request.rejectedBody", { name: r.decided_by?.name ?? "" })
        : status === "withdrawn"
          ? t("drafts.access.request.withdrawnBody", { name: r.decided_by?.name ?? "" })
          : status === "expired"
            ? t("drafts.access.request.expiredBody")
            : status === "stale"
              ? t("drafts.access.request.staleBody")
              : null
  return (
    <div data-testid="access-request" className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold">{t("drafts.access.request.title")}</h3>
        <span data-testid="request-state" className="rounded-full bg-accent px-2 py-0.5 text-xs font-medium text-accent-foreground">
          {t(`drafts.access.request.state.${status}`)}
        </span>
        <span className="text-xs text-muted-foreground">{t("drafts.access.request.requestedBy", { name: r.requested_by.name })}</span>
      </div>
      {pending ? (
        <>
          <p role="status" className="text-sm font-medium">
            {t("drafts.access.request.waiting")}
          </p>
          <p className="text-xs text-muted-foreground">{t("drafts.access.request.expires", { date: new Date(r.expires_at) })}</p>
          {props.isRequester ? <p className="text-sm text-muted-foreground">{t("drafts.access.request.byYou")}</p> : null}
          <div className="flex flex-wrap justify-end gap-2">
            <Button variant="ghost" size="sm" disabled={props.busy} onClick={props.onRefresh}>
              {t("drafts.access.request.refresh")}
            </Button>
            {!props.userKnown ? null : props.isRequester ? (
              <Button variant="outline" disabled={props.busy} onClick={props.onWithdraw}>
                {t("drafts.access.request.withdraw")}
              </Button>
            ) : (
              <>
                <Button variant="outline" disabled={props.busy} onClick={props.onReject}>
                  {t("drafts.access.request.reject")}
                </Button>
                <Button disabled={props.busy} onClick={props.onApprove}>
                  {t("drafts.access.request.approve")}
                </Button>
              </>
            )}
          </div>
        </>
      ) : (
        <>
          <p role="status" className="text-sm">
            {body}
          </p>
          <div>
            <Button variant="outline" onClick={props.onStartOver}>
              {t("drafts.access.startOver")}
            </Button>
          </div>
        </>
      )}
    </div>
  )
}
