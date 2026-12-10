// The swap contract for draft 4 (S57, TICK-1446): AccessDraftPage depends on this interface only.
// The mock in ./mock.ts implements it over in-memory fixtures. It is replaced by the real client:
//   - S55 TICK-1429 (change requests, :evaluate, GET /groups, the classifier and the publish gate), and
//   - S56 TICK-1434 (the AI drafter, POST …/access:draft).
// Connecting it means writing the real client and deleting the mock; the page does not change.
import type {
  Admin,
  AccessEntity,
  AccessErrorCode,
  ChangeRequest,
  CreateRequest,
  DraftRequest,
  DraftResponse,
  EvaluateRequest,
  EvaluateResponse,
  GroupPage,
} from "./types"

/** An RFC 9457 problem from the access API: the HTTP status and the ADR-012-A1 code. */
export class AccessApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: AccessErrorCode,
    /** `reasons` on a 409 second_approval_required: what made the change widening. */
    readonly reasons: string[] = [],
  ) {
    super(code)
    this.name = "AccessApiError"
  }
}

export interface AccessClient {
  entity(): Promise<AccessEntity>
  /** The signed-in admin: the page compares it with `requested_by`. */
  whoami(): Promise<Admin>
  /** `GET /groups?q=&cursor=` (R-ADMIN). */
  groups(q?: string): Promise<GroupPage>
  /** `POST …/access:draft`. Rejects with ai_disabled (409) or ai_output_invalid (422). */
  draft(req: DraftRequest): Promise<DraftResponse>
  /** `POST …/access:evaluate`. Writes nothing and reads no record. */
  evaluate(req: EvaluateRequest): Promise<EvaluateResponse>
  /** `PUT …/access`, for a narrowing change. A widening one rejects with second_approval_required (409). */
  publish(req: { document: EvaluateRequest["document"]; masks: EvaluateRequest["masks"]; ai_run_id: string | null }): Promise<{ version: number }>
  /** `POST …/access-change-requests`. */
  createRequest(req: CreateRequest): Promise<ChangeRequest>
  getRequest(id: string): Promise<ChangeRequest>
  /** `:approve`. Rejects with approver_is_requester (403), request_expired, request_stale or request_decided (409). */
  approve(id: string): Promise<ChangeRequest>
  reject(id: string): Promise<ChangeRequest>
  withdraw(id: string): Promise<ChangeRequest>
  /** Mock only: the admins the preview can act as, so one person can try both sides of the approval. */
  admins?(): Admin[]
  actAs?(id: string): void
}
