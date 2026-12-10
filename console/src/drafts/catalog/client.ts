// The swap contract (S57): the screen depends on this interface only; mock.ts implements it. Types are
// provisional (no ADR): the requester's creatable types are G4, smart intake is Epic 25.
import type { CatalogAdvisory, CatalogAttachment, CatalogSubmitResult, CatalogType, CatalogValues, IntakeSuggestion } from "../provisional"

export interface CatalogClient {
  /** The entity types the requester may create. */
  types(): Promise<CatalogType[]>
  /** Active advisory for the requester's site, if any. */
  advisory(): Promise<CatalogAdvisory | null>
  /** How many saved drafts the requester has. Server-side only: nothing is stored in the browser. */
  draftCount(): Promise<number>
  /** Pre-fill proposal for a description, or null when nothing matches. Never submits. */
  suggest(text: string): Promise<IntakeSuggestion | null>
  /** Values for the "Import template" action. */
  template(typeKey: string): Promise<CatalogValues>
  /** Save a draft. Write-only fields are never sent here. Resolves with the new draft count. */
  saveDraft(typeKey: string, values: CatalogValues): Promise<number>
  /** Submit, with the attachments the requester added. Resolves with the record number. */
  submit(typeKey: string, values: CatalogValues, attachments: CatalogAttachment[]): Promise<CatalogSubmitResult>
  /** Link the requester's issue to the advisory incident instead of creating a record. */
  linkToAdvisory(number: string): Promise<{ number: string }>
}
