// The worked example of the drafts swap contract (S57): the screen depends on this interface only.
// mock.ts implements it over in-memory fixtures; the real client replaces it with calls through
// @nava/sdk, and the mock is deleted. Nothing in QueuePage changes. Types are provisional (no ADR).
import type { QueueFilter, QueuePerson, QueueRow, QueueSort, QueueView } from "../provisional"

export interface QueueClient {
  list(query: { filter: QueueFilter; sort: QueueSort }): Promise<QueueView>
  /** The record with this number, or null when there is none. */
  findByNumber(number: string): Promise<QueueRow | null>
  assignees(): Promise<QueuePerson[]>
  /** Assign the records. `undo` puts every one back as it was. */
  assign(ids: string[], to: QueuePerson): Promise<{ rows: QueueRow[]; undo(): Promise<void> }>
}
