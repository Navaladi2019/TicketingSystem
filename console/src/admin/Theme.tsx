// The Portal theme screen (S52, TICK-1411; Stitch "Admin / Theme / *"): the brand tokens per mode, a live
// preview, the contrast check of both modes before saving, and a save with If-Match.
import * as React from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { NavaProblem, VersionConflict, type FieldError as ApiError, type TenantTheme } from "@nava/sdk"
import { checkContrast, contrastPairs, type ContrastFailure } from "@nava/tokens/contrast"
import { Button, Skeleton, Tabs, TabsContent, TabsList, TabsTrigger } from "@nava/ui"
import { CircleAlertIcon, CircleCheckIcon } from "lucide-react"

import { signIn } from "~/auth/session"
import { useApi } from "~/api/context"
import { useMe } from "~/hooks/useMe"
import { useT, type MessageId } from "~/i18n/i18n"
import { themeKey } from "~/portal/PortalTheme"
import {
  applyResolved, checkValue, COLOUR_GROUPS, FONT_STACKS, FONT_TOKEN, RADIUS_TOKENS, resolvedValues, themeSheet,
  type Mode, type Reason, type ThemeValues,
} from "~/portal/theme"
import { tenantLabel } from "~/shell/Shell"
import { ApiErrorState, StatePanel } from "~/states/states"
import { inputClass, useIdempotencyKey, useTenantId, useUnsavedWarning } from "./common"

const MODES = ["light", "dark"] as const
const MODE_LABEL: Record<Mode, MessageId> = { light: "admin.theme.light", dark: "admin.theme.dark" }
const CARD = "rounded-lg border bg-card"
const ALERT = "flex flex-col gap-1 rounded-lg border border-destructive/40 bg-destructive/5 p-4 text-sm text-destructive"

type Draft = Record<Mode, ThemeValues>
type Loaded = TenantTheme & { etag: string }

const draftOf = (t: TenantTheme): Draft => ({ light: { ...t.light }, dark: { ...t.dark } })
const bodyOf = (d: Draft): TenantTheme => ({ light: d.light, ...(Object.keys(d.dark).length ? { dark: d.dark } : {}) })

/** The tenant token a failing pair is reported under, and the other colour of the pair. */
function blamed(pair: string): { token: string; other: string } {
  const [fg = "", bg = ""] = pair.split("/")
  // on-accent is read against the accent; text-2, danger and border-strong cannot be set by a tenant.
  const onBackground = fg === "on-accent" || fg === "text-2" || fg === "danger" || fg === "border-strong"
  return onBackground ? { token: `color-${bg}`, other: fg } : { token: `color-${fg}`, other: bg }
}

export function ThemeSettings() {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const theme = useQuery({
    queryKey: ["admin", "theme", tenant],
    queryFn: () => api.tenantSettings.getTheme(),
    // The form keeps the version it was loaded from: a later change is found by the save (412), not under the admin's hands.
    staleTime: Infinity,
    gcTime: 0,
  })
  if (theme.data) return <Editor loaded={theme.data} reload={async () => (await theme.refetch({ throwOnError: true })).data!} />
  if (theme.isError) {
    const server = theme.error instanceof NavaProblem && theme.error.status >= 500
    return server ? (
      <StatePanel testId="state-server-error" icon={<CircleAlertIcon className="size-10" />} title={t("state.server.title")} body={t("admin.theme.loadFailed")} alert>
        <Button onClick={() => void theme.refetch()}>{t("state.retry")}</Button>
      </StatePanel>
    ) : (
      <ApiErrorState error={theme.error} onRetry={() => void theme.refetch()} onSignIn={() => void signIn("/")} />
    )
  }
  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-6" data-testid="theme-loading">
      <Heading />
      <p role="status" className="sr-only">{t("admin.theme.loading")}</p>
      <div className="grid gap-6 lg:grid-cols-12">
        <Skeleton className="h-96 lg:col-span-7" />
        <Skeleton className="h-64 lg:col-span-5" />
      </div>
    </div>
  )
}

function Heading() {
  const t = useT()
  return (
    <div>
      <h1 className="text-2xl font-semibold">{t("admin.theme.title")}</h1>
      <p className="mt-1 text-sm text-muted-foreground">{t("admin.theme.subtitle")}</p>
    </div>
  )
}

