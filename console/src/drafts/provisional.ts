// provisional: no ADR, will change.
//
// Types for the drafts that no ADR covers yet: the queue (search is Epic 24 G5; there is no bulk API) and
// the service catalog (the requester's creatable types are G4, smart intake is Epic 25). They describe what
// the mock returns, not an agreed contract. Drafts 2, 4 and 5 follow ADR-012, ADR-012-A1 and ADR-014 and
// keep their types next to the screen instead.
//
// The swap contract (S57): a screen depends on a small client interface in `<name>/client.ts`; the mock
// implements it in `<name>/mock.ts`; the screen never imports the mock. Connecting a draft means writing the
// real client and deleting the mock.

export type QueueTab = "all" | "unassigned" | "high_urgency" | "on_hold"
export type QueueState = "new" | "in_progress" | "on_hold" | "resolved"
export type QueueUrgency = "high" | "medium" | "low"
export type QueueSort = "updated" | "number" | "urgency"
export type QueueColumn = "summary" | "state" | "urgency" | "assignee" | "requester" | "updated"

export interface QueuePerson {
  id: string
  name: string
}

export interface QueueRow {
  /** The row key. Never shown. */
  id: string
  /** The record number, e.g. INC-0412. */
  number: string
  summary: string
  group: string
  state: QueueState
  urgency: QueueUrgency
  assignee: QueuePerson | null
  requester: string
  updated_minutes_ago: number
}

/** A count that may be capped: `{ value: 1000, capped: true }` reads "1,000+". */
export interface QueueCount {
  value: number
  capped: boolean
}

export interface QueueFilter {
  tab: QueueTab
  states: QueueState[]
  groups: string[]
}

export interface QueueView {
  rows: QueueRow[]
  /** The count for the current tab: the N of "Showing n of N". */
  total: QueueCount
  /** The count on each tab, for the current state and group filters. */
  counts: Record<QueueTab, QueueCount>
  /** A field that is still being indexed, so its filter is not ready. */
  indexing: { field: string; percent: number } | null
}
