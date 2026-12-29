import * as React from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { Button, buttonVariants, FieldError, Input, Textarea } from "@nava/ui"
import { ChevronDownIcon, ChevronRightIcon, CircleCheckIcon, EyeIcon, EyeOffIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { NetworkError, OperatorProblem, type OnboardedTenant, type OnboardRequest } from "~/api/operator"
import { useT, type MessageId } from "~/i18n/i18n"
import { parseDomains } from "~/lib/format"
import { CopyButton } from "~/shared/CopyButton"
import { StateBadge } from "~/shared/StateBadge"

type Provider = "oidc" | "saml"

/** The settings per provider (docs/operator/onboarding.md, internal/onboard/idp.go): required first, then the optional ones. */
export const IDP_FIELDS: Record<Provider, { required: string[]; optional: string[] }> = {
  oidc: { required: ["clientId", "authorizationUrl", "tokenUrl", "jwksUrl"], optional: ["logoutUrl", "userInfoUrl", "issuer", "defaultScope"] },
  saml: { required: ["entityId", "idpEntityId", "singleSignOnServiceUrl", "signingCertificate"], optional: ["singleLogoutServiceUrl", "nameIDPolicyFormat", "principalType", "principalAttribute", "wantAssertionsSigned", "postBindingAuthnRequest", "postBindingResponse"] },
}
/** The two selects of the SAML section. The first option of each sends no key (the IdP or Keycloak default). */
export const NAME_ID_FORMATS: Array<{ value: string; label: MessageId }> = [
  { value: "", label: "onboard.nameId.default" },
  { value: "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress", label: "onboard.nameId.email" },
  { value: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent", label: "onboard.nameId.persistent" },
  { value: "urn:oasis:names:tc:SAML:2.0:nameid-format:transient", label: "onboard.nameId.transient" },
  { value: "urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified", label: "onboard.nameId.unspecified" },
]
export const PRINCIPAL_TYPES: Array<{ value: string; label: MessageId }> = [
  { value: "", label: "onboard.principal.subject" },
  { value: "ATTRIBUTE", label: "onboard.principal.attribute" },
  { value: "FRIENDLY_ATTRIBUTE", label: "onboard.principal.friendly" },
]
const CHECKBOXES = ["wantAssertionsSigned", "postBindingAuthnRequest", "postBindingResponse"]
const needsAttribute = (c: Record<string, string>) => c.principalType === "ATTRIBUTE" || c.principalType === "FRIENDLY_ATTRIBUTE"
const HELP: Record<string, MessageId> = {
  idpEntityId: "onboard.help.idpEntityId",
  nameIDPolicyFormat: "onboard.help.nameIDPolicyFormat",
  principalType: "onboard.help.principalType",
  principalAttribute: "onboard.help.principalAttribute",
  wantAssertionsSigned: "onboard.help.wantAssertionsSigned",
  postBindingAuthnRequest: "onboard.help.postBindingAuthnRequest",
  postBindingResponse: "onboard.help.postBindingResponse",
}
const URL_KEYS = new Set(["authorizationUrl", "tokenUrl", "jwksUrl", "logoutUrl", "userInfoUrl", "issuer", "singleSignOnServiceUrl", "singleLogoutServiceUrl"])
const SECRET = "clientSecret"
const PLACEHOLDERS: Record<string, MessageId> = { entityId: "onboard.entityIdPlaceholder", idpEntityId: "onboard.idpEntityIdPlaceholder", singleSignOnServiceUrl: "onboard.ssoPlaceholder", singleLogoutServiceUrl: "onboard.sloPlaceholder" }

interface Form {
  displayName: string
  domains: string
  adminEmail: string
  provider: Provider
  idpDisplayName: string
  config: Record<string, string>
}
const EMPTY: Form = { displayName: "", domains: "", adminEmail: "", provider: "oidc", idpDisplayName: "", config: {} }

type Errors = Record<string, string>
type Outcome = { kind: "none" } | { kind: "refused" } | { kind: "retry" } | { kind: "message"; text: MessageId }

export function buildRequest(f: Form): OnboardRequest {
  const config: Record<string, string> = {}
  const keys = [...IDP_FIELDS[f.provider].required, ...(f.provider === "oidc" ? [SECRET] : []), ...IDP_FIELDS[f.provider].optional]
  for (const k of keys) {
    if (k === "principalAttribute" && !needsAttribute(f.config)) continue // not shown, so not sent
    const v = (f.config[k] ?? "").trim()
    // The certificate and the secret are kept exactly as typed apart from the outer blanks.
    if (v) config[k] = v
  }
  return {
    admin_email: f.adminEmail.trim(),
    email_domains: parseDomains(f.domains),
    ...(f.displayName.trim() ? { display_name: f.displayName.trim() } : {}),
    identity_provider: { provider_id: f.provider, ...(f.idpDisplayName.trim() ? { display_name: f.idpDisplayName.trim() } : {}), config },
  }
}

/** The request as it may be kept after it was sent: no client secret. */
export function withoutSecret(body: OnboardRequest): OnboardRequest {
  const { [SECRET]: _secret, ...config } = body.identity_provider.config
  return { ...body, identity_provider: { ...body.identity_provider, config } }
}

export function validate(f: Form, t: ReturnType<typeof useT>): Errors {
  const e: Errors = {}
  const domains = parseDomains(f.domains)
  if (f.displayName.trim() && (f.displayName.trim().length > 128 || f.displayName.includes("@"))) e.displayName = t("onboard.displayNameInvalid")
  if (domains.length === 0) e.domains = t("onboard.domainsRequired")
  else if (domains.length > 20) e.domains = t("onboard.domainsTooMany")
  const email = f.adminEmail.trim().toLowerCase()
  if (!email) e.adminEmail = t("onboard.adminEmailRequired")
  else if (domains.length > 0 && !domains.includes(email.slice(email.lastIndexOf("@") + 1))) e.adminEmail = t("onboard.adminEmailDomain")
  for (const k of IDP_FIELDS[f.provider].required) if (!(f.config[k] ?? "").trim()) e[`config.${k}`] = t("onboard.field.missing")
  if (f.provider === "saml" && needsAttribute(f.config) && !(f.config.principalAttribute ?? "").trim()) e["config.principalAttribute"] = t("onboard.field.missing")
  return e
}

/** Which form field a problem's JSON pointer belongs to. */
function fieldOf(pointer: string): string | null {
  if (pointer.startsWith("/identity_provider/config/")) return `config.${pointer.slice("/identity_provider/config/".length)}`
  if (pointer === "/display_name") return "displayName"
  if (pointer === "/admin_email") return "adminEmail"
  if (pointer.startsWith("/email_domains")) return "domains"
  if (pointer === "/identity_provider/display_name") return "idpDisplayName"
  return null
}

const newKey = () => globalThis.crypto.randomUUID()

/**
 * Stitch "Operator / Onboard tenant" (Empty OIDC form, Empty SAML form, Sending, Domain already claimed, Settings refused,
 * Server error safe to retry, Done). The Idempotency-Key is made when the form opens, kept across a retry, and replaced when any
 * field changes. It is shown with a copy button: a lost key leaves a half-made customer. The client secret is a password field, held
 * only in this component's state while the form is open, and dropped when the request succeeds.
 */
export function Onboard() {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const [form, setForm] = React.useState<Form>(EMPTY)
  const [key, setKey] = React.useState(newKey)
  const [errors, setErrors] = React.useState<Errors>({})
  const [outcome, setOutcome] = React.useState<Outcome>({ kind: "none" })
  const [showSecret, setShowSecret] = React.useState(false)
  const [done, setDone] = React.useState<{ result: OnboardedTenant; replayed: boolean; name: string; email: string; domains: string[] } | null>(null)
  // Focus moves after the render that re-enables the fields: a disabled field cannot take it.
  const [advancedOpen, setAdvancedOpen] = React.useState(false)
  const [focusId, setFocusId] = React.useState<string | null>(null)

  const change = (patch: Partial<Form>, field?: string) => {
    setForm((f) => ({ ...f, ...patch }))
    setKey(newKey()) // another body is another request
    if (field) setErrors((e) => ({ ...e, [field]: "" }))
    setOutcome({ kind: "none" })
  }
  const setConfig = (k: string, v: string) => {
    setForm((f) => ({ ...f, config: { ...f.config, [k]: v } }))
    setKey(newKey())
    setErrors((e) => ({ ...e, [`config.${k}`]: "" }))
    setOutcome({ kind: "none" })
  }

  const send = useMutation({
    mutationFn: async () => {
      const body = buildRequest(form)
      const result = await api.onboard(body, key)
      // What React Query keeps as the mutation result must not hold the client secret.
      return { result, body: withoutSecret(body) }
    },
    onSuccess: async ({ result, body }) => {
      setForm((f) => ({ ...f, config: { ...f.config, [SECRET]: "" } })) // the secret is not kept
      setDone({ result, replayed: result.replayed === true, name: body.display_name ?? "", email: body.admin_email, domains: body.email_domains })
      await qc.invalidateQueries({ queryKey: ["tenants"] })
    },
    onError: (e) => {
      if (e instanceof OperatorProblem) {
        const fields: Errors = {}
        for (const p of e.fields) {
          const f = fieldOf(p.pointer)
          if (!f) continue
          // "Required" only when the value is empty or the platform says so: a filled-in field the platform refused is not missing.
          const empty = f.startsWith("config.") && !(form.config[f.slice(7)] ?? "").trim()
          fields[f] = e.code !== "invalid_idp_config" ? t("onboard.refused") : p.rule === "required" || empty ? t("onboard.field.missing") : t("onboard.field.refusedValue")
        }
        if (e.status === 409 && e.code === "domain_claimed") {
          const index = e.fields.map((p) => /^\/email_domains\/(\d+)$/.exec(p.pointer)?.[1]).find((n) => n !== undefined)
          const domain = index === undefined ? undefined : buildRequest(form).email_domains[Number(index)]
          setErrors({ ...fields, domains: domain ? t("onboard.domainClaimedNamed", { domain }) : t("onboard.domainClaimed") })
          setOutcome({ kind: "none" })
          setFocusId("onboard-domains")
        } else if (e.status === 422 && e.code === "invalid_idp_config") {
          setErrors(fields)
          setOutcome({ kind: "refused" })
          // A refused optional setting is inside the closed section: open it and put focus on the first one.
          const hidden = IDP_FIELDS[form.provider].optional.find((k) => fields[`config.${k}`])
          if (hidden) {
            setAdvancedOpen(true)
            setFocusId(`onboard-${hidden}`)
          }
        } else if (e.status === 422) {
          setErrors(fields)
          setOutcome({ kind: "message", text: "onboard.refused" })
        } else if (e.status === 409 && e.code === "onboarding_tenant_suspended") setOutcome({ kind: "message", text: "onboard.suspended" })
        else if (e.status === 409 && e.code === "idempotency_key_reuse") setOutcome({ kind: "message", text: "onboard.keyReuse" })
        else if (e.status === 409 && e.code === "onboarding_abandoned") setOutcome({ kind: "message", text: "onboard.abandoned" })
        else if (e.status === 409) setOutcome({ kind: "message", text: "onboard.conflict" })
        else if (e.status === 429) setOutcome({ kind: "message", text: "onboard.rateLimited" })
        else if (e.status >= 500 || e.status === 400) setOutcome({ kind: e.status >= 500 ? "retry" : "message", text: "onboard.refused" } as Outcome)
        else setOutcome({ kind: "message", text: "onboard.refused" })
      } else if (e instanceof NetworkError) setOutcome({ kind: "retry" })
      else setOutcome({ kind: "retry" })
      if (!(e instanceof OperatorProblem && (e.code === "domain_claimed" || (e.code === "invalid_idp_config" && IDP_FIELDS[form.provider].optional.some((k) => e.fields.some((p) => fieldOf(p.pointer) === `config.${k}`)))))) setFocusId("onboard-alert")
    },
  })

  const sending = send.isPending
  React.useEffect(() => {
    if (focusId && !sending) {
      document.getElementById(focusId)?.focus()
      setFocusId(null)
    }
  }, [focusId, sending])

  const submit = (ev: React.FormEvent) => {
    ev.preventDefault()
    if (send.isPending) return
    const found = validate(form, t)
    setErrors(found)
    setOutcome({ kind: "none" })
    const order = ["displayName", "domains", "adminEmail", ...IDP_FIELDS[form.provider].required.map((k) => `config.${k}`), "config.principalAttribute"]
    const first = order.find((k) => found[k])
    if (first) {
      if (first === "config.principalAttribute") setAdvancedOpen(true)
      setFocusId(`onboard-${first.replace("config.", "")}`)
      return
    }
    send.mutate()
  }

  if (done) {
    const name = done.name
    return (
      <div className="mx-auto flex max-w-2xl flex-col gap-4">
        <Crumbs />
        <section aria-labelledby="done-title" data-testid="onboard-done" className="rounded-2xl border border-[var(--nava-color-border)] p-8">
          <CircleCheckIcon className="mb-4 size-10 text-[var(--nava-color-success)]" aria-hidden="true" />
          <h1 id="done-title" className="text-2xl font-semibold">{t("onboard.done.title")}</h1>
          {/* The name and the email are text: React escapes them. */}
          <p className="mt-2 text-[var(--nava-color-text-2)]">{name ? t("onboard.done.body", { name, email: done.email }) : t("onboard.done.bodyUnnamed", { email: done.email })}</p>
          {done.replayed ? <p role="status" data-testid="onboard-replayed" className="mt-4 rounded-lg border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] p-3 text-sm">{t("onboard.done.replayed")}</p> : null}
          <dl className="mt-6 divide-y divide-[var(--nava-color-border)] rounded-lg border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] px-4">
            <div className="flex items-center justify-between gap-4 py-3">
              <dt>{t("onboard.done.id")}</dt>
              <dd className="flex items-center gap-2"><code className="font-mono text-sm">{done.result.tenant_id}</code><CopyButton value={done.result.tenant_id} label={t("copy.id")} text={t("copy.id")} variant="outline" /></dd>
            </div>
            <div className="flex items-center justify-between py-3"><dt>{t("onboard.done.state")}</dt><dd><StateBadge state={done.result.state} /></dd></div>
            <div className="flex items-center justify-between py-3"><dt>{t("onboard.done.domains")}</dt><dd>{done.domains.join(", ")}</dd></div>
          </dl>
          <div className="mt-6 flex flex-wrap items-center gap-3">
            <Link to="/tenants/$id" params={{ id: done.result.tenant_id }} className={buttonVariants({ size: "lg" })}>{t("onboard.done.open")}</Link>
            <Link to="/tenants" className={buttonVariants({ variant: "outline", size: "lg" })}>{t("onboard.done.back")}</Link>
            <Button type="button" variant="link" className="ml-auto" onClick={() => { setDone(null); setForm(EMPTY); setKey(newKey()); setErrors({}); setOutcome({ kind: "none" }) }}>{t("onboard.done.another")}</Button>
          </div>
        </section>
      </div>
    )
  }

  const p = form.provider
  const fieldProps = (name: string) => ({
    id: `onboard-${name}`,
    disabled: sending,
    "aria-invalid": errors[name] ? (true as const) : undefined,
    "aria-describedby": [`onboard-${name}-help`, errors[name] ? `onboard-${name}-error` : ""].filter(Boolean).join(" "),
  })
  const errorCount = Object.values(errors).filter(Boolean).length

  return (
    <form onSubmit={submit} noValidate aria-busy={sending} className="mx-auto flex max-w-3xl flex-col gap-6">
      <Crumbs />
      <header>
        <h1 className="text-3xl font-semibold">{t("onboard.title")}</h1>
        <p className="text-[var(--nava-color-text-2)]">{t("onboard.subtitle")}</p>
      </header>

      <section aria-labelledby="key-title" className="rounded-xl border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] p-5">
        <h2 id="key-title" className="mb-2 text-sm font-semibold">{t("onboard.key.title")}</h2>
        <div className="flex items-center gap-3">
          <output data-testid="idempotency-key" aria-label={t("onboard.key.title")} className="block flex-1 overflow-x-auto rounded-lg border border-[var(--nava-color-border)] bg-[var(--nava-color-surface)] px-3 py-2 font-mono text-sm">{key}</output>
          <CopyButton value={key} label={t("onboard.key.title")} text={t("copy.key")} variant="outline" />
        </div>
        <p className="mt-2 text-sm text-[var(--nava-color-text-2)]">{t("onboard.key.help")}</p>
      </section>

      {outcome.kind !== "none" || errorCount > 0 ? (
        <div id="onboard-alert" tabIndex={-1} role="alert" data-testid={`onboard-${outcome.kind === "none" ? "invalid" : outcome.kind}`} className="rounded-lg border border-[var(--nava-color-danger)]/40 bg-[var(--nava-color-danger-subtle)] p-4 text-[var(--nava-color-danger)]">
          {outcome.kind === "refused" ? (
            <><p className="font-semibold">{t("onboard.settingsRefused.title")}</p><p>{t("onboard.settingsRefused.body")}</p></>
          ) : outcome.kind === "retry" ? (
            <><p className="font-semibold">{t("onboard.serverError.title")}</p><p>{t("onboard.serverError.body")}</p><p className="mt-1 font-mono text-sm">{t("onboard.serverError.keep", { key })}</p></>
          ) : outcome.kind === "message" ? (
            <p>{t(outcome.text)}</p>
          ) : (
            <p>{t("onboard.fixErrors", { count: errorCount })}</p>
          )}
        </div>
      ) : null}
      {sending ? <p role="status" className="text-[var(--nava-color-text-2)]">{t("onboard.sendingNote")}</p> : null}

      <fieldset className="flex flex-col gap-5 rounded-xl border border-[var(--nava-color-border)] p-6" disabled={sending}>
        <legend className="px-1 text-lg font-semibold">{t("onboard.customer")}</legend>
        <Field name="displayName" label={t("onboard.displayName")} help={t("onboard.displayNameHelp")} error={errors.displayName}>
          <Input {...fieldProps("displayName")} value={form.displayName} maxLength={200} placeholder={t("onboard.displayNamePlaceholder")} autoComplete="off" onChange={(e) => change({ displayName: e.target.value }, "displayName")} />
        </Field>
        <Field name="domains" label={t("onboard.domains")} required help={t("onboard.domainsHelp")} error={errors.domains}>
          <Input {...fieldProps("domains")} value={form.domains} placeholder={t("onboard.domainsPlaceholder")} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={(e) => change({ domains: e.target.value }, "domains")} />
        </Field>
        <Field name="adminEmail" label={t("onboard.adminEmail")} required help={t("onboard.adminEmailHelp")} error={errors.adminEmail}>
          <Input {...fieldProps("adminEmail")} type="email" value={form.adminEmail} placeholder={t("onboard.adminEmailPlaceholder")} autoComplete="off" onChange={(e) => change({ adminEmail: e.target.value }, "adminEmail")} />
        </Field>
      </fieldset>

      <fieldset className="flex flex-col gap-5 rounded-xl border border-[var(--nava-color-border)] p-6" disabled={sending}>
        <legend className="px-1 text-lg font-semibold">{t("onboard.idp")}</legend>
        <p id="onboard-provider-label" className="-mb-3 text-sm font-medium">{t("onboard.provider")}</p>
        <div role="radiogroup" aria-labelledby="onboard-provider-label" className="inline-flex w-fit overflow-hidden rounded-lg border border-[var(--nava-color-border)]">
          {(["oidc", "saml"] as const).map((v) => (
            <label key={v} className={`cursor-pointer px-5 py-2 text-sm font-medium has-[:focus-visible]:outline has-[:focus-visible]:outline-2 ${p === v ? "bg-[var(--nava-color-accent)] text-[var(--nava-color-on-accent)]" : ""}`}>
              <input type="radio" name="provider" value={v} checked={p === v} className="sr-only" onChange={() => change({ provider: v, config: {} })} />
              {t(`onboard.provider.${v}`)}
            </label>
          ))}
        </div>
        <Field name="idpDisplayName" label={t("onboard.idpDisplayName")} error={errors.idpDisplayName}>
          <Input {...fieldProps("idpDisplayName")} value={form.idpDisplayName} maxLength={128} placeholder={t(p === "saml" ? "onboard.idpDisplayNamePlaceholderSaml" : "onboard.idpDisplayNamePlaceholder")} autoComplete="off" onChange={(e) => change({ idpDisplayName: e.target.value }, "idpDisplayName")} />
        </Field>
        {p === "oidc" ? (
          <>
            {configField("clientId")}
            <Field name={SECRET} label={t("onboard.field.clientSecret")} error={errors["config.clientSecret"]}>
              <div className="relative">
                {/* A password field, never stored or logged; autocomplete is off so a password manager does not keep it. */}
                <Input {...fieldProps(SECRET)} type={showSecret ? "text" : "password"} value={form.config[SECRET] ?? ""} placeholder={t("onboard.secretPlaceholder")} autoComplete="off" spellCheck={false} className="pr-10" onChange={(e) => setConfig(SECRET, e.target.value)} />
                <Button type="button" variant="ghost" size="icon-sm" className="absolute right-1 top-1/2 -translate-y-1/2" aria-pressed={showSecret} aria-label={showSecret ? t("onboard.secretHide") : t("onboard.secretShow")} onClick={() => setShowSecret((s) => !s)}>
                  {showSecret ? <EyeOffIcon aria-hidden="true" /> : <EyeIcon aria-hidden="true" />}
                </Button>
              </div>
            </Field>
          </>
        ) : null}
        {IDP_FIELDS[p].required.filter((k) => !(p === "oidc" && k === "clientId")).map((k) => configField(k))}
        {/* A disclosure button, then the note, then the fields. The note is outside the button, so the button's name is only the heading, and it stays visible while the section is closed: it holds a rule the operator must know before sending. */}
        <div className="space-y-1 border-t border-[var(--nava-color-border)] pt-4">
          <button type="button" id="onboard-advanced-toggle" aria-expanded={advancedOpen} aria-controls="onboard-advanced" onClick={() => setAdvancedOpen((o) => !o)} className="flex items-center gap-1.5 rounded text-sm font-medium focus-visible:outline focus-visible:outline-2">
            {advancedOpen ? <ChevronDownIcon className="size-4" aria-hidden="true" /> : <ChevronRightIcon className="size-4" aria-hidden="true" />}
            <span>{t(`onboard.advanced.${p}`)}</span>
          </button>
          <p data-testid="advanced-note" className="pl-5.5 text-sm text-[var(--nava-color-text-2)]">{t(`onboard.advanced.${p}Note`)}</p>
        </div>
        <div id="onboard-advanced" hidden={!advancedOpen}>
          <div className="mt-4 flex flex-col gap-5 pl-6">
            {p === "oidc" ? IDP_FIELDS.oidc.optional.map((k) => configField(k, true)) : (
              <>
                {configField("singleLogoutServiceUrl", true)}
                {selectField("nameIDPolicyFormat", NAME_ID_FORMATS)}
                {selectField("principalType", PRINCIPAL_TYPES)}
                {needsAttribute(form.config) ? configField("principalAttribute", true, true) : null}
                <fieldset className="flex flex-col gap-3">
                  <legend className="sr-only">{t("onboard.bindings")}</legend>
                  {CHECKBOXES.map((k) => checkboxField(k))}
                </fieldset>
              </>
            )}
          </div>
        </div>
      </fieldset>

      <div className="flex justify-end gap-3">
        <Link to="/tenants" className={buttonVariants({ variant: "outline", size: "lg" })} aria-disabled={sending}>{t("onboard.cancel")}</Link>
        <Button type="submit" size="lg" disabled={sending} aria-disabled={sending}>{sending ? t("onboard.sending") : outcome.kind === "retry" ? t("onboard.retry") : t("onboard.submit")}</Button>
      </div>
    </form>
  )

  // A render function, not a component: a component defined here would be a new type on every keystroke and lose focus.
  function describedBy(k: string) {
    return [HELP[k] ? `onboard-${k}-help` : "", errors[`config.${k}`] ? `onboard-${k}-error` : ""].filter(Boolean).join(" ") || undefined
  }
  function selectField(k: string, options: Array<{ value: string; label: MessageId }>) {
    return (
      <Field key={k} name={k} label={t(`onboard.field.${k}` as MessageId)} help={HELP[k] ? t(HELP[k]) : undefined} error={errors[`config.${k}`]}>
        <select id={`onboard-${k}`} disabled={sending} aria-describedby={describedBy(k)} value={form.config[k] ?? ""} onChange={(e) => setConfig(k, e.target.value)} className="h-8 w-full rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50">
          {options.map((o) => <option key={o.value} value={o.value}>{t(o.label)}</option>)}
        </select>
      </Field>
    )
  }
  function checkboxField(k: string) {
    return (
      <div key={k} className="flex items-start gap-3">
        <input id={`onboard-${k}`} type="checkbox" disabled={sending} checked={form.config[k] === "true"} aria-describedby={describedBy(k)} onChange={(e) => setConfig(k, e.target.checked ? "true" : "")} className="mt-0.5 size-5 shrink-0 accent-[var(--nava-color-accent)]" />
        <div>
          <label htmlFor={`onboard-${k}`} className="text-sm font-medium">{t(`onboard.field.${k}` as MessageId)}</label>
          <p id={`onboard-${k}-help`} className="text-sm text-[var(--nava-color-text-2)]">{t(HELP[k]!)}</p>
        </div>
      </div>
    )
  }
  function configField(k: string, optional = false, required = false) {
    const name = `config.${k}`
    const label = t(`onboard.field.${k}` as MessageId)
    const common = { id: `onboard-${k}`, disabled: sending, "aria-invalid": errors[name] ? (true as const) : undefined, "aria-describedby": describedBy(k) }
    return (
      <Field key={k} name={k} label={label} required={!optional || required} help={HELP[k] ? t(HELP[k]) : undefined} error={errors[name]}>
        {k === "signingCertificate" ? (
          <Textarea {...common} placeholder={t("onboard.certPlaceholder")} rows={6} spellCheck={false} autoComplete="off" className="font-mono" value={form.config[k] ?? ""} onChange={(e) => setConfig(k, e.target.value)} />
        ) : (
          <Input {...common} value={form.config[k] ?? ""} placeholder={PLACEHOLDERS[k] ? t(PLACEHOLDERS[k]) : URL_KEYS.has(k) ? t("onboard.urlPlaceholder") : undefined} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={(e) => setConfig(k, e.target.value)} />
        )}
      </Field>
    )
  }
}

function Crumbs() {
  const t = useT()
  return (
    <nav aria-label={t("tenant.breadcrumb")} className="text-sm text-[var(--nava-color-text-2)]">
      <Link to="/tenants" className="hover:underline">{t("onboard.breadcrumb.tenants")}</Link> <span aria-hidden="true">/</span> <span aria-current="page" className="text-[var(--nava-color-text)]">{t("onboard.title")}</span>
    </nav>
  )
}

function Field({ name, label, required = false, help, error, children }: { name: string; label: string; required?: boolean; help?: string | undefined; error?: string | undefined; children: React.ReactNode }) {
  const t = useT()
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={`onboard-${name}`} className="text-sm font-medium">
        {label}
        {required ? <span aria-hidden="true" className="ml-1 text-[var(--nava-color-danger)]">*</span> : null}
        {required ? <span className="sr-only"> ({t("onboard.requiredMark")})</span> : null}
      </label>
      {children}
      {help ? <p id={`onboard-${name}-help`} className="text-sm text-[var(--nava-color-text-2)]">{help}</p> : null}
      {error ? <FieldError id={`onboard-${name}-error`}>{error}</FieldError> : null}
    </div>
  )
}