function Editor({ loaded, reload }: { loaded: Loaded; reload: () => Promise<Loaded> }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const tenant = useTenantId()
  const [base, setBase] = React.useState(loaded)
  const [draft, setDraft] = React.useState(() => draftOf(loaded))
  const [mode, setMode] = React.useState<Mode>("light")
  const [refusal, setRefusal] = React.useState<{ code: string; error: ApiError } | null>(null)
  const [notice, setNotice] = React.useState<"saved" | "conflict" | "failed" | null>(null)
  const key = useIdempotencyKey()
  const alert = React.useRef<HTMLDivElement>(null)

  const invalid: { mode: Mode; token: string; reason: Reason }[] = MODES.flatMap((m) =>
    Object.entries(draft[m]).flatMap(([token, value]) => {
      const { reason } = checkValue(token, value)
      return reason ? [{ mode: m, token, reason }] : []
    }),
  )
  const failures: (ContrastFailure & { mode: Mode })[] = MODES.flatMap((m) => checkContrast(resolvedValues(m, draft[m])).map((f) => ({ ...f, mode: m })))
  const dirty = JSON.stringify(bodyOf(draft)) !== JSON.stringify(bodyOf(draftOf(base)))
  useUnsavedWarning(dirty)

  const adopt = (next: Loaded) => {
    setBase(next)
    setDraft(draftOf(next))
  }
  const save = useMutation({
    mutationFn: () => api.tenantSettings.setTheme(bodyOf(draft), { etag: base.etag, idempotencyKey: key.current() }),
    onSuccess: (stored) => {
      key.renew()
      adopt(stored)
      setNotice("saved")
      qc.setQueryData(themeKey(tenant), stored)
    },
    onError: async (error) => {
      key.refused(error)
      if (error instanceof VersionConflict) {
        try {
          adopt(await reload())
          setNotice("conflict")
        } catch {
          setNotice("failed")
        }
        return
      }
      const code = error instanceof NavaProblem ? error.code : ""
      const first = error instanceof NavaProblem ? error.fields?.[0] : undefined
      if (first && (code === "theme_invalid" || code === "theme_contrast")) {
        if (first.mode) setMode(first.mode)
        setRefusal({ code, error: first })
      } else setNotice("failed")
    },
  })
  React.useEffect(() => {
    if (refusal || notice === "conflict" || notice === "failed") alert.current?.focus()
  }, [refusal, notice])

  const change = (next: Draft) => {
    setDraft(next)
    setRefusal(null)
    setNotice(null)
    key.renew()
  }
  const set = (token: string, value: string | undefined) => {
    const values = { ...draft[mode] }
    if (value === undefined) delete values[token]
    else values[token] = value
    change({ ...draft, [mode]: values })
  }

  const blocked = failures.length > 0 || invalid.length > 0
  const resolved = resolvedValues(mode, draft[mode])
  const inMode = (m: Mode, line: string) => t("admin.theme.inMode", { mode: t(MODE_LABEL[m]), line })
  const failureLine = (f: ContrastFailure) => t("admin.theme.failure", { pair: f.pair, ratio: String(f.ratio), required: String(f.required) })
  const reasonText = (token: string, reason: string): string => {
    if (reason === "range") return t("admin.theme.reason.range", { token })
    if (reason === "grammar") return t(token.startsWith("radius-") ? "admin.theme.reason.radius" : "admin.theme.reason.colour")
    if (reason === "unknown_font") return t("admin.theme.reason.font")
    if (reason === "forbidden_character" || reason === "non_ascii") return t("admin.theme.reason.ascii")
    return ""
  }

  /** What is wrong with a token in the shown mode, if anything. */
  const problemOf = (token: string): string | null => {
    const refused = refusal && refusal.error.mode === mode ? refusal.error : null
    if (refused?.token === token) {
      const reason = refused.reason ?? refused.rule ?? ""
      const line = reasonText(token, reason)
      return line ? t("admin.theme.refusedField", { reason, line }) : t("admin.theme.refusedBare", { reason })
    }
    const bad = invalid.find((i) => i.mode === mode && i.token === token)
    if (bad) return reasonText(token, bad.reason)
    const shown = failures.filter((f) => f.mode === mode && blamed(f.pair).token === token)
    // A pair only the server found (the client check was bypassed or is out of date).
    if (refused?.pair && blamed(refused.pair).token === token) shown.push({ pair: refused.pair, ratio: refused.ratio ?? 0, required: refused.required ?? 0, mode })
    const first = shown[0]
    if (!first) return null
    const others = new Intl.ListFormat("en", { style: "long", type: "conjunction" }).format(shown.map((f) => blamed(f.pair).other))
    return t("admin.theme.failsOn", { required: String(first.required), others })
  }

  /** `Dark: radius-sm — Use px or rem.`, without repeating a token the reason already starts with. */
  const invalidLine = ({ mode: m, token, reason }: (typeof invalid)[number]) => {
    const why = reasonText(token, reason)
    return inMode(m, why.startsWith(token) ? why : t("admin.theme.tokenReason", { token, reason: why }))
  }

  const row = (token: string, stacked = false) => {
    const problem = problemOf(token)
    const id = `theme-${token}`
    const value = draft[mode][token] ?? (token === FONT_TOKEN ? "inter" : (resolved[token] ?? ""))
    const described = problem ? { "aria-invalid": true, "aria-describedby": `${id}-error` } : {}
    const swatch = resolved[token] ?? ""
    return (
      <div key={token} className="flex flex-col gap-1">
        <div className={stacked ? "flex flex-col items-start gap-1" : "flex flex-col items-start gap-1 sm:grid sm:grid-cols-[minmax(0,5fr)_minmax(0,5fr)_auto] sm:items-center sm:gap-3"}>
          <label htmlFor={id} title={token} className="max-w-full truncate font-mono text-sm">{token}</label>
          <div className="flex w-full items-center gap-2">
            {token.startsWith("color-") ? (
              <input
                type="color"
                aria-label={t("admin.theme.picker", { token })}
                className="size-9 shrink-0 cursor-pointer rounded-md border border-input bg-background p-1"
                // The picker takes #rrggbb only.
                value={swatch.length === 4 ? `#${[...swatch.slice(1)].map((c) => c + c).join("")}` : swatch}
                onChange={(e) => set(token, e.target.value)}
              />
            ) : null}
            {token === FONT_TOKEN ? (
              <select id={id} className={inputClass} value={value} onChange={(e) => set(token, e.target.value)} {...described}>
                {Object.keys(FONT_STACKS).map((f) => (
                  <option key={f} value={f}>{f === "inter" ? t("admin.theme.font.inter") : f}</option>
                ))}
              </select>
            ) : (
              <input id={id} className={`${inputClass} font-mono aria-invalid:border-destructive`} spellCheck={false} autoComplete="off" value={value} onChange={(e) => set(token, e.target.value)} {...described} />
            )}
          </div>
          <Button type="button" variant="link" size="sm" aria-label={t("admin.theme.resetToken", { token })} onClick={() => set(token, undefined)}>
            {t("admin.theme.reset")}
          </Button>
        </div>
        {problem ? <p id={`${id}-error`} className="text-sm text-destructive">{problem}</p> : null}
      </div>
    )
  }

  const group = (title: MessageId, tokens: readonly string[], hint?: MessageId) => (
    <section className="flex flex-col gap-3 p-6">
      <h2 className="text-sm font-semibold">{t(title)}</h2>
      {hint ? <p className="text-xs text-muted-foreground">{t(hint)}</p> : null}
      {title === "admin.theme.group.radius" ? <div className="grid gap-3 sm:grid-cols-3">{tokens.map((x) => row(x, true))}</div> : tokens.map((x) => row(x))}
    </section>
  )

  return (
    <form
      className="mx-auto flex max-w-6xl flex-col gap-6"
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        if (blocked || notice === "saved" || save.isPending) return
        setRefusal(null)
        setNotice(null)
        save.mutate()
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Heading />
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" className="border-input" disabled={save.isPending} onClick={() => change(draftOf(base))}>{t("admin.theme.resetUnsaved")}</Button>
          <Button type="submit" disabled={blocked || notice === "saved" || save.isPending} {...(blocked ? { "aria-describedby": "theme-blocked" } : {})}>
            {t("admin.theme.save")}
          </Button>
          {blocked ? <p id="theme-blocked" className="text-sm text-destructive">{t(invalid.length ? "admin.theme.blockedInvalid" : "admin.theme.blocked")}</p> : null}
        </div>
      </div>

      <Tabs value={mode} onValueChange={(v) => setMode(v as Mode)}>
        <div className="flex flex-wrap items-center gap-4 border-b">
          <TabsList variant="line" aria-label={t("admin.theme.modes")}>
            {MODES.map((m) => (
              <TabsTrigger key={m} value={m}>
                {t(MODE_LABEL[m])}
                {failures.some((f) => f.mode === m) || invalid.some((i) => i.mode === m) ? (
                  <>
                    <CircleAlertIcon aria-hidden="true" className="text-destructive" />
                    <span className="sr-only">{t("admin.theme.tabHasProblems")}</span>
                  </>
                ) : null}
              </TabsTrigger>
            ))}
          </TabsList>
          <span className="text-xs text-muted-foreground">{t("admin.theme.darkHint")}</span>
        </div>
        <div className="flex flex-col gap-4 pt-4 empty:hidden">
      {notice === "saved" ? (
        <div role="status" className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card p-4 text-sm">
          <span>{t("admin.theme.saved")}</span>
          <Link to="/portal" className="font-medium underline">{t("admin.theme.openPortal")}</Link>
        </div>
      ) : null}
      {notice === "conflict" || notice === "failed" ? (
        <div ref={alert} tabIndex={-1} role="alert" className={ALERT}>
          <p>{t(notice === "conflict" ? "admin.theme.conflict" : "admin.theme.saveFailed")}</p>
          {notice === "conflict" ? (
            <div className="flex items-center gap-3">
              <span className="rounded-full border px-2 py-0.5 text-xs">{t("admin.theme.latestLoaded")}</span>
              <Button type="button" variant="outline" size="sm" className="border-input" onClick={() => setNotice(null)}>{t("admin.theme.dismiss")}</Button>
            </div>
          ) : null}
        </div>
      ) : null}
      {refusal ? (
        <div ref={alert} tabIndex={-1} role="alert" className={ALERT}>
          {refusal.code === "theme_contrast"
            ? t("admin.theme.refusedContrast", { mode: refusal.error.mode ?? "", pair: refusal.error.pair ?? "", ratio: String(refusal.error.ratio), required: String(refusal.error.required) })
            : t("admin.theme.refusedInvalid")}
        </div>
      ) : null}
      {blocked ? (
        <div role="alert" className={ALERT}>
          {invalid.length ? (
            <>
              <p className="font-semibold">{t("admin.theme.fixInvalid", { count: invalid.length })}</p>
              <ul>
                {invalid.map((i) => (
                  <li key={`${i.mode} ${i.token}`}>{invalidLine(i)}</li>
                ))}
              </ul>
            </>
          ) : null}
          {failures.length ? (
            <>
              <p className="font-semibold">{t("admin.theme.fixFailures", { count: failures.length })}</p>
              <ul>
                {failures.map((f) => (
                  <li key={`${f.mode} ${f.pair}`}>{f.mode === mode ? failureLine(f) : inMode(f.mode, failureLine(f))}</li>
                ))}
              </ul>
            </>
          ) : null}
        </div>
      ) : null}
        </div>
        <TabsContent value={mode}>
          <div className="grid items-start gap-6 pt-4 lg:grid-cols-12">
            {/* The answer replaces the form: anything typed while a save is pending would be lost. */}
            <fieldset disabled={save.isPending} className={`${CARD} min-w-0 divide-y lg:col-span-7`}>
              {group("admin.theme.group.accent", COLOUR_GROUPS.accent)}
              {group("admin.theme.group.surface", COLOUR_GROUPS.surface)}
              {group("admin.theme.group.radius", RADIUS_TOKENS, "admin.theme.radiusHint")}
              {group("admin.theme.group.font", [FONT_TOKEN])}
              <p className="px-6 py-4 text-xs text-muted-foreground">{t("admin.theme.fixedNote")}</p>
            </fieldset>
            <div className="flex flex-col gap-5 lg:sticky lg:top-6 lg:col-span-5">
              <Preview mode={mode} values={resolved} />
              <section className={`${CARD} flex flex-col gap-2 p-4`}>
                <h2 className="text-sm font-semibold">{t("admin.theme.contrast")}</h2>
                {failures.length ? (
                  <>
                    <p className="flex items-center gap-2 text-sm font-semibold text-destructive">
                      <CircleAlertIcon aria-hidden="true" className="size-4" />
                      {t("admin.theme.pairsFail", { count: failures.length })}
                    </p>
                    <ul className="text-xs">
                      {failures.map((f) => (
                        <li key={`${f.mode} ${f.pair}`}>{inMode(f.mode, `${f.pair} — ${f.ratio}:1`)}</li>
                      ))}
                    </ul>
                  </>
                ) : (
                  <>
                    <p className="flex items-center gap-2 text-sm font-semibold">
                      <CircleCheckIcon aria-hidden="true" className="size-4 text-nava-success" />
                      {t("admin.theme.pairsPass", { count: contrastPairs.length })}
                    </p>
                    <p className="text-xs text-muted-foreground">{t("admin.theme.pairsCovered")}</p>
                  </>
                )}
              </section>
            </div>
          </div>
        </TabsContent>
      </Tabs>
    </form>
  )
}

