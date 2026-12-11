// The v2 public contract (ADR-007-A2 A2-3, A2-10; plan C6): element names, attributes, events with their `detail` shapes, and `::part()` names.
// Names are stable surfaces: renaming or removing one is a major version. `test/v2-contract.test.ts` checks the README tables against this file.

export const ELEMENTS = {
  "nava-my-requests": { attributes: ["entity", "href-template", "base-url"] },
  "nava-raise": { attributes: ["entity", "base-url"] },
  "nava-request": { attributes: ["entity", "record-id", "base-url"] },
} as const;

/** `detail` carries ids and the new state only: never a token, a payload or a field value. */
export interface NavaCreatedDetail { entity: string; record_id: string }
export interface NavaOpenDetail { entity: string; record_id: string }
export interface NavaCommentedDetail { entity: string; record_id: string; comment_id: string }
export interface NavaTransitionedDetail { entity: string; record_id: string; state: string }

export const EVENTS = {
  "nava-created": { cancelable: false, detail: ["entity", "record_id"] },
  "nava-open": { cancelable: true, detail: ["entity", "record_id"] },
  "nava-commented": { cancelable: false, detail: ["entity", "record_id", "comment_id"] },
  "nava-transitioned": { cancelable: false, detail: ["entity", "record_id", "state"] },
  "nava-error": { cancelable: false, detail: ["NavaProblem (v1)"] },
} as const;
export type EventName = keyof typeof EVENTS;

/** The full `::part()` list (ADR-007-A2 § Elements). States are part names because `::part()` cannot see attributes or descendants. */
export const PARTS = [
  "header", "title",
  "list", "row", "row-title", "row-meta",
  "status", "status-open", "status-closed",
  "empty", "skeleton", "banner", "error-summary",
  "field", "label", "hint", "input", "invalid", "field-error",
  "button", "primary", "secondary", "ghost", "danger",
  "timeline", "entry", "comment", "change", "entry-author", "entry-time",
  "composer", "details", "details-row", "actions",
] as const;
export type PartName = (typeof PARTS)[number];

/** Part names the v1 form renderer uses, mapped to v2 names (null: no part). `fieldset` is the object field's wrapper. */
export const FORM_PARTS = { control: "input", object: "field", form: null, json: null, invalid: "invalid" } as const;
