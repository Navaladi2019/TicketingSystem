import { useQuery } from "@tanstack/react-query"
import { fieldKind, formSchemaOf, isRecord, parseCategories, parseLayout, type Categories, type JsonSchema, type Layout } from "@nava/forms-core"

import { useApi } from "~/api/context"
import { useCapabilities, useMe } from "~/hooks/useMe"

/** The entity types the caller may raise: those whose capabilities include `create`. */
export function useRaisableTypes() {
  const me = useMe()
  const { types, isPending, error, refetch } = useCapabilities(me.data?.tenant_id)
  return { isPending: me.isPending || isPending, error, refetch, types: types.filter((t) => t.caps?.ops.includes("create")) }
}

/** What a form is drawn from: `form_schema ?? schema` (labels and rules), the plain `schema` (the lock), and the categories. */
export interface TypeForm {
  schema: JsonSchema
  base: JsonSchema
  categories: Categories | undefined
  /** ADR-014 `layout`; null is the default rendering. */
  layout: Layout | null
}

/** The published form of a type (ADR-015 D11). A type without categories has `schema === base`. */
export function useTypeForm(type: string, enabled = true) {
  const api = useApi()
  const me = useMe()
  return useQuery({
    queryKey: ["entity-type", me.data?.tenant_id, type],
    enabled: enabled && me.data !== undefined,
    staleTime: 60_000,
    queryFn: async (): Promise<TypeForm> => {
      const v = await api.entityTypes.get(type)
      const base = (isRecord(v.schema) ? v.schema : {}) as JsonSchema
      return { schema: formSchemaOf(v), base, categories: parseCategories(v.categories), layout: parseLayout(v.layout) }
    },
  })
}

/** The published schema of a type (the form, and the labels of the request view): `form_schema ?? schema`. */
export function useTypeSchema(type: string, enabled = true) {
  const q = useTypeForm(type, enabled)
  return { ...q, data: q.data?.schema } as Omit<typeof q, "data"> & { data: JsonSchema | undefined }
}

/** The first text property present in the data: the request's one-line summary. Only keys the response carries. */
export function summaryOf(schema: JsonSchema | undefined, data: Record<string, unknown>): string {
  const props = isRecord(schema?.properties) ? schema.properties : {}
  for (const [key, p] of Object.entries(props)) {
    const v = data[key]
    if (typeof v === "string" && v !== "" && isRecord(p) && ["text", "textarea"].includes(fieldKind(p))) return v
  }
  return ""
}

/** Refetch on focus and every 30 s (the request view and the list). */
export const LIVE = { staleTime: 0, refetchOnWindowFocus: true, refetchInterval: 30_000 } as const
