import type * as React from "react"
import { fieldKind, isRecord, optionsOf, type JsonSchema } from "@nava/forms-core"

import { labelOfProperty } from "./SchemaForm"

export interface ValueTextProps {
  schema: JsonSchema | undefined
  value: unknown
  yes: string
  no: string
  dateTime: (value: string) => React.ReactNode
}

/** A value as text. Only keys the response carries reach here: a masked field is absent, never a placeholder. */
export function ValueText({ schema, value, yes, no, dateTime }: ValueTextProps) {
  if (typeof value === "boolean") return <>{value ? yes : no}</>
  if (typeof value === "string" && schema && fieldKind(schema) === "date-time") return <>{dateTime(value)}</>
  if (schema) {
    const opt = optionsOf(schema)?.find((o) => o.value === value)
    if (opt) return <>{opt.label}</>
  }
  if (isRecord(value)) {
    const props = isRecord(schema?.properties) ? schema.properties : {}
    return (
      <dl className="ml-3 flex flex-col gap-1">
        {Object.entries(value).map(([k, v]) => (
          <div key={k}>
            <dt className="text-sm text-muted-foreground">{labelOfProperty(k, (props[k] as JsonSchema | undefined) ?? {})}</dt>
            <dd>
              <ValueText schema={isRecord(props[k]) ? props[k] : undefined} value={v} yes={yes} no={no} dateTime={dateTime} />
            </dd>
          </div>
        ))}
      </dl>
    )
  }
  return <>{typeof value === "string" || typeof value === "number" ? String(value) : JSON.stringify(value)}</>
}
