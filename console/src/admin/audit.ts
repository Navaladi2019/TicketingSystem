// Pure helpers of the audit screens (TICK-1388): the 31-day export cap and the diff as the API returned it.

export const EXPORT_MAX_DAYS = 31
const DAY = 86_400_000

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/

export const parseDay = (s: string): number | null => {
  if (!DATE_RE.test(s)) return null
  const ms = Date.parse(`${s}T00:00:00Z`)
  // V8 rolls 2026-02-30 over to 2 March; Firefox says NaN. Only a day that survives the round trip is a day.
  return Number.isNaN(ms) || isoDay(new Date(ms)) !== s ? null : ms
}

export type RangeProblem = "missing" | "order" | "tooLong" | null

/** The range `from` to `to`, both days inclusive (UTC): at most 31 days. */
export function checkRange(from: string, to: string): RangeProblem {
  const a = parseDay(from)
  const b = parseDay(to)
  if (a === null || b === null) return "missing"
  if (b < a) return "order"
  return (b - a) / DAY + 1 > EXPORT_MAX_DAYS ? "tooLong" : null
}

/** The query of an export for an inclusive day range: `to` is the start of the day after. */
export function rangeQuery(from: string, to: string): { from: string; to: string } {
  return { from: `${from}T00:00:00Z`, to: new Date(parseDay(to)! + DAY).toISOString().replace(".000Z", "Z") }
}

export const isoDay = (d: Date): string => d.toISOString().slice(0, 10)

export interface DiffLine {
  op: string
  path: string
  /** `undefined`: the op carries no value. */
  value?: string
  /** The API hid this value or this op for the reader (`{"redacted":...}`). */
  hidden: boolean
}

const isHidden = (v: unknown): boolean => typeof v === "object" && v !== null && !Array.isArray(v) && "redacted" in v

/** An RFC 6902 patch as lines. Only what the API sent is shown: a hidden value stays hidden. */
export function diffLines(diff: unknown): DiffLine[] {
  if (diff === undefined || diff === null) return []
  if (isHidden(diff)) return [{ op: "", path: "", hidden: true }]
  if (!Array.isArray(diff)) return []
  return diff.map((raw) => {
    const o = (raw ?? {}) as { op?: unknown; path?: unknown; value?: unknown }
    if (isHidden(raw)) return { op: "", path: "", hidden: true }
    const hidden = isHidden(o.value)
    return {
      op: String(o.op ?? ""),
      path: String(o.path ?? ""),
      hidden,
      ...(!hidden && "value" in o ? { value: JSON.stringify(o.value) } : {}),
    }
  })
}

export function exportFilename(from: string, to: string, format: "jsonl" | "csv"): string {
  return `audit-${from}_${to}.${format}`
}
