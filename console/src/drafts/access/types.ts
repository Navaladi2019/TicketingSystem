// Wire shapes of ADR-012-A1 (AI-drafted access, two-person approval, ACL dry run), as accepted on 2026-12-09.
// Field names follow the ADR text exactly: A1-8 (change request), A1-9 (`:evaluate`), A1-11 (`:draft`, `GET /groups`).
// The access document itself is the ADR-010 document; the draft models only the parts the screen shows.

export type AccessOp = "read" | "write" | "internal" | "transition"
export type CmpOp = "eq" | "neq" | "gt" | "gte" | "lt" | "lte"

/** A condition: `member_of` group ids, a comparison on a field, or all of several. */
export type AccessWhen = { member_of: string[] } | { cmp: { field: string; op: CmpOp; value: string | number } } | { all: AccessWhen[] }

export interface AccessPolicy {
  name: string
  ops: AccessOp[]
  when: AccessWhen
  /** For `transition` rules (ADR-010-A6): the states the rule allows moving to. */
  to?: string[]
  /** The only top-level fields the `write` op covers (ADR-010-A7). Absent: every field. Round-tripped as loaded. */
  fields?: string[]
}

export interface AccessDocument {
  format: 1
  policies: AccessPolicy[]
}

/** A field mask: who may read and write the field. Group ids. */
export interface AccessMask {
  field: string
  read: string[]
  write: string[]
}

/** `GET /api/v1/groups?q=&cursor=` item (A1-11). Tenant groups only. */
export interface GroupRef {
  id: string
  name: string
  path: string
}

export interface GroupPage {
  items: GroupRef[]
  next_cursor: string | null
}

/** One line of the draft's change list (`changes[]`). */
export interface DraftChange {
  kind: "policy" | "mask"
  action: "added" | "changed" | "removed"
  name: string
  summary: string
}

/** A group phrase that matched more than one group (A1-5). The admin answers it; the draft never guesses. */
export interface DraftQuestion {
  id: string
  /** The phrase from the prompt, for example "HR". */
  phrase: string
  choices: GroupRef[]
}

export interface Problem {
  /** JSON pointer into the document. */
  pointer: string
  code: string
  message: string
}

export type Classification = "widening" | "narrowing"

/** How many principals have an op, before and after: `all`, `conditional` or `none` (A1-9). */
export interface Reach {
  kind: "all" | "conditional" | "none"
  principals: number
}

export interface OpImpact {
  op: AccessOp
  before: Reach
  after: Reach
  /** For `transition`: the target state the row is about. */
  to?: string
}

export interface MaskImpact {
  field: string
  /** Principals who can read the field. */
  before: number
  after: number
}

/** Only keys and counts, never values (A1-9). The dry run reads no record. */
export interface Impact {
  /** Principals in the tenant, the base for "hidden". */
  principals: number
  ops: OpImpact[]
  masks: MaskImpact[]
  /** Above 256 membership sets the counts fall back to one fold per group. */
  approximate: boolean
}

/** `POST …/access:evaluate` response. */
export interface EvaluateResponse {
  problems: Problem[]
  classification: Classification
  impact: Impact
}

/** `POST …/access:draft` request: `{prompt, previous?, answers?}`. Answers map a question id to a group id. */
export interface DraftRequest {
  prompt: string
  previous?: { document: AccessDocument; masks: AccessMask[] }
  answers?: Record<string, string>
}

/** `POST …/access:draft` response. */
export interface DraftResponse {
  ai_run_id: string
  document: AccessDocument
  masks: AccessMask[]
  changes: DraftChange[]
  questions: DraftQuestion[]
  evaluate: EvaluateResponse
}

export interface EvaluateRequest {
  document: AccessDocument
  masks: AccessMask[]
}

export type ChangeRequestState = "pending" | "approved" | "rejected" | "withdrawn"

export interface Admin {
  id: string
  name: string
}

/** `access_change_request` (A1-8). `expired` and `stale` are computed at read time. */
export interface ChangeRequest {
  id: string
  kind: "acl"
  definition_id: string
  base_acl_version: number
  rules: AccessDocument
  masks: AccessMask[]
  reasons: string[]
  requested_by: Admin
  ai_run_id: string | null
  state: ChangeRequestState
  /** created_at + 7 days. ISO 8601. */
  expires_at: string
  decided_by: Admin | null
  decided_at: string | null
  /** The ACL version the approval published (single use). */
  applied_version: number | null
  expired: boolean
  stale: boolean
}

export interface CreateRequest {
  document: AccessDocument
  masks: AccessMask[]
  ai_run_id: string | null
  base_acl_version: number
}

/** The entity type header: `GET /api/v1/entity-types/{key}`, the parts the screen shows. */
export interface AccessEntity {
  key: string
  title: string
  acl_version: number
}

/** Problem codes the draft screen handles (ADR-012-A1 API test scenarios). */
export type AccessErrorCode =
  | "ai_disabled"
  | "ai_output_invalid"
  | "second_approval_required"
  | "not_widening"
  | "approver_is_requester"
  | "approver_not_separate"
  | "request_expired"
  | "request_stale"
  | "request_decided"
  | "precondition_failed"
  | "not_found"
  | "forbidden"
