// Wire shapes of ADR-014 (form layout in the entity definition), as accepted on 2026-12-09.
// L1: `definition.layout` is `{format: 1, pinned: [prop], sections: [{key, title, fields: [prop]}], portal: {fields: [prop], steps: [section key]}}`.
// A `prop` is a top-level property name. L5: `POST …/layout:draft` returns `{ai_run_id, layout, changes[], problems[]}`.

export interface LayoutSection {
  key: string
  title: string
  fields: string[]
}

export interface Layout {
  format: 1
  /** At most 6 (L2). */
  pinned: string[]
  sections: LayoutSection[]
  portal: { fields: string[]; steps: string[] }
}

export type FieldType = "text" | "date" | "number" | "select" | "object" | "documents"

/** A top-level property of the entity type's schema, as the Layout tab needs it. */
export interface FieldDef {
  key: string
  title: string
  type: FieldType
  required: boolean
  /** The property has a default, so L2 does not force it into the portal. */
  default?: boolean
  /** True when a field mask hides the field from the caller: it keeps its lock in the palette and is dropped from previews (L4). */
  masked?: boolean
  /** Mapped to a fixed column (`state`, `requester_id`): exempt from the "required fields are in the portal" check (L2). */
  fixed?: boolean
}

/** `GET /entity-types/{key}`: the parts the Layout tab shows. `layout` is null for a type with no layout (default rendering). */
export interface LayoutType {
  key: string
  title: string
  version: number
  fields: FieldDef[]
  layout: Layout | null
  /** The compatibility class of publishing the layout. ADR-014 L3 makes a layout-only publish always `compatible`; `needs_backfill` is the spec 8.3 state, kept so the screen handles it. */
  compat: "compatible" | "needs_backfill"
}

/** L2 error: `422 invalid_layout` with a JSON pointer. */
export interface LayoutProblem {
  pointer: string
  message: string
}

/** L5 response of `POST …/layout:draft`. */
export interface LayoutDraft {
  ai_run_id: string
  layout: Layout
  changes: string[]
  problems: LayoutProblem[]
}

export interface PublishResult {
  version: number
  compat: "compatible" | "needs_backfill"
}

export type LayoutErrorCode = "ai_disabled" | "ai_output_invalid" | "invalid_layout" | "stale"
