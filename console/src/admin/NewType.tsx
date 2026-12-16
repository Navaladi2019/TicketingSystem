import * as React from "react"
import { useNavigate } from "@tanstack/react-router"
import { useQueryClient } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { useT } from "~/i18n/i18n"
import { DefinitionEditor } from "./DefinitionEditor"
import { errorLine, inputClass } from "./common"
import { KEY_RE, PREFIX_RE, startingDefinition } from "./model"

type Input = "key" | "name" | "prefix"

/** `/new` is the create page, so a type with this key could never be opened. Field keys may still be `new`. */
const RESERVED_KEY = "new"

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
  // A refused create: the alert above the form, and the text under the input the server named (it goes when that input changes).
  const [refusal, setRefusal] = React.useState<{ message: string; reference: string | undefined } | null>(null)
  const [taken, setTaken] = React.useState<Partial<Record<Input, string>>>({})
  const alertRef = React.useRef<HTMLDivElement>(null)
  React.useEffect(() => {
    if (refusal) alertRef.current?.focus()
  }, [refusal])

  const reserved = key === RESERVED_KEY
  const keyBad = key !== "" && !KEY_RE.test(key)
  const nameBad = name !== "" && name.length > 120
  const prefixBad = prefix !== "" && !PREFIX_RE.test(prefix)
  const ok = KEY_RE.test(key) && !reserved && name.length >= 1 && name.length <= 120 && PREFIX_RE.test(prefix)
  const keyText = reserved ? t("admin.new.keyReserved") : keyBad ? t("admin.new.keyPattern") : (taken.key ?? "")
  const nameText = nameBad ? t("admin.new.nameLength") : (taken.name ?? "")
  const prefixText = prefixBad ? t("admin.new.prefixPattern") : (taken.prefix ?? "")
  const edit = (which: Input, set: (v: string) => void) => (e: React.ChangeEvent<HTMLInputElement>) => {
    set(e.target.value)
    setTaken((o) => {
      if (o[which] === undefined) return o
      const { [which]: _gone, ...rest } = o
      return rest
    })
  }

  /** Shows a refused create on the type's own inputs; `false` leaves it to the field editor. */
  function refused(e: unknown): boolean {
    if (!(e instanceof NavaProblem) || e.status < 400 || e.status >= 500 || e.status === 412) return false
    const next: Partial<Record<Input, string>> = {}
    if (e.code === "entity_type_exists") next.key = t("admin.new.keyTaken", { key })
    if (e.code === "number_prefix_taken") next.prefix = t("admin.new.prefixTaken", { prefix })
    // Only the type's own members: a field that is called `name` keeps its own errors.
    for (const f of e.fields ?? []) {
      const own = /^\/(key|name|number_prefix)$/.exec(f.pointer)
      if (own) next[own[1] === "number_prefix" ? "prefix" : (own[1] as Input)] ??= errorLine(f)
    }
    if (Object.keys(next).length === 0 && e.code !== "entity_type_exists" && e.code !== "number_prefix_taken") return false
    setTaken(next)
    setRefusal({ message: e.detail || e.title, reference: e.instance })
    return true
  }

  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("admin.new.title")}</h1>
      {refusal ? (
        <div ref={alertRef} tabIndex={-1} role="alert" data-testid="create-refused" className="flex flex-col gap-1 rounded-md border border-destructive/40 p-3 text-sm text-destructive">
          <p>{refusal.message}</p>
          {refusal.reference ? <p className="font-mono text-xs">{t("admin.new.reference", { id: refusal.reference })}</p> : null}
        </div>
      ) : null}
      <div className="grid gap-3 md:grid-cols-3">
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.new.name")}
            <input className={inputClass} aria-invalid={nameBad || taken.name !== undefined} aria-describedby="new-name-error" value={name} onChange={edit("name", setName)} />
          </label>
          <span id="new-name-error" className="text-destructive">{nameText}</span>
        </div>
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.new.key")}
            <input className={inputClass} aria-invalid={keyBad || reserved || taken.key !== undefined} aria-describedby="new-key-error" value={key} onChange={edit("key", setKey)} />
          </label>
          <span id="new-key-error" className="text-destructive">{keyText}</span>
        </div>
        <div className="flex flex-col gap-1 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.new.prefix")}
            <input className={inputClass} aria-invalid={prefixBad || taken.prefix !== undefined} aria-describedby="new-prefix-error" value={prefix} onChange={edit("prefix", setPrefix)} />
          </label>
          <span id="new-prefix-error" className="text-destructive">{prefixText}</span>
        </div>
      </div>
      {started ? (
        <DefinitionEditor
          initial={initial}
          base={null}
          submitLabel={t("admin.new.publish")}
          disabled={!ok}
          renewOn={`${key}\u0000${name}\u0000${prefix}`}
          onRefused={refused}
          onSubmit={async (def, idempotencyKey) => {
            setRefusal(null)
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
