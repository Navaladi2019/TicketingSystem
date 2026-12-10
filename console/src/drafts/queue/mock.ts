// The mock QueueClient: in-memory fixtures, nothing stored in the browser (ADR-013 D3, D5).
import type { QueueFilter, QueuePerson, QueueRow, QueueSort, QueueTab, QueueView } from "../provisional"
import type { QueueClient } from "./client"

const people = {
  priya: { id: "p-priya", name: "Priya Nair" },
  david: { id: "p-david", name: "David Kim" },
  alex: { id: "p-alex", name: "Alex Lin" },
} satisfies Record<string, QueuePerson>

type Seed = [number, string, QueueRow["group"], QueueRow["state"], QueueRow["urgency"], QueuePerson | null, string, number]
const SEEDS: Seed[] = [
  [412, "VPN gateway packet loss on US-East concentrator", "Network", "in_progress", "high", people.priya, "Elena Rostova", 4],
  [411, "SSO SAML assertion failure for Okta staging tenant", "Service desk", "new", "high", null, "Marcus Vance", 18],
  [409, "Core switch firmware mismatch in Bldg 4 MDF", "Network", "in_progress", "high", people.david, "Sarah Jenkins", 32],
  [408, "Printer queue stalled on 3rd floor Finance", "Service desk", "on_hold", "low", null, "Tomás Silva", 60],
  [405, "Wi-Fi roaming drops in Conference Room B", "Network", "in_progress", "medium", people.priya, "Claire Bennett", 120],
  [402, "New hire laptop provisioning delayed at MDM step", "Service desk", "new", "medium", null, "Hannah Abbott", 180],
  [399, "BGP peer flap on secondary ISP circuit", "Network", "on_hold", "high", people.alex, "NOC Monitor", 300],
  [397, "Badge reader offline at the loading dock", "Service desk", "new", "low", null, "Omar Haddad", 360],
  [395, "DNS resolution slow for internal wiki", "Network", "in_progress", "medium", people.david, "Grace Liu", 420],
  [392, "Shared mailbox permissions request", "Service desk", "new", "low", null, "Ivan Petrov", 600],
  [390, "Guest Wi-Fi captive portal shows a certificate warning", "Network", "new", "medium", null, "Nora Ellis", 1440],
  [388, "Monitor flicker on reception desk", "Service desk", "on_hold", "low", people.alex, "Ben Carter", 2880],
  // Hidden by the default State and Group filters; removing a chip reveals them.
  [380, "Switch port flapping fixed after cable swap", "Network", "resolved", "medium", people.priya, "Lena Fox", 4000],
  [385, "Air conditioning alarm in the server room", "Facilities", "in_progress", "high", people.david, "Site Ops", 90],
]

const URGENCY_RANK = { high: 0, medium: 1, low: 2 } as const

export interface MockQueueOptions {
  /** A count above this reads "<cap>+" (default 1000). */
  cap?: number
  /** How many extra rows to add, to try the cap. They are real rows, so the page may show them all. */
  extraRows?: number
  /** Milliseconds to wait before each answer (default 0). */
  delayMs?: number
  /** Make list() or assign() fail, for the error states. */
  fail?: { list?: boolean; assign?: boolean }
  /** A field still being indexed, shown as a chip. */
  indexing?: { field: string; percent: number } | null
}

export function createMockQueueClient(opts: MockQueueOptions = {}): QueueClient {
  const cap = opts.cap ?? 1000
  const wait = () => (opts.delayMs ? new Promise((r) => setTimeout(r, opts.delayMs)) : Promise.resolve())
  let rows: QueueRow[] = SEEDS.map(([n, summary, group, state, urgency, assignee, requester, updated_minutes_ago]) => ({
    id: `INC-${String(n).padStart(4, "0")}`,
    number: `INC-${String(n).padStart(4, "0")}`,
    summary,
    group,
    state,
    urgency,
    assignee,
    requester,
    updated_minutes_ago,
  }))
  for (let i = 0; i < (opts.extraRows ?? 0); i++) {
    const n = 1000 + i
    rows.push({ id: `INC-${n}`, number: `INC-${n}`, summary: `Bulk fixture ${n}`, group: "Network", state: "new", urgency: "low", assignee: null, requester: "Fixture", updated_minutes_ago: 3000 + i })
  }
  const count = (n: number) => ({ value: Math.min(n, cap), capped: n > cap })
  const inTab = (r: QueueRow, tab: QueueTab) => (tab === "all" ? true : tab === "unassigned" ? r.assignee === null : tab === "high_urgency" ? r.urgency === "high" : r.state === "on_hold")
  const clone = (r: QueueRow): QueueRow => ({ ...r, assignee: r.assignee ? { ...r.assignee } : null })

  return {
    async list({ filter, sort }: { filter: QueueFilter; sort: QueueSort }): Promise<QueueView> {
      await wait()
      if (opts.fail?.list) throw new Error("mock list failed")
      const scoped = rows.filter((r) => filter.states.includes(r.state) && filter.groups.includes(r.group))
      const counts = Object.fromEntries((["all", "unassigned", "high_urgency", "on_hold"] as const).map((t) => [t, count(scoped.filter((r) => inTab(r, t)).length)])) as QueueView["counts"]
      const shown = scoped.filter((r) => inTab(r, filter.tab))
      shown.sort((a, b) => (sort === "number" ? b.number.localeCompare(a.number) : sort === "urgency" ? URGENCY_RANK[a.urgency] - URGENCY_RANK[b.urgency] || a.updated_minutes_ago - b.updated_minutes_ago : a.updated_minutes_ago - b.updated_minutes_ago))
      return { rows: shown.map(clone), total: counts[filter.tab], counts, indexing: opts.indexing === undefined ? { field: "Location", percent: 64 } : opts.indexing }
    },
    async findByNumber(number) {
      await wait()
      const found = rows.find((r) => r.number.toLowerCase() === number.trim().toLowerCase())
      return found ? clone(found) : null
    },
    async assignees() {
      await wait()
      return Object.values(people).map((p) => ({ ...p }))
    },
    async assign(ids, to) {
      await wait()
      if (opts.fail?.assign) throw new Error("mock assign failed")
      const before = new Map(rows.filter((r) => ids.includes(r.id)).map((r) => [r.id, r.assignee]))
      rows = rows.map((r) => (before.has(r.id) ? { ...r, assignee: { ...to } } : r))
      return {
        rows: rows.filter((r) => before.has(r.id)).map(clone),
        async undo() {
          rows = rows.map((r) => (before.has(r.id) ? { ...r, assignee: before.get(r.id) ?? null } : r))
        },
      }
    },
  }
}
