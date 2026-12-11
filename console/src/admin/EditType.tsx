import * as React from "react"
import { useNavigate } from "@tanstack/react-router"
import { useQueryClient } from "@tanstack/react-query"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { ApiErrorState, Spinner } from "~/states/states"
import { DefinitionEditor } from "./DefinitionEditor"
import { useType } from "./common"
import { definitionOf } from "./model"

export function EditType({ typeKey }: { typeKey: string }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const q = useType(typeKey)
  const [loads, setLoads] = React.useState(0)
  if (q.isPending) return <Spinner />
  if (q.error && !q.data) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  if (!q.data) return <Spinner />
  const v = q.data
  const base = definitionOf(v)
  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("admin.edit.title", { name: v.name })}</h1>
      <DefinitionEditor
        key={`${v.version}-${loads}`}
        initial={base}
        base={base}
        submitLabel={t("admin.edit.publish")}
        onReload={() => void q.refetch().then(() => setLoads((n) => n + 1))}
        onSubmit={async (def, idempotencyKey) => {
          await api.entityTypes.publish(typeKey, { definition: def }, { version: v.version, idempotencyKey })
          await qc.invalidateQueries({ queryKey: ["admin"] })
          await navigate({ to: "/admin/types/$key", params: { key: typeKey } })
        }}
      />
    </div>
  )
}
