// The mock AccessClient: in-memory fixtures, nothing stored in the browser (ADR-013 D3, D5).
// It enforces the ADR-012-A1 rules the real server enforces, so the screen is exercised against them:
// a widening publish is 409 second_approval_required (A1-7); an approver is never the requester (A1-8);
// a request expires after 7 days and is stale when the ACL moved under it (A1-8).
// Replaced by the real client (S55 TICK-1429, S56 TICK-1434); delete this file then.
import { AccessApiError, type AccessClient } from "./client"
import { FIXTURE_NAMES, GROUPS, HR_QUESTION, NARROWING, PRIYA, SAM, WIDENING, hrDocument, type Canned, type FixtureName } from "./fixtures"
import type { AccessDocument, Admin, ChangeRequest, Classification, DraftResponse, EvaluateRequest } from "./types"

export { FIXTURE_NAMES, type FixtureName }

export interface MockAccessOptions {
  /** Which canned answer `draft()` gives. Default "auto": the prompt decides (see `pick`). */
  fixture?: FixtureName | "auto"
  /** Milliseconds to wait before each answer (default 0). */
  delayMs?: number
  /** The ACL version the type is on (default 3). */
  aclVersion?: number
  /** Who is signed in (default Priya). */
  signedInAs?: Admin
  /** The access document the type is on. A change to it that only edits `fields` lists is classified (ADR-010-A7). */
  published?: EvaluateRequest
  /** The clock, so a request can expire (default Date.now). */
  now?: () => number
}

export interface MockAccessClient extends AccessClient {
  /** Test hooks: another admin changed the ACL (every pending request goes stale). */
  bumpAcl(): void
  /** Test hooks: the clock moved on. */
  advance(ms: number): void
  readonly requests: ChangeRequest[]
}

const DAY = 86_400_000

/** "auto": the words of the prompt pick the fixture, so the page can be tried by typing. */
function pick(prompt: string): FixtureName {
  if (/\bhr\b/i.test(prompt)) return "questions"
  if (/invalid/i.test(prompt)) return "ai_output_invalid"
  if (/\b(only|restrict|hide|remove)\b/i.test(prompt) && !/\bapprove\b/i.test(prompt)) return "narrowing"
  return "widening"
}

/**
 * ADR-010-A7 rule A7-9: adding or shrinking a `fields` list is narrowing, removing or growing one is widening.
 * Undefined when the two documents differ in anything else.
 */
export function classifyFields(before: AccessDocument, after: AccessDocument): Classification | undefined {
  const rest = (d: AccessDocument) => JSON.stringify(d.policies.map((p) => ({ ...p, fields: undefined })))
  if (rest(before) !== rest(after)) return undefined
  const wider = before.policies.some((p, i) => {
    const next = after.policies[i]?.fields
    return p.fields !== undefined && (next === undefined || next.some((f) => !p.fields?.includes(f)))
  })
  return wider ? "widening" : "narrowing"
}

