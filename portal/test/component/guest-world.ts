// A fake tenant with guests on, that keeps sessions, guests and tickets as the real one does: a guest may save one
// ticket, a code opens only a saved one, and a retry with the same Idempotency-Key answers the first ticket.
import { CONFIG, ME, problem, signedIn, ticket, type Answer, type Call, type Route } from "./fake"

export const CODES = ["K7MW4QXR9TDH", "M3NP6RST8VWX", "Q2RS4TVW6XYZ"]
export const DASHED = (code: string) => code.match(/.{4}/g)!.join("-")

interface Guest {
  id: string
  code: string
  ticket?: ReturnType<typeof ticket>
  key?: string
}

export function world(over: { config?: Partial<Record<keyof typeof CONFIG, unknown>>; session?: "customer" | undefined } = {}) {
  const config = { ...CONFIG, guest: true, ...over.config }
  const guests: Guest[] = []
  const state: { session: Guest | "customer" | undefined } = { session: over.session }
  /** Answers given once each, before the world's own, keyed "METHOD /path". A function may act first. */
  const next: Record<string, Route[]> = {}
  const uid = (n: number) => `99999999-9999-4999-8999-${String(n).padStart(12, "0")}`
  const meOf = (g: Guest) => ({ ...ME, user_id: g.id, guest_ticket: g.ticket ? { entity_type: "delivery", id: g.ticket.id, number: g.ticket.number } : null })

  const own: Record<string, (call: Call) => Answer> = {
    "GET /portal/config": () => ({ body: config }),
    "GET /portal/puzzle": () => ({ body: { puzzle: "p", bits: 1 } }),
    "POST /portal/guest": () => {
      const guest: Guest = { id: uid(guests.length + 1), code: CODES[guests.length]! }
      guests.push(guest)
      state.session = guest
      return { status: 201, body: { code: guest.code } }
    },
    "POST /portal/guest/lookup": (call) => {
      const typed = (call.body as { code: string }).code.replace(/[\s-]/g, "").toUpperCase()
      const guest = guests.find((g) => g.code === typed && g.ticket)
      if (!guest) return problem(401, "code_refused")
      state.session = guest
      return { body: { status: "signed_in" } }
    },
    "POST /portal/logout": () => {
      state.session = undefined
      return { status: 204 }
    },
    "GET /api/v1/me": () => (state.session === undefined ? problem(401, "invalid_token") : { body: state.session === "customer" ? ME : meOf(state.session) }),
    "POST /api/v1/records/delivery": (call) => {
      const guest = state.session
      if (guest === undefined) return problem(401, "invalid_token")
      if (guest === "customer") return { status: 201, body: ticket() }
      const key = call.headers.get("Idempotency-Key")!
      if (guest.ticket) return guest.key === key ? { status: 201, body: guest.ticket } : problem(409, "guest_ticket_exists")
      guest.ticket = ticket({ data: (call.body as { data: Record<string, unknown> }).data })
      guest.key = key
      return { status: 201, body: guest.ticket }
    },
  }

  const reads = signedIn()
  const routes: Record<string, Route> = {}
  for (const key of new Set([...Object.keys(reads), ...Object.keys(own), "POST /api/v1/guest-tickets:claim", `POST /api/v1/records/delivery/${ticket().id}/comments`])) {
    routes[key] = async (call) => {
      const once = next[key]?.shift()
      if (once) return typeof once === "function" ? once(call) : once
      if (own[key]) return own[key](call)
      // Everything else under /api/v1 needs a session.
      if (state.session === undefined && key.includes("/api/v1/")) return problem(401, "invalid_token")
      const read = reads[key]
      return typeof read === "object" ? read : problem(404, "not_found")
    }
  }
  return {
    routes,
    config,
    guests,
    state,
    /** The real answer to `key`, for a `once` that acts and then loses it. */
    real: (key: string, call: Call) => own[key]!(call),
    once: (key: string, ...answers: Route[]) => (next[key] ??= []).push(...answers),
    expire: () => (state.session = undefined),
    saved: () => guests.filter((g) => g.ticket).length,
  }
}
