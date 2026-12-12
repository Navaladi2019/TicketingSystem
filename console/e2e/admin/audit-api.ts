// The stub nava-core of the audit journey (TICK-1388): the timeline (GET /audit/entries, paged by token) and the
// export (GET /audit/entries:export, a body sent as is; a second one answers 409 while `ctl.running` is set).
import type { StubOptions } from "../stub-server.ts"

const SECRET = "00000000-0000-4000-8000-0000000000aa"
export const entry = (n: number, over: Record<string, unknown> = {}) => ({
  id: `10000000-0000-4000-8000-${String(n).padStart(12, "0")}`,
  occurred_at: `2026-12-08T10:${String(n % 60).padStart(2, "0")}:00Z`,
  domain: "record",
  action: "update",
  subject_type: "record",
  subject_id: SECRET,
  source: "api",
  causation_depth: 0,
  backfilled: false,
  diff_truncated: false,
  diff_nul_escaped: false,
  diff_redacted: false,
  actor_system: "workflow",
  seq: n,
  diff: [{ op: "replace", path: "/state", value: "resolved" }],
  ...over,
})

export interface AuditStub {
  api: NonNullable<StubOptions["api"]>
  ctl: { exports: { query: URLSearchParams; authorization: string | undefined }[]; running: boolean }
}

export function auditApi(): AuditStub {
  const ctl: AuditStub["ctl"] = { exports: [], running: false }
  const page1 = { items: [entry(3), entry(2, { diff_redacted: true, diff: [{ op: "replace", path: "/secret", value: { redacted: "mask" } }] })], next_page_token: "p2" }
  const page2 = { items: [entry(1, { domain: "config", action: "publish", subject_type: "entity_definition", diff: [{ op: "add", path: "/properties/site", value: { type: "string" } }] })] }
  return {
    ctl,
    api(path, query, req) {
      if (path === "/api/v1/audit/entries" && req.method === "GET") return { status: 200, body: query.get("page_token") === "p2" ? page2 : page1 }
      if (path === "/api/v1/audit/entries:export" && req.method === "GET") {
        ctl.exports.push({ query, authorization: req.headers.authorization })
        if (ctl.running) return { status: 409, body: { type: "urn:nava:problem:export_in_progress", title: "export in progress", status: 409, code: "export_in_progress", detail: "", instance: "urn:nava:request:1" } }
        return { status: 200, body: null, raw: { contentType: query.get("format") === "csv" ? "text/csv" : "application/x-ndjson", text: `{"type":"header"}\n{"type":"trailer"}\n` } }
      }
      return undefined
    },
  }
}
