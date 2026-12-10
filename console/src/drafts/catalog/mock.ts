// The mock CatalogClient: in-memory fixtures, nothing stored in the browser (ADR-013 D3, D5).
import type { CatalogAdvisory, CatalogField, CatalogType, CatalogValues, IntakeSuggestion } from "../provisional"
import type { CatalogClient } from "./client"

const f = (key: string, kind: CatalogField["kind"], required: boolean, extra: Partial<CatalogField> = {}): CatalogField => ({ key, kind, required, ...extra })

const TYPES: CatalogType[] = [
  {
    key: "incident",
    name: "Incident",
    prefix: "INC",
    description: "Outage, hardware, network",
    group: "IT",
    schema_version: 3,
    sla: "~2h SLA",
    routing: { team: "Network Operations (London)", first_response: "2h first response", target: "8h target", policy: "incident_v2" },
    sections: [
      { id: "summary", fields: [f("summary", "text", true), f("urgency", "urgency", true, { options: ["low", "medium", "high", "critical"] }), f("category", "select", true, { options: ["Network", "Hardware", "Software"] }), f("subcategory", "select", false, { options: ["Corporate Wi-Fi / 802.1X", "VPN", "Printer"] }), f("site", "select", true, { options: ["London — Floor 3", "London — Floor 1", "Remote"] }), f("asset", "text", false)] },
      { id: "details", fields: [f("description", "textarea", true), f("related", "related", false), f("secret", "secret", false, { write_only: true })] },
    ],
  },
  {
    key: "access_request",
    name: "Access request",
    prefix: "ACC",
    description: "App roles, VPN, shared drives",
    group: "IT",
    schema_version: 2,
    sla: "~4h",
    routing: { team: "Identity & Access", first_response: "4h first response", target: "1d target", policy: "access_v1" },
    sections: [
      { id: "summary", fields: [f("summary", "text", true), f("urgency", "urgency", true, { options: ["low", "medium", "high", "critical"] }), f("category", "select", true, { options: ["VPN", "Shared drive", "Application role"] })] },
      { id: "details", fields: [f("description", "textarea", true)] },
    ],
  },
  {
    key: "loan_application",
    name: "Loan application",
    prefix: "LOAN",
    description: "Credit, underwriting, 2nd approval",
    group: "Finance",
    schema_version: 4,
    sla: "2d",
    routing: { team: "Retail Lending", first_response: "1d first response", target: "2d target", policy: "loan_v3" },
    sections: [
      { id: "summary", fields: [f("summary", "text", true), f("urgency", "urgency", true, { options: ["low", "medium", "high", "critical"] }), f("category", "select", true, { options: ["Home equity", "Personal", "Auto"] })] },
      { id: "details", fields: [f("description", "textarea", true)] },
    ],
  },
  {
    key: "pf_withdrawal",
    name: "PF withdrawal",
    prefix: "PFW",
    description: "Advances & final settlement",
    group: "Finance",
    schema_version: 1,
    sla: "3d",
    routing: { team: "Provident Fund Desk", first_response: "1d first response", target: "3d target", policy: "pfw_v1" },
    sections: [{ id: "summary", fields: [f("summary", "text", true), f("urgency", "urgency", true, { options: ["low", "medium", "high", "critical"] }), f("description", "textarea", true)] }],
  },
  {
    key: "visa_application",
    name: "Visa application",
    prefix: "VISA",
    description: "Consular & travel intake",
    group: "Gov",
    schema_version: 2,
    sla: "5d",
    routing: { team: "Global Mobility", first_response: "2d first response", target: "5d target", policy: "visa_v2" },
    sections: [{ id: "summary", fields: [f("summary", "text", true), f("urgency", "urgency", true, { options: ["low", "medium", "high", "critical"] }), f("description", "textarea", true)] }],
  },
  {
    key: "government_permit",
    name: "Government permit",
    prefix: "GOV",
    description: "Permits, licences & certificates",
    group: "Gov",
    schema_version: 1,
    sla: "5d",
    routing: { team: "Compliance", first_response: "2d first response", target: "5d target", policy: "permit_v1" },
    sections: [{ id: "summary", fields: [f("summary", "text", true), f("urgency", "urgency", true, { options: ["low", "medium", "high", "critical"] }), f("description", "textarea", true)] }],
  },
]

