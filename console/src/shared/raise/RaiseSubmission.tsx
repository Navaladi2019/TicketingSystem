// One raise form, shared by the portal (Raise a request) and the workspace (New ticket): the schema form of a type
// with its loading, error and unsupported states, and one Idempotency-Key per submission (kept across retries,
// renewed when the person edits). Where to go afterwards is the caller's: `onCreated` and `onCancel`.
import * as React from "react"
import { useMutation } from "@tanstack/react-query"
import { schemaPointer } from "@nava/forms-core"
import { NavaProblem, type components } from "@nava/sdk"
import { FileQuestionIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useMe } from "~/hooks/useMe"
import { useT } from "~/i18n/i18n"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { useRaisableTypes, useTypeForm } from "./data"
import { hasUnsupportedRequired, SchemaForm, type Values } from "./SchemaForm"

export interface RaiseSubmissionProps {
  type: string
  onCreated: (record: components["schemas"]["Record"]) => void
  onCancel: () => void
  /** Where sign-in returns to after an expired session. */
  signInPath: string
  /** Rendered above the form once the type is known (back link, heading). */
  header: (typeName: string) => React.ReactNode
  /** Offer the caller's own groups for a writable assignment group (the workspace). The portal leaves it off. */
  ownGroups?: boolean
}

export function RaiseSubmission({ type, onCreated, onCancel, signInPath, header, ownGroups = false }: RaiseSubmissionProps) {
  const t = useT()
  const api = useApi()
  const me = useMe()
  const raisable = useRaisableTypes()
  const form = useTypeForm(type)
  const schema = { ...form, data: form.data?.schema }
  const key = React.useRef<string | null>(null)
  const inFlight = React.useRef(false) // a second click in the same tick must not send a second request
  const [serverErrors, setServerErrors] = React.useState<Record<string, string>>({})
  const [refusal, setRefusal] = React.useState<string[] | undefined>()
  const [rejections, setRejections] = React.useState(0)
  const [failed, setFailed] = React.useState(false)
  const groups = React.useMemo(() => (ownGroups ? (me.data?.group_paths ?? []) : undefined), [ownGroups, me.data?.group_paths])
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
      onCreated(record)
    },
    onError: (error) => {
      if (error instanceof NavaProblem && error.status === 422 && error.code === "field_not_writable") {
        // ADR-010-E5 E5-3a: the code picks the copy (the server's rule is "mask"); SchemaForm marks only fields it shows.
        setRefusal((error.fields ?? []).map((f) => schemaPointer(f.pointer)))
        setRejections((n) => n + 1)
        setServerErrors({})
        setFailed(false)
        key.current = null
      } else if (error instanceof NavaProblem && error.status === 422 && error.fields?.length) {
        setRefusal(undefined)
        setRejections((n) => n + 1)
        setServerErrors(Object.fromEntries(error.fields.map((f) => [schemaPointer(f.pointer), t("form.invalid")])))
        setFailed(false)
        key.current = null // a refused body stored nothing against the key
      } else {
        setRefusal(undefined)
        setServerErrors({})
        setFailed(true)
      }
    },
  })
  if (raisable.isPending || (schema.isPending && !schema.isError) || (ownGroups && me.isPending)) return <Spinner />
  if (raisable.error) return <ApiErrorState error={raisable.error} onRetry={raisable.refetch} onSignIn={() => void signIn(signInPath)} />
  if (isBlocking(schema.error, schema.data !== undefined)) return <ApiErrorState error={schema.error} onRetry={() => void schema.refetch()} onSignIn={() => void signIn(signInPath)} />
  if (!schema.data) return <Spinner />
  const found = raisable.types.find((x) => x.key === type)
  if (!found) return <StatePanel testId="raise-no-type" icon={<FileQuestionIcon className="size-10" />} title={t("portal.raise.noSuchType")} body={t("state.notFound.body")} />
  const writable = found.caps?.writable
  if (hasUnsupportedRequired(schema.data, writable, groups)) {
    return <StatePanel testId="raise-unsupported" icon={<FileQuestionIcon className="size-10" />} title={t("portal.raise.formTitle", { type: found.name })} body={t("portal.raise.unsupported")} alert />
  }
  return (
    <section className="flex flex-col gap-4" data-testid="raise-form">
      {header(found.name)}
      {failed ? (
        <p role="alert" className="max-w-xl rounded-lg border border-destructive p-3 text-destructive">
          {t("portal.raise.failed")}
        </p>
      ) : null}
      <SchemaForm
        schema={schema.data}
        {...(writable ? { writable } : {})}
        // Missing capabilities draw no fields (fails closed): a masked field is never drawn by default.
        {...(form.data?.categories ? { categories: form.data.categories, readable: found.caps?.readable ?? [] } : {})}
        {...(groups ? { groups } : {})}
        // The portal draws the layout's portal fields and steps; the workspace form is unchanged.
        {...(!ownGroups && form.data?.layout ? { layout: form.data.layout, readable: found.caps?.readable ?? [] } : {})}
        submitting={create.isPending}
        serverErrors={serverErrors}
        {...(refusal ? { refusal } : {})}
        rejections={rejections}
        onEdit={() => {
          key.current = null
          setServerErrors({})
          setRefusal(undefined)
          setFailed(false)
        }}
        onSubmit={(data) => {
          if (inFlight.current) return
          inFlight.current = true
          create.mutate(data)
        }}
        onCancel={onCancel}
      />
    </section>
  )
}
