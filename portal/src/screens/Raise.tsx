import * as React from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { isRecord, schemaPointer, type JsonSchema } from "@nava/forms-core"
import { NavaProblem, type Capabilities, type NavaRecord } from "@nava/sdk"
import { hasUnsupportedRequired, SchemaForm, type FormTranslate, type Values } from "@nava/ui/forms"

import { useServices, useSession } from "../context"
import { canRaise, useKey, useTypeQueries, useTypes } from "../data"
import { contactHref, errorText } from "../format"
import { t } from "../i18n"
import { Link, navigate, paths } from "../router"
import { BackLink, Bone, CARD, ErrorBox, Loading, LoadError, Spinner, StateCard, Title } from "../ui"

export function RaisePage({ type }: { type: string | undefined }) {
  const { types, ready, failed, retry } = useTypes()
  const open = types.filter((x) => canRaise(x.caps))
  const chosen = type ?? (open.length === 1 ? open[0]!.key : undefined)
  const found = open.find((x) => x.key === chosen)
  // Nothing to raise, or a type that isn't open to them: My tickets, without saying why.
  const away = ready && (open.length === 0 || (chosen !== undefined && !found))
  React.useEffect(() => {
    if (away) navigate(paths.tickets(), true)
  }, [away])

  if (failed) return <Frame plain>{<LoadError onRetry={retry} />}</Frame>
  if (!ready || away) return <FormLoading />
  if (found) return <RaiseForm type={found.key} caps={found.caps} />
  return (
    <Frame>
      <p id="choose" className="text-muted-foreground">
        {t("raise.choose")}
      </p>
      <ul aria-labelledby="choose" className={`${CARD} divide-y`}>
        {open.map((x) => (
          <li key={x.key}>
            <Link to={paths.raise(x.key)} className="flex min-h-14 items-center px-4 py-3 break-words text-nava-accent-text underline">
              {x.name}
            </Link>
          </li>
        ))}
      </ul>
    </Frame>
  )
}

function Frame({ plain = false, children }: { plain?: boolean; children: React.ReactNode }) {
  return (
    <div className="flex max-w-xl flex-col gap-6">
      <div>
        <BackLink />
        {plain ? null : <Title>{t("raise.title")}</Title>}
      </div>
      {children}
    </div>
  )
}

export const FormLoading = ({ frame: Around = Frame }: { frame?: (props: { children: React.ReactNode }) => React.ReactNode }) => (
  <Around>
    <Loading label={t("raise.loading")}>
      {["h-11", "h-11", "h-32"].map((height, i) => (
        <div key={i} className="flex flex-col gap-2">
          <Bone className="h-4 w-32" />
          <Bone className={`${height} w-full`} />
        </div>
      ))}
    </Loading>
  </Around>
)

/** A required value that is a record's internal id: no customer can type one. */
function wantsId(schema: JsonSchema, writable?: readonly string[]): boolean {
  const props = isRecord(schema.properties) ? schema.properties : {}
  const required = Array.isArray(schema.required) ? schema.required : []
  return Object.entries(props).some(([key, p]) => {
    if (!isRecord(p) || p.readOnly === true || (writable && !writable.includes(key))) return false
    return (p.format === "uuid" && required.includes(key)) || wantsId(p)
  })
}

/** Who to ask instead: the tenant's support contact, else the tenant. Never why. */
function ContactSupport() {
  const { me, config } = useSession()
  const contact = config.support_contact
  const href = contactHref(contact)
  const [before, after] = t("raise.unavailable.body", { contact: "\u0000" }).split("\u0000")
  return (
    <>
      {before}
      {href ? (
        <a className="text-nava-accent-text underline" href={href}>
          {contact}
        </a>
      ) : (
        contact || config.tenant_name || me.tenant_display_name || t("tenant.fallback")
      )}
      {after}
    </>
  )
}

const Unavailable = ({ back = <BackLink /> }: { back?: React.ReactNode }) => (
  <div className="flex flex-col gap-6">
    <div>{back}</div>
    <StateCard page title={t("raise.unavailable.title")} body={<ContactSupport />} />
  </div>
)

/** What a guest's form does differently: it has no list, and saving may first have to start the guest again. */
export interface GuestForm {
  frame: (props: { children: React.ReactNode }) => React.ReactNode
  /** Saves, then moves the flow on itself. `renewKey` is for a new guest; a rejection is "could not save". */
  create: (data: Values, key: () => string, renewKey: () => void) => Promise<unknown>
  /** The guest's session had ended: nothing was saved. */
  late: boolean
  back: React.ReactNode
}

/** Tells the page the form found nothing to ask. */
function Nothing({ onFound }: { onFound: () => void }) {
  React.useLayoutEffect(onFound, [onFound])
  return null
}

