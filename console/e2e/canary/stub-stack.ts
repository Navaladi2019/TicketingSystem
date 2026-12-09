// The canary stack on the e2e stub (e2e/stub-server.ts): it answers the record, history and audit
// routes as nava-core answers the masked role (getRecord drops a masked property, getRecordHistory
// drops it from before/after/changed, listAuditEntries keeps the op's path with {"redacted":"mask"}).
// The two negative fixtures break exactly one half of the check each:
//   - "mask removed": the server forgets the mask, so CANARY-M and the key reach the browser;
//   - "record not loaded": the record is not there (404), so CANARY-V never reaches the screen;
//   - "record get fails": only GET /records/{type}/{id} fails (500); history and audit still carry
//     CANARY-V, so only the screen's per-part check can turn the walk red.
import type { StubOptions } from "../stub-server.ts"
import type { Canary, CanaryStack } from "./harness.ts"

export type Fixture = "masked" | "mask removed" | "record not loaded" | "record get fails"

export interface StubCanaryStack extends CanaryStack {
  /** The /api/v1 hook to pass to startStub. */
  api: NonNullable<StubOptions["api"]>
}

const notFound = { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "" }

export function stubCanaryStack(fixture: Fixture = "masked"): StubCanaryStack {
  let c: Canary | undefined
  const at = "2026-12-01T10:00:00Z"
  const data = (old = false): Record<string, unknown> => {
    const d: Record<string, unknown> = { title: "canary", [c!.visibleKey]: old ? "before" : c!.visible }
    if (fixture === "mask removed") d[c!.maskedKey] = c!.masked
    return d
  }
  const changed = () => [`/data/${c!.visibleKey}`, ...(fixture === "mask removed" ? [`/data/${c!.maskedKey}`] : [])]
  const record = () => ({
    id: c!.recordId,
    number: "CAN0001",
    version: 2,
    schema_version: 1,
    state: "new",
    data: data(),
    created_at: at,
    updated_at: at,
  })
  const history = () => ({
    items: [
      { at, actor_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", source: "api", action: "update", changed: changed(), before: data(true), after: data() },
      { at, actor_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", source: "api", action: "create", changed: [], after: data(true) },
    ],
  })
  const audit = () => ({
    items: [
      {
        id: "0e000000-0000-4000-8000-000000000001",
        occurred_at: at,
        domain: "record",
        action: "update",
        subject_type: "record",
        subject_id: c!.recordId,
        source: "api",
        causation_depth: 0,
        backfilled: false,
        diff_truncated: false,
        diff_nul_escaped: false,
        diff_redacted: fixture !== "mask removed",
        diff: [
          { op: "replace", path: `/data/${c!.maskedKey}`, value: fixture === "mask removed" ? c!.masked : { redacted: "mask" } },
          { op: "replace", path: `/data/${c!.visibleKey}`, value: c!.visible },
        ],
      },
    ],
  })

  return {
    async seed(canary) {
      c = canary
    },
    api(path, query) {
      if (!c) return undefined
      const rec = `/api/v1/records/${c.type}/${c.recordId}`
      if (fixture === "record not loaded" && path.startsWith(rec)) return { status: 404, body: notFound }
      if (path === rec && fixture === "record get fails") return { status: 500, body: { ...notFound, type: "urn:nava:problem:internal", title: "internal", status: 500, code: "internal" } }
      if (path === rec) return { status: 200, body: record() }
      if (path === rec + "/history") return { status: 200, body: history() }
      if (path === "/api/v1/audit/entries" && query.get("subject_id") === c.recordId) {
        return { status: 200, body: fixture === "record not loaded" ? { items: [] } : audit() }
      }
      return undefined
    },
  }
}
