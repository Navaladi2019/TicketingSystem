import * as React from "react"
import { Link, useNavigate } from "@tanstack/react-router"
import { useMutation } from "@tanstack/react-query"
import { schemaPointer } from "@nava/forms-core"
import { NavaProblem } from "@nava/sdk"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { isBlocking } from "~/states/blocking"
import { useT } from "~/i18n/i18n"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { FileQuestionIcon } from "lucide-react"
import { useRaisableTypes, useTypeSchema } from "./data"
import { hasUnsupportedRequired, SchemaForm, type Values } from "./SchemaForm"

/** The type picker: the entity types the caller holds `create` on. */
export function RaisePicker() {
  const t = useT()
  const { types, isPending, error, refetch } = useRaisableTypes()
  if (isPending) return <Spinner />
  if (error) return <ApiErrorState error={error} onRetry={refetch} onSignIn={() => void signIn("/portal")} />
  return (
    <section className="flex max-w-xl flex-col gap-4" data-testid="raise-picker">
      <h1 className="text-xl font-semibold">{t("portal.raise.pick")}</h1>
      <ul className="flex flex-col gap-2">
        {types.map((x) => (
          <li key={x.key}>
            <Link to="/portal/raise/$type" params={{ type: x.key }} className="block rounded-lg border p-4 font-medium hover:bg-accent">
              {x.name}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The form of one type. One Idempotency-Key per submission: kept across retries, renewed when the user edits. */
export function RaiseForm({ type }: { type: string }) {
  const t = useT()
  const api = useApi()
  const navigate = useNavigate()
  const raisable = useRaisableTypes()
  const schema = useTypeSchema(type)
  const key = React.useRef<string | null>(null)
  const inFlight = React.useRef(false) // a second click in the same tick must not send a second request
  const [serverErrors, setServerErrors] = React.useState<Record<string, string>>({})
  const [failed, setFailed] = React.useState(false)
  const create = useMutation({
    mutationFn: async (data: Values) => {
      key.current ??= globalThis.crypto.randomUUID()
      try {
        return await api.records.create(type, data, { idempotencyKey: key.current })
      } finally {
        inFlight.current = false
      }
    },
    onSuccess: (record) => {
      key.current = null
      void navigate({ to: "/portal/requests/$type/$id", params: { type, id: record.id } })
    },
    onError: (error) => {
      if (error instanceof NavaProblem && error.status === 422 && error.fields?.length) {
        setServerErrors(Object.fromEntries(error.fields.map((f) => [schemaPointer(f.pointer), t("form.invalid")])))
        setFailed(false)
        key.current = null // a refused body stored nothing against the key
      } else {
        setServerErrors({})
        setFailed(true)
      }
    },
  })
  if (raisable.isPending || (schema.isPending && !schema.isError)) return <Spinner />
  if (raisable.error) return <ApiErrorState error={raisable.error} onRetry={raisable.refetch} onSignIn={() => void signIn("/portal")} />
  if (isBlocking(schema.error, schema.data !== undefined)) return <ApiErrorState error={schema.error} onRetry={() => void schema.refetch()} onSignIn={() => void signIn("/portal")} />
  if (!schema.data) return <Spinner />
  const me = raisable.types.find((x) => x.key === type)
  if (!me) return <StatePanel testId="raise-no-type" icon={<FileQuestionIcon className="size-10" />} title={t("portal.raise.noSuchType")} body={t("state.notFound.body")} />
  const writable = me.caps?.writable
  if (hasUnsupportedRequired(schema.data, writable)) {
    return <StatePanel testId="raise-unsupported" icon={<FileQuestionIcon className="size-10" />} title={t("portal.raise.formTitle", { type: me.name })} body={t("portal.raise.unsupported")} alert />
  }
  return (
    <section className="flex flex-col gap-4" data-testid="raise-form">
      <Link to="/portal/raise" className="text-sm underline">
        {t("portal.raise.back")}
      </Link>
      <h1 className="text-xl font-semibold">{t("portal.raise.formTitle", { type: me.name })}</h1>
      {failed ? (
        <p role="alert" className="max-w-xl rounded-lg border border-destructive p-3 text-destructive">
          {t("portal.raise.failed")}
        </p>
      ) : null}
      <SchemaForm
        schema={schema.data}
        {...(writable ? { writable } : {})}
        submitting={create.isPending}
        serverErrors={serverErrors}
        onEdit={() => {
          key.current = null
          setServerErrors({})
          setFailed(false)
        }}
        onSubmit={(data) => {
          if (inFlight.current) return
          inFlight.current = true
          create.mutate(data)
        }}
        onCancel={() => void navigate({ to: "/portal" })}
      />
    </section>
  )
}