export function RaiseForm({ type, caps, guest }: { type: string; caps: Capabilities; guest?: GuestForm }) {
  const { api } = useServices()
  const { zone } = useSession()
  const key = useKey()
  const queryClient = useQueryClient()
  const detail = useTypeQueries([type])[0]!
  // One key per submission: kept across a retry, so it can't create two, and renewed when the person edits.
  const idempotency = React.useRef<string | null>(null)
  const inFlight = React.useRef(false)
  const [serverErrors, setServerErrors] = React.useState<Record<string, string>>({})
  const [refusal, setRefusal] = React.useState<string[]>()
  const [rejections, setRejections] = React.useState(0)
  const [failed, setFailed] = React.useState(false)
  const [nothing, setNothing] = React.useState(false)
  const foundNothing = React.useCallback(() => setNothing(true), [])
  const create = useMutation({
    mutationFn: async (data: Values): Promise<NavaRecord | undefined> => {
      const newKey = () => (idempotency.current ??= globalThis.crypto.randomUUID())
      if (!guest) return api.records.create(type, data, { idempotencyKey: newKey() })
      await guest.create(data, newKey, () => (idempotency.current = null))
      return undefined
    },
    onSettled: () => (inFlight.current = false),
    onSuccess: (record) => {
      if (!record) return
      void queryClient.invalidateQueries({ queryKey: ["tickets", ...key] })
      navigate(paths.ticket(type, record.id))
    },
    onError: (error) => {
      const fields = error instanceof NavaProblem && error.status === 422 ? (error.fields ?? []) : []
      const notWritable = error instanceof NavaProblem && error.code === "field_not_writable"
      setRefusal(notWritable ? fields.map((f) => schemaPointer(f.pointer)) : undefined)
      setServerErrors(notWritable ? {} : Object.fromEntries(fields.map((f) => [schemaPointer(f.pointer), t("form.invalid")])))
      const refused = notWritable || fields.length > 0
      setFailed(!refused)
      if (refused) {
        setRejections((n) => n + 1)
        idempotency.current = null // a refused body stored nothing against the key
      }
    },
  })

  const Around = guest?.frame ?? Frame
  // Focus goes to the button that tries again.
  const form = React.useRef<HTMLDivElement>(null)
  const retry = guest !== undefined && !create.isPending && (guest.late || failed)
  React.useEffect(() => {
    if (retry) form.current?.querySelector<HTMLButtonElement>("button[type=submit]")?.focus()
  }, [retry])

  if (detail.isError) return <Frame plain>{<LoadError onRetry={() => void detail.refetch()} />}</Frame>
  if (!detail.data) return <FormLoading frame={Around} />
  const { schema, categories, layout } = detail.data
  // Missing lists draw no field: a field is never drawn by default.
  const writable = caps.writable ?? []
  const readable = caps.readable ?? []
  if (nothing || hasUnsupportedRequired(schema, writable) || wantsId(schema, writable)) return <Unavailable {...(guest ? { back: guest.back } : {})} />
  return (
    <Around>
      {guest?.late && !create.isPending ? (
        <ErrorBox>{t("guest.late")}</ErrorBox>
      ) : failed && guest ? (
        <ErrorBox>{t("guest.saveFailed")}</ErrorBox>
      ) : failed ? (
        <p role="alert" className="rounded-lg border border-destructive bg-nava-danger-subtle p-4 text-sm text-destructive">
          {t("portal.raise.failed")}
        </p>
      ) : null}
      <div ref={form} className="contents">
      <SchemaForm
        // The workspace.* ids are asked for only with `groups`, which the support page never passes.
        t={(guest ? (id: Parameters<typeof t>[0], values?: Parameters<typeof t>[1]) => t(id === "portal.raise.submitting" ? "guest.saving" : id, values) : t) as FormTranslate}
        zone={zone}
        schema={schema}
        writable={writable}
        {...(categories ? { categories, readable } : {})}
        {...(layout ? { layout, readable } : {})}
        writableOnly
        summaryLinks
        lockWhileSubmitting
        busyIcon={<Spinner />}
        {...(guest ? { busyHint: t("guest.saving.wait") } : {})}
        fieldError={(kind, label) => (kind === "required" ? errorText(label) : t("form.invalid"))}
        renderNoFields={() => <Nothing onFound={foundNothing} />}
        offForm={
          <>
            {t("raise.unavailable.title")}. <ContactSupport />
          </>
        }
        submitting={create.isPending}
        serverErrors={serverErrors}
        {...(refusal ? { refusal } : {})}
        rejections={rejections}
        onEdit={() => {
          idempotency.current = null
          setServerErrors({})
          setRefusal(undefined)
          setFailed(false)
        }}
        onSubmit={(data) => {
          if (inFlight.current) return
          inFlight.current = true
          setFailed(false)
          create.mutate(data)
        }}
        {...(guest ? {} : { onCancel: () => navigate(paths.tickets()) })}
      />
      </div>
      {guest && create.isPending ? <p className="text-sm text-muted-foreground">{t("guest.saving.wait")}</p> : null}
    </Around>
  )
}
