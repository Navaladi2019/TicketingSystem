import * as React from "react"
import { useNavigate } from "@tanstack/react-router"
import { useQueryClient } from "@tanstack/react-query"
import type { EntityTypeVersion } from "@nava/sdk"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { ApiErrorState, Spinner } from "~/states/states"
import { DefinitionEditor } from "./DefinitionEditor"
import { useType } from "./common"
import { definitionOf } from "./model"

export function EditType({ typeKey }: { typeKey: string }) {
  const t = useT()
  const q = useType(typeKey)
  const [loads, setLoads] = React.useState(0)
  if (q.isPending) return <Spinner />
  if (q.error && !q.data) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  if (!q.data) return <Spinner />
  // The editor keeps the version it mounted with (the If-Match one); a background refetch never replaces it.
  return <Mounted key={loads} typeKey={typeKey} latest={q.data} onReload={() => void q.refetch().then((r) => (r.isError ? undefined : setLoads((n) => n + 1)))} />
}

function Mounted({ typeKey, latest, onReload }: { typeKey: string; latest: EntityTypeVersion; onReload: () => void }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [v] = React.useState(latest)
  const [base] = React.useState(() => definitionOf(latest))
  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("admin.edit.title", { name: v.name })}</h1>
      <DefinitionEditor
        initial={base}
        base={base}
        submitLabel={t("admin.edit.publish")}
        onReload={onReload}
        onSubmit={async (def, idempotencyKey) => {
          await api.entityTypes.publish(typeKey, { definition: def }, { version: v.version, idempotencyKey })
          await qc.invalidateQueries({ queryKey: ["admin"] })
          await navigate({ to: "/admin/types/$key", params: { key: typeKey } })
        }}
      />
    </div>
  )
}
