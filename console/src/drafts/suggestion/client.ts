// The swap contract (S57): the screen depends on this interface only. The mock is suggestion/mock.ts; the real
// client calls `GET` on the record's suggestion and `POST /api/v1/ai/suggestions/{id}:accept` / `:reject`.
import type { SuggestionView } from "./types"

export interface SuggestionClient {
  get(): Promise<SuggestionView>
  /**
   * Accept. `applied` is the payload the person was shown (D22); the server applies those values and nothing else.
   * Resolves with the record as it is afterwards.
   */
  accept(id: string, applied: { field: string; value: string }[]): Promise<SuggestionView>
  /** Reject, with the reason the person gave. */
  reject(id: string, reason: string): Promise<SuggestionView>
}