export function createMockAccessClient(opts: MockAccessOptions = {}): MockAccessClient {
  const clock = opts.now ?? (() => Date.now())
  let skew = 0
  const now = () => clock() + skew
  let acl = opts.aclVersion ?? 3
  let me = opts.signedInAs ?? PRIYA
  let runs = 0
  let ids = 0
  const requests: ChangeRequest[] = []
  const wait = () => (opts.delayMs ? new Promise((r) => setTimeout(r, opts.delayMs)) : Promise.resolve())
  const view = (r: ChangeRequest): ChangeRequest => ({
    ...structuredClone(r),
    expired: r.state === "pending" && Date.parse(r.expires_at) <= now(),
    stale: r.state === "pending" && r.base_acl_version !== acl,
  })
  const find = (id: string) => {
    const r = requests.find((x) => x.id === id)
    if (!r) throw new AccessApiError(404, "not_found")
    return r
  }
  const decide = (id: string, state: "approved" | "rejected" | "withdrawn") => {
    const r = find(id)
    const v = view(r)
    if (r.state !== "pending") throw new AccessApiError(409, "request_decided")
    if (state === "withdrawn" && me.id !== r.requested_by.id) throw new AccessApiError(403, "forbidden")
    if (state === "approved") {
      if (me.id === r.requested_by.id) throw new AccessApiError(403, "approver_is_requester")
      if (v.expired) throw new AccessApiError(409, "request_expired")
      if (v.stale) throw new AccessApiError(409, "request_stale")
    }
    r.state = state
    r.decided_by = me
    r.decided_at = new Date(now()).toISOString()
    if (state === "approved") {
      acl += 1
      r.applied_version = acl
    }
    return view(r)
  }
  // Fail closed (A1-6): only the mock's own narrowing document is narrowing. The second_approval_required fixture
  // is a draft the AI called narrowing that the server then finds widening.
  let published = structuredClone(opts.published)
  const fieldsOnly = ({ document, masks }: EvaluateRequest) => (published && JSON.stringify(masks) === JSON.stringify(published.masks) ? classifyFields(published.document, document) : undefined)
  const isWidening = (req: EvaluateRequest) =>
    opts.fixture === "second_approval_required" || (fieldsOnly(req) ?? (JSON.stringify(req.document) === JSON.stringify(NARROWING.document) ? "narrowing" : "widening")) === "widening"
  const known = () => [WIDENING, NARROWING, ...GROUPS.filter((g) => g.name === "HR").map((g) => hrDocument(g.id))]
  const respond = (c: Canned): DraftResponse => ({ ai_run_id: `da:${String(++runs).padStart(4, "0")}`, ...structuredClone(c), questions: [] })

  return {
    async entity() {
      await wait()
      return { key: "loan_application", title: "Loan application", acl_version: acl }
    },
    async whoami() {
      return me
    },
    async groups(q) {
      await wait()
      const items = GROUPS.filter((g) => !q || g.name.toLowerCase().includes(q.toLowerCase()))
      return { items: structuredClone(items), next_cursor: null }
    },
    async draft({ prompt, answers }) {
      await wait()
      const fixture = !opts.fixture || opts.fixture === "auto" ? pick(prompt) : opts.fixture
      if (fixture === "ai_disabled") throw new AccessApiError(409, "ai_disabled")
      if (fixture === "ai_output_invalid") throw new AccessApiError(422, "ai_output_invalid")
      if (fixture === "questions") {
        const answer = answers?.[HR_QUESTION.id]
        if (!answer) {
          const base = respond(NARROWING)
          return { ...base, document: { format: 1, policies: [] }, masks: [], changes: [], questions: [structuredClone(HR_QUESTION)], evaluate: { ...base.evaluate, classification: "narrowing", impact: { principals: 1840, approximate: false, ops: [], masks: [] } } }
        }
        return respond(hrDocument(answer))
      }
      return respond(fixture === "narrowing" || fixture === "second_approval_required" ? NARROWING : WIDENING)
    },
    async evaluate({ document, masks }) {
      await wait()
      const classification = fieldsOnly({ document, masks })
      if (classification) return { problems: [], classification, impact: { principals: 1840, approximate: false, ops: [], masks: [] } }
      // The mock does not fold the planner: it recognises its own documents. Anything else fails closed as widening (A1-6).
      const canned = known().find((c) => JSON.stringify(c.document) === JSON.stringify(document) && JSON.stringify(c.masks) === JSON.stringify(masks))
      return structuredClone(canned ? canned.evaluate : { ...NARROWING.evaluate, classification: "widening" as const })
    },
    async publish({ document, masks }) {
      await wait()
      if (isWidening({ document, masks })) throw new AccessApiError(409, "second_approval_required", ["Read reach goes up for at least one group"])
      acl += 1
      published = structuredClone({ document, masks })
      return { version: acl }
    },
    async createRequest({ document, masks, ai_run_id, base_acl_version }) {
      await wait()
      if (base_acl_version !== acl) throw new AccessApiError(412, "precondition_failed")
      if (!isWidening({ document, masks })) throw new AccessApiError(409, "not_widening")
      const r: ChangeRequest = {
        id: `cr-${++ids}`,
        kind: "acl",
        definition_id: "loan_application",
        base_acl_version,
        rules: structuredClone(document),
        masks: structuredClone(masks),
        reasons: ["Read reach goes up for at least one group"],
        requested_by: me,
        ai_run_id,
        state: "pending",
        expires_at: new Date(now() + 7 * DAY).toISOString(),
        decided_by: null,
        decided_at: null,
        applied_version: null,
        expired: false,
        stale: false,
      }
      requests.push(r)
      return view(r)
    },
    async getRequest(id) {
      await wait()
      return view(find(id))
    },
    async approve(id) {
      await wait()
      return decide(id, "approved")
    },
    async reject(id) {
      await wait()
      return decide(id, "rejected")
    },
    async withdraw(id) {
      await wait()
      return decide(id, "withdrawn")
    },
    admins: () => [PRIYA, SAM],
    actAs(id) {
      me = [PRIYA, SAM].find((a) => a.id === id) ?? me
    },
    bumpAcl() {
      acl += 1
    },
    advance(ms) {
      skew += ms
    },
    get requests() {
      return requests.map(view)
    },
  }
}
