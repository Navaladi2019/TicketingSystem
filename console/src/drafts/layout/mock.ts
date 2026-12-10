// The mock LayoutClient: in-memory fixtures, nothing stored in the browser (ADR-013 D3, D5).
// Publishing runs the ADR-014 L2 checks and answers 422 invalid_layout with a pointer, as the server will.
// Replaced by the real client (S55 TICK-1428); delete this file then.
import { LayoutApiError, type LayoutClient } from "./client"
import { validate } from "./model"
import type { FieldDef, Layout, LayoutType } from "./types"

export const FIELDS: FieldDef[] = [
  { key: "state", title: "State", type: "select", required: true, fixed: true },
  { key: "visa_category", title: "Visa category", type: "select", required: true },
  { key: "full_name", title: "Full name", type: "text", required: true },
  { key: "dob", title: "Date of birth", type: "date", required: true },
  { key: "nationality", title: "Nationality", type: "select", required: true },
  { key: "passport_number", title: "Passport number", type: "text", required: false, masked: true },
  { key: "passport_expiry", title: "Passport expiry", type: "date", required: false },
  { key: "expected_stay", title: "Expected stay", type: "number", required: false },
  { key: "permanent_address", title: "Permanent address", type: "object", required: false },
  { key: "temporary_address", title: "Temporary address", type: "object", required: false },
  { key: "guardian", title: "Guardian", type: "object", required: false },
  { key: "attachments", title: "Attachments", type: "documents", required: false },
  { key: "internal_notes", title: "Internal notes", type: "text", required: false },
]

/** The type's layout at v4: nothing unplaced, 5 of 6 pinned, three portal steps. */
export const LAYOUT_V4: Layout = {
  format: 1,
  pinned: ["state", "visa_category", "nationality", "expected_stay", "passport_expiry"],
  sections: [
    { key: "identity", title: "Identity & DOB", fields: ["full_name", "dob", "passport_number"] },
    { key: "addresses", title: "Addresses", fields: ["permanent_address", "temporary_address", "guardian"] },
    { key: "documents", title: "Document attachments", fields: ["attachments"] },
    { key: "internal", title: "Internal", fields: ["internal_notes"] },
  ],
  portal: { fields: ["visa_category", "nationality", "full_name", "dob", "permanent_address", "temporary_address", "guardian", "attachments"], steps: ["identity", "addresses", "documents"] },
}

/** What the AI proposes for "Organise…": a shorter pinned bar and a regrouped body. Every field placed once (L5). */
export const PROPOSAL: Layout = {
  format: 1,
  pinned: ["visa_category", "nationality", "expected_stay"],
  sections: [
    { key: "applicant", title: "Applicant", fields: ["full_name", "dob", "passport_number", "passport_expiry"] },
    { key: "contact", title: "Contact and family", fields: ["permanent_address", "temporary_address", "guardian"] },
    { key: "supporting", title: "Supporting documents", fields: ["attachments", "internal_notes", "state"] },
  ],
  portal: { fields: ["visa_category", "nationality", "full_name", "dob", "permanent_address", "temporary_address", "guardian", "attachments"], steps: ["applicant", "contact", "supporting"] },
}
export const PROPOSAL_CHANGES = ["Pins 3 fields instead of 5", "Groups the fields into 3 sections, each a portal step", "Moves internal_notes and state to the last section, out of the portal"]

export interface MockLayoutOptions {
  /** The type's current layout (default LAYOUT_V4). null: no layout, every field is unplaced. */
  layout?: Layout | null
  /** The compatibility class (default compatible). */
  compat?: LayoutType["compat"]
  /** Milliseconds to wait before each answer (default 0). */
  delayMs?: number
  /** `draft()` fails: ai_disabled (409) or ai_output_invalid (422). The prompt word "invalid" also gives the latter. */
  ai?: "on" | "off" | "invalid"
  /** `publish()` fails with 422 invalid_layout for this pointer (the server found what the client did not). */
  rejectPublish?: boolean
}

export function createMockLayoutClient(opts: MockLayoutOptions = {}): LayoutClient {
  const wait = () => (opts.delayMs ? new Promise((r) => setTimeout(r, opts.delayMs)) : Promise.resolve())
  let version = 4
  let runs = 0
  return {
    async load() {
      await wait()
      return { key: "visa_application", title: "Visa application", version, fields: structuredClone(FIELDS), layout: structuredClone(opts.layout === undefined ? LAYOUT_V4 : opts.layout), compat: opts.compat ?? "compatible" }
    },
    async draft(prompt) {
      await wait()
      if (opts.ai === "off") throw new LayoutApiError(409, "ai_disabled")
      if (opts.ai === "invalid" || /invalid/i.test(prompt)) throw new LayoutApiError(422, "ai_output_invalid")
      return { ai_run_id: `da:${String(++runs).padStart(4, "0")}`, layout: structuredClone(PROPOSAL), changes: [...PROPOSAL_CHANGES], problems: [] }
    },
    async publish(layout) {
      await wait()
      if (opts.rejectPublish) throw new LayoutApiError(422, "invalid_layout", [{ pointer: "/sections/0/title", message: "title must be 1 to 80 characters" }])
      const problems = validate(layout, FIELDS)
      if (problems.length) throw new LayoutApiError(422, "invalid_layout", problems)
      version += 1
      return { version, compat: opts.compat ?? "compatible" }
    },
  }
}
