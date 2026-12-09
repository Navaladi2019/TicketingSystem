// The swap contract for draft 5 (S57, TICK-1446): LayoutPage depends on this interface only.
// The mock in ./mock.ts implements it over in-memory fixtures. It is replaced by the real client:
//   - S55 TICK-1428 (`definition.layout`, `GET /entity-types/{key}`, `POST …/versions` with `layout`,
//     `POST …/layout:draft`).
// Connecting it means writing the real client and deleting the mock; the page does not change.
import type { LayoutDraft, LayoutErrorCode, LayoutProblem, LayoutType, Layout, PublishResult } from "./types"

/** An RFC 9457 problem from the layout API. `problems` carries the JSON pointers of a 422 invalid_layout. */
export class LayoutApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: LayoutErrorCode,
    readonly problems: LayoutProblem[] = [],
  ) {
    super(code)
    this.name = "LayoutApiError"
  }
}

export interface LayoutClient {
  load(): Promise<LayoutType>
  /** `POST …/layout:draft`. Rejects with ai_disabled (409) or ai_output_invalid (422). The result is a proposal only. */
  draft(prompt: string): Promise<LayoutDraft>
  /** `POST …/versions` with `layout`: a new definition version. Rejects with invalid_layout (422). */
  publish(layout: Layout, aiRunId: string | null): Promise<PublishResult>
}
