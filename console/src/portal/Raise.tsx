import { Link, useNavigate } from "@tanstack/react-router"

import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { ApiErrorState, Spinner } from "~/states/states"
import { useRaisableTypes } from "~/shared/raise/data"
import { RaiseSubmission } from "~/shared/raise/RaiseSubmission"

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

/** The form of one type (the shared raise form), then the request view. */
export function RaiseForm({ type }: { type: string }) {
  const t = useT()
  const navigate = useNavigate()
  return (
    <RaiseSubmission
      type={type}
      signInPath="/portal"
      onCreated={(record) => void navigate({ to: "/portal/requests/$type/$id", params: { type, id: record.id } })}
      onCancel={() => void navigate({ to: "/portal" })}
      header={(name) => (
        <>
          <Link to="/portal/raise" className="text-sm underline">
            {t("portal.raise.back")}
          </Link>
          <h1 className="text-xl font-semibold">{t("portal.raise.formTitle", { type: name })}</h1>
        </>
      )}
    />
  )
}
