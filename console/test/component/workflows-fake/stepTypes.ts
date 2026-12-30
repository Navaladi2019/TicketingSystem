// The sample data for `GET /workflow-step-types`, written from "Contract: the form description" of TICK-1881:
// all six forms and all nine controls. Only ./mock.ts and the tests import it.
import type { Control, StepType } from "~/admin/workflows/client"

const OPERATORS = [
  { value: "eq", label: "equals" },
  { value: "ne", label: "does not equal" },
  { value: "in", label: "is one of" },
]
const field: Control = { control: "record_field", path: "/field", label: "Field", required: true }
const operator: Control = { control: "choice", path: "/op", label: "Operator", required: true, options: OPERATORS }
const value: Control = { control: "record_value", path: "/value", label: "Value", field_path: "/field", many_if: { path: "/op", equals: "in" }, required: true }
const step = (path: string, label: string): Control => ({ control: "step", path, label, required: true })
const duration = (path: string, label: string): Control => ({ control: "duration", path, label, required: true, min_seconds: 1, max_seconds: 2_592_000, help: "Between 1 second and 30 days" })

export const STEP_TYPES: StepType[] = [
  {
    type: "condition",
    label: "Condition",
    description: "Go one of two ways",
    defaults: { op: "eq" },
    ways_out: [
      { path: "/then", exit: "then", label: "If yes", required: true },
      { path: "/else", exit: "else", label: "If no", required: true },
    ],
    form: [field, operator, value, step("/then", "If yes, go to"), step("/else", "If no, go to")],
    read_only_if: ["/policy"],
  },
  {
    type: "branch",
    label: "Branch",
    description: "Go to the first case that matches.",
    defaults: { cases: [{ op: "eq" }] },
    ways_out: [
      { path: "/cases/*/next", exit: "case", label: "Case {n}", required: true },
      { path: "/default", exit: "default", label: "Otherwise", required: true },
    ],
    form: [
      { control: "list", path: "/cases", label: "Cases", item_label: "Case {n}", add_label: "Add case", min: 1, max: 50, items: [field, operator, value, step("/next", "Go to")] },
      step("/default", "Otherwise, go to"),
    ],
    read_only_if: [],
  },
  {
    type: "timer",
    label: "Timer",
    description: "Wait for a set time",
    defaults: { duration: "P1D" },
    ways_out: [{ path: "/next", exit: "next", label: "When the time is up", required: true }],
    form: [duration("/duration", "Wait for"), step("/next", "When the time is up, go to")],
    read_only_if: [],
  },
  {
    type: "wait_signal",
    label: "Wait for an event",
    description: "Wait until something happens",
    defaults: { timeout: "P1D" },
    ways_out: [
      { path: "/next", exit: "next", label: "When the event arrives", required: true },
      { path: "/on_timeout", exit: "on_timeout", label: "When the time is up", required: true },
    ],
    form: [
      { control: "key", path: "/name", label: "Event name", required: true, pattern: "^[a-z][a-z0-9_]{0,39}$" },
      duration("/timeout", "Time limit"),
      step("/next", "When the event arrives, go to"),
      step("/on_timeout", "When the time is up, go to"),
    ],
    read_only_if: [],
  },
  {
    type: "update_record",
    label: "Update record",
    description: "Change fields on the record",
    defaults: {},
    ways_out: [
      { path: "/next", exit: "next", label: "Next", required: true },
      { path: "/on_rejected", exit: "on_rejected", label: "If the change is refused", required: false },
    ],
    form: [
      { control: "field_values", path: "/set", label: "Fields to set", add_label: "Add field", min: 1, max: 100, required: true },
      step("/next", "Next, go to"),
      { control: "step", path: "/on_rejected", label: "If the change is refused, go to", help: "If this isn't set, a refused change fails the run." },
    ],
    read_only_if: [],
  },
  {
    type: "end",
    label: "End",
    description: "Finish the workflow",
    defaults: {},
    ways_out: [],
    form: [{ control: "result", path: "/result", label: "Result", pattern: "^[a-z][a-z0-9_]{0,39}$", help: "Shown on the ticket and the run page to people who can see it." }],
    read_only_if: [],
  },
]
