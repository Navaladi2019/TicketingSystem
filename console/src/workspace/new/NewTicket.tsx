// New ticket (S48): raise a ticket from the workspace. It reuses the portal's raise form (shared/raise): the fields
// capabilities list as writable, one Idempotency-Key per submission. The requester is not sent (the API sets it to
// the signed-in user), and a writable assignment group is chosen among the caller's own groups. On success the new
// ticket opens; on cancel the queue returns with the view it had.
import { Link, useNavigate } from "@tanstack/react-router"

import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { useRaisableTypes } from "~/shared/raise/data"
import { RaiseSubmission } from "~/shared/raise/RaiseSubmission"
import { ApiErrorState, ForbiddenState, Spinner } from "~/states/states"
import type { QueueSearch } from "../queue/Queue"

export interface NewSearch extends QueueSearch {
  /** The type to raise; absent asks first when there is more than one. */
  create?: string
}

export function NewTicket({ search }: { search: NewSearch }) {
  const t = useT()
  const navigate = useNavigate()
  const { types, isPending, error, refetch } = useRaisableTypes()
  const { create, ...queue } = search
  const back = () => void navigate({ to: "/workspace", search: queue })
  if (isPending) return <Spinner />
  if (error) return <ApiErrorState error={error} onRetry={refetch} onSignIn={() => void signIn("/workspace")} />
  if (types.length === 0) return <ForbiddenState />
  const type = create ?? (types.length === 1 ? types[0]!.key : undefined)
  if (!type) {
    return (
      <section className="flex max-w-xl flex-col gap-4" data-testid="new-picker">
        <Link to="/workspace" search={queue} className="text-sm underline">
          {t("workspace.new.back")}
        </Link>
        <h1 className="text-xl font-semibold">{t("workspace.new.pick")}</h1>
        <ul className="flex flex-col gap-2">
          {types.map((x) => (
            <li key={x.key}>
              <Link to="/workspace/new" search={{ ...queue, create: x.key }} className="block rounded-lg border p-4 font-medium hover:bg-accent">
                {x.name}
              </Link>
            </li>
          ))}
        </ul>
      </section>
    )
  }
  return (
    <RaiseSubmission
      type={type}
      signInPath="/workspace"
      ownGroups
      onCreated={(record) => void navigate({ to: "/workspace/tickets/$type/$id", params: { type, id: record.id } })}
      onCancel={back}
      header={(name) => (
        <>
          <Link to="/workspace" search={queue} className="text-sm underline">
            {t("workspace.new.back")}
          </Link>
          <h1 className="text-xl font-semibold">{t("workspace.new.title", { type: name })}</h1>
        </>
      )}
    />
  )
}