/** A sample of the hosted portal in the shown mode. Only this box takes the edited values; it is a picture, not controls. */
function Preview({ mode, values }: { mode: Mode; values: ThemeValues }) {
  const t = useT()
  const me = useMe().data
  const tenant = me ? tenantLabel(me) : ""
  const [rule, setRule] = React.useState<ReturnType<typeof themeSheet> | null>(null)
  React.useLayoutEffect(() => {
    const made = themeSheet(["[data-theme-preview]"])
    setRule(made)
    return made.remove
  }, [])
  React.useLayoutEffect(() => {
    if (rule) applyResolved(rule.styles[0]!, values)
  }, [rule, values])
  const box = "border border-nava-border bg-nava-surface rounded-[var(--nava-radius-lg)]"
  return (
    <section className={`${CARD} overflow-hidden`}>
      <div className="flex items-center justify-between border-b px-4 py-3">
        <h2 className="text-sm font-semibold">{t("admin.theme.preview", { mode: t(MODE_LABEL[mode]) })}</h2>
        <span className="text-xs text-muted-foreground">{t("admin.theme.previewKind")}</span>
      </div>
      <div data-theme-preview aria-hidden="true" className="flex flex-col gap-3 bg-nava-bg p-4 text-nava-text [font-family:var(--nava-font-family-sans)]">
        <div className={`${box} flex items-center justify-between px-3 py-2 text-xs`}>
          <span className="flex items-center gap-2 font-semibold">
            <span className="grid size-5 place-items-center rounded-[var(--nava-radius-sm)] bg-nava-accent text-nava-on-accent">{Array.from(tenant || t("admin.theme.previewKind"))[0]}</span>
            {tenant || t("admin.theme.previewKind")}
          </span>
          <span>{t("portal.myRequests.title")}</span>
        </div>
        <div className={`${box} flex flex-col gap-3 p-4`}>
          <div className="flex items-start justify-between gap-2">
            <div>
              <span className="font-mono text-xs">{t("admin.theme.sample.number")}</span>
              <p className="text-sm font-semibold">{t("admin.theme.sample.title")}</p>
            </div>
            <span className="rounded-full bg-nava-accent-subtle px-2 py-0.5 text-xs font-semibold text-nava-accent-text">{t("admin.theme.sample.state")}</span>
          </div>
          <div className="flex flex-col gap-1 text-xs">
            <span>{t("admin.theme.sample.comment")}</span>
            <div className="rounded-[var(--nava-radius-md)] border border-nava-focus px-2.5 py-1.5">{t("admin.theme.sample.typed")}</div>
          </div>
          <div className="flex justify-end">
            <span className="rounded-[var(--nava-radius-md)] bg-nava-accent px-3 py-1.5 text-xs font-medium text-nava-on-accent">{t("admin.theme.sample.post")}</span>
          </div>
        </div>
      </div>
    </section>
  )
}
