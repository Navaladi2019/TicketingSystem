import * as React from "react"
import { useNavigate } from "@tanstack/react-router"
import { useQueryClient } from "@tanstack/react-query"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { useT } from "~/i18n/i18n"
import { DefinitionEditor } from "./DefinitionEditor"
import { inputClass } from "./common"
import { KEY_RE, PREFIX_RE, startingDefinition } from "./model"

export function NewType() {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [key, setKey] = React.useState("")
  const [name, setName] = React.useState("")
  const [prefix, setPrefix] = React.useState("")
  const [started, setStarted] = React.useState(false)
  const [initial] = React.useState(startingDefinition)
  const keyBad = key !== "" && !KEY_RE.test(key)
  const nameBad = name !== "" && name.length > 120
  const prefixBad = prefix !== "" && !PREFIX_RE.test(prefix)
  const ok = KEY_RE.test(key) && name.length >= 1 && name.length <= 120 && PREFIX_RE.test(prefix)
  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("admin.new.title")}</h1>
      <div className="grid gap-3 md:grid-cols-3">
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.new.key")}
            <input className={inputClass} readOnly={started} aria-invalid={keyBad} value={key} onChange={(e) => setKey(e.target.value)} />
          </label>
          <span className="text-destructive">{keyBad ? t("admin.new.keyPattern") : ""}</span>
        </div>
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.new.name")}
            <input className={inputClass} readOnly={started} aria-invalid={nameBad} value={name} onChange={(e) => setName(e.target.value)} />
          </label>
          <span className="text-destructive">{nameBad ? t("admin.new.nameLength") : ""}</span>
        </div>
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.new.prefix")}
            <input className={inputClass} readOnly={started} aria-invalid={prefixBad} value={prefix} onChange={(e) => setPrefix(e.target.value)} />
          </label>
          <span className="text-destructive">{prefixBad ? t("admin.new.prefixPattern") : ""}</span>
        </div>
      </div>
      {started ? (
        <DefinitionEditor
          initial={initial}
          base={null}
          submitLabel={t("admin.new.publish")}
          onSubmit={async (def, idempotencyKey) => {
            await api.entityTypes.create({ key, name, number_prefix: prefix, definition: def }, { idempotencyKey })
            await qc.invalidateQueries({ queryKey: ["admin"] })
            await navigate({ to: "/admin/types/$key", params: { key } })
          }}
        />
      ) : (
        <Button className="self-start" disabled={!ok} onClick={() => setStarted(true)}>
          {t("admin.new.continue")}
        </Button>
      )}
    </div>
  )
}
