/**
 * My tickets spans ticket types, and the API lists one type at a time, newest first. Rows older than the last row
 * of a type that has more pages are held back, so "Show more" never inserts a ticket above one already on screen
 * that is older than it.
 */
export interface Lane<T> {
  type: string
  items: T[]
  /** The type's next cursor. */
  next: string | undefined
}

export function merge<T extends { updated_at: string }>(lanes: readonly Lane<T>[]): { rows: (T & { type: string })[]; more: string[] } {
  const time = (r: T | undefined) => (r ? Date.parse(r.updated_at) : Number.POSITIVE_INFINITY)
  const open = lanes.filter((l) => l.next !== undefined)
  // The newest "oldest row read" among the types with more: nothing below it is certain yet.
  const floor = open.length > 0 ? Math.max(...open.map((l) => time(l.items.at(-1)))) : Number.NEGATIVE_INFINITY
  const rows = lanes
    .flatMap((l) => l.items.map((item) => ({ ...item, type: l.type })))
    .filter((r) => time(r) >= floor)
    .sort((a, b) => time(b) - time(a))
  return { rows, more: open.filter((l) => time(l.items.at(-1)) === floor).map((l) => l.type) }
}