const ADVISORY: CatalogAdvisory = { number: "INC-0409", text: "London Floor 3 Wi-Fi AP maintenance in progress", eta: "Known issue · Est. 45m", type_key: "incident" }

/** Keyword rules standing in for Epic 25's smart intake. Each returns a type and the values it would pre-fill. */
const RULES: { match: RegExp; out: IntakeSuggestion }[] = [
  { match: /wi-?fi|wifi|vpn|network|outage/i, out: { type_key: "incident", values: { summary: "Wi-Fi is not working", urgency: "high", category: "Network", subcategory: "Corporate Wi-Fi / 802.1X" } } },
  { match: /loan|mortgage|credit/i, out: { type_key: "loan_application", values: { summary: "Home loan enquiry", urgency: "medium", category: "Home equity" } } },
  { match: /access|role|permission|shared drive/i, out: { type_key: "access_request", values: { summary: "Access to a shared resource", urgency: "low", category: "Shared drive" } } },
  { match: /visa|work permit/i, out: { type_key: "visa_application", values: { summary: "Skilled worker visa", urgency: "medium" } } },
  { match: /pf|provident|advance|withdraw/i, out: { type_key: "pf_withdrawal", values: { summary: "PF medical advance", urgency: "medium" } } },
]

export interface MockCatalogOptions {
  delayMs?: number
  /** Make submit, saveDraft or suggest fail, for the error states. */
  fail?: { submit?: boolean; saveDraft?: boolean; suggest?: boolean }
  /** No advisory banner. */
  noAdvisory?: boolean
  drafts?: number
}

/** What the mock recorded, so tests can check that nothing was created by a link or a suggestion. */
export interface MockCatalogCalls {
  submitted: { typeKey: string; values: CatalogValues; attachments: { name: string; kind: string }[] }[]
  drafts: { typeKey: string; values: CatalogValues }[]
  links: string[]
}

export function createMockCatalogClient(opts: MockCatalogOptions = {}): CatalogClient & { calls: MockCatalogCalls } {
  const wait = () => (opts.delayMs ? new Promise((r) => setTimeout(r, opts.delayMs)) : Promise.resolve())
  const calls: MockCatalogCalls = { submitted: [], drafts: [], links: [] }
  let draftCount = opts.drafts ?? 1
  let seq = 4100
  return {
    calls,
    async types() {
      await wait()
      return structuredClone(TYPES)
    },
    async advisory() {
      await wait()
      return opts.noAdvisory ? null : { ...ADVISORY }
    },
    async draftCount() {
      await wait()
      return draftCount
    },
    async suggest(text) {
      await wait()
      if (opts.fail?.suggest) throw new Error("mock suggest failed")
      const hit = RULES.find((r) => r.match.test(text))
      return hit ? structuredClone(hit.out) : null
    },
    async template(typeKey): Promise<CatalogValues> {
      await wait()
      return typeKey === "incident" ? { summary: "Laptop won't connect to office Wi-Fi", urgency: "high", category: "Network", site: "London — Floor 3", description: "Unable to authenticate since 09:15. Certificate prompt loops." } : { summary: "From template", urgency: "medium", description: "From template." }
    },
    async saveDraft(typeKey, values) {
      await wait()
      if (opts.fail?.saveDraft) throw new Error("mock saveDraft failed")
      calls.drafts.push({ typeKey, values: { ...values } })
      draftCount += 1
      return draftCount
    },
    async submit(typeKey, values, attachments) {
      await wait()
      if (opts.fail?.submit) throw new Error("mock submit failed")
      calls.submitted.push({ typeKey, values: { ...values }, attachments: attachments.map((a) => ({ name: a.name, kind: a.kind })) })
      const prefix = TYPES.find((t) => t.key === typeKey)?.prefix ?? "REQ"
      seq += 1
      return { number: `${prefix}-${seq}` }
    },
    async linkToAdvisory(number) {
      await wait()
      calls.links.push(number)
      return { number }
    },
  }
}
