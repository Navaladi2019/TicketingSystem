// Fixtures for the access draft mock: groups, the two admins and the canned AI answers.
// Shapes are ADR-012-A1 (types.ts). Counts are invented: the real dry run folds the planner (A1-9).
import type { Admin, DraftChange, EvaluateResponse, GroupRef, AccessDocument, AccessMask, DraftQuestion } from "./types"

export const PRIYA: Admin = { id: "a-priya", name: "Priya Nair" }
export const SAM: Admin = { id: "a-sam", name: "Sam Okafor" }

export const GROUPS: GroupRef[] = [
  { id: "g-underwriting", name: "Underwriting", path: "/underwriting" },
  { id: "g-senior-uw", name: "Senior_Underwriting", path: "/underwriting/senior" },
  { id: "g-hr-people", name: "HR", path: "/people/hr" },
  { id: "g-hr-payroll", name: "HR", path: "/finance/hr-payroll" },
  { id: "g-support", name: "Support", path: "/support" },
]

export const FIXTURE_NAMES = ["widening", "narrowing", "questions", "ai_output_invalid", "ai_disabled", "second_approval_required"] as const
export type FixtureName = (typeof FIXTURE_NAMES)[number]

export interface Canned {
  document: AccessDocument
  masks: AccessMask[]
  changes: DraftChange[]
  evaluate: EvaluateResponse
}

const reach = (kind: "all" | "conditional" | "none", principals: number) => ({ kind, principals })

/** Widening: transition(approved) goes from 8 to 42 people. Needs a second admin. */
export const WIDENING: Canned = {
  document: {
    format: 1,
    policies: [
      { name: "underwriter_read", ops: ["read", "write", "internal"], when: { member_of: ["g-underwriting"] }, fields: ["amount", "status"] },
      { name: "senior_approve_high", ops: ["transition"], to: ["approved"], when: { all: [{ member_of: ["g-underwriting"] }, { cmp: { field: "amount", op: "gt", value: 50000 } }] } },
    ],
  },
  masks: [{ field: "annual_income", read: ["g-underwriting"], write: ["g-underwriting"] }],
  changes: [
    { kind: "policy", action: "added", name: "underwriter_read", summary: "Underwriting can read, write and see internal notes" },
    { kind: "policy", action: "changed", name: "senior_approve_high", summary: "Underwriting, not only senior underwriters, may approve above 50000" },
    { kind: "mask", action: "added", name: "annual_income", summary: "Only Underwriting reads or writes annual_income" },
  ],
  evaluate: {
    problems: [],
    classification: "widening",
    impact: {
      principals: 1840,
      approximate: false,
      ops: [
        { op: "read", before: reach("conditional", 14), after: reach("conditional", 212) },
        { op: "transition", to: "approved", before: reach("conditional", 8), after: reach("conditional", 42) },
      ],
      masks: [{ field: "annual_income", before: 14, after: 14 }],
    },
  },
}

/** Narrowing: read goes from 1,840 people to 14. Publishes directly. */
export const NARROWING: Canned = {
  document: {
    format: 1,
    policies: [{ name: "underwriter_read", ops: ["read", "write"], when: { all: [{ member_of: ["g-underwriting"] }, { cmp: { field: "amount", op: "gte", value: 0 } }] } }],
  },
  masks: [{ field: "annual_income", read: ["g-underwriting"], write: ["g-underwriting"] }],
  changes: [
    { kind: "policy", action: "changed", name: "underwriter_read", summary: "Read is limited to Underwriting" },
    { kind: "mask", action: "added", name: "annual_income", summary: "Only Underwriting reads or writes annual_income" },
  ],
  evaluate: {
    problems: [],
    classification: "narrowing",
    impact: {
      principals: 1840,
      approximate: false,
      ops: [{ op: "read", before: reach("all", 1840), after: reach("conditional", 14) }],
      masks: [{ field: "annual_income", before: 1840, after: 14 }],
    },
  },
}

/** The ambiguous phrase from A1-5: two tenant groups are called HR. */
export const HR_QUESTION: DraftQuestion = { id: "q-hr", phrase: "HR", choices: GROUPS.filter((g) => g.name === "HR") }

export function hrDocument(groupId: string): Canned {
  return {
    document: { format: 1, policies: [{ name: "hr_read_salary", ops: ["read"], when: { member_of: [groupId] } }] },
    masks: [{ field: "salary", read: [groupId], write: [groupId] }],
    changes: [
      { kind: "policy", action: "added", name: "hr_read_salary", summary: "HR can read" },
      { kind: "mask", action: "added", name: "salary", summary: "Only HR reads or writes salary" },
    ],
    evaluate: {
      problems: [],
      classification: "widening",
      impact: { principals: 1840, approximate: false, ops: [{ op: "read", before: reach("none", 0), after: reach("conditional", 9) }], masks: [{ field: "salary", before: 1840, after: 9 }] },
    },
  }
}
