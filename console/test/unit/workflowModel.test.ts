import { readdirSync, readFileSync } from "node:fs"
import { describe, expect, it } from "vitest"

import {
  allowedTargets,
  canInsert,
  connect,
  insertStep,
  isLocked,
  literalNumber,
  literalText,
  moveStep,
  newHistory,
  outline,
  push,
  plainText, readBody,
  redo,
  removalTargets,
  removeStep,
  undo,
  writeBody,
  type OutlineItem,
  type WorkflowBody,
} from "../../src/drafts/workflows/model"

// The engine's own fixture shape (internal/workflow/def/testdata/fixture-v2.json), plus a property the console
// does not know, which must survive.
const FIXTURE = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"cool_off","steps":[{"key":"cool_off","type":"timer","duration":"PT5S","next":"is_high"},{"key":"is_high","type":"condition","field":"/priority","op":"eq","value":"critical","then":"await_approval","else":"done"},{"key":"await_approval","type":"wait_signal","name":"approve","timeout":"P1D","on_timeout":"done","next":"mark_approved"},{"key":"mark_approved","type":"update_record","set":{"approved":true},"next":"done","later":{"b":1,"a":2}},{"key":"done","type":"end"}]}`

const body = () => readBody(FIXTURE)
const step = (b: WorkflowBody, key: string) => b.steps.find((s) => s.key === key)!
const empty = (): WorkflowBody => ({ format: "nava.workflow/v1", trigger: { on: "record.created", entity: "incident" }, start: "", steps: [] })
const START = { from: null, way: "start" }

describe("reading and writing", () => {
  it("a body read and written unchanged stays the same, unknown properties and key order included", () => {
    expect(writeBody(body())).toBe(FIXTURE)
  })

  it("refuses another format", () => {
    expect(() => readBody(`{"format":"nava.workflow/v2","steps":[]}`)).toThrow()
  })

  it("an edit changes only what it edits, and not the body it was given", () => {
    const b = body()
    const next = connect(b, { from: "is_high", way: "else" }, "mark_approved")!
    expect(writeBody(b)).toBe(FIXTURE)
    expect(writeBody(next)).toBe(FIXTURE.replace(`"else":"done"`, `"else":"mark_approved"`))
  })
})

describe("loops", () => {
  it("refuses a way out to the step itself or to a step before it", () => {
    expect(connect(body(), { from: "mark_approved", way: "next" }, "cool_off")).toBeNull()
    expect(connect(body(), { from: "is_high", way: "then" }, "is_high")).toBeNull()
  })

  it("never offers a target that would make a loop", () => {
    expect(allowedTargets(body(), { from: "await_approval", way: "next" })).toEqual(["mark_approved", "done"])
  })

  it("refuses an unknown target", () => {
    expect(connect(body(), START, "nowhere")).toBeNull()
  })
})

describe("adding", () => {
  it("the first step starts the workflow; its ways out are left open", () => {
    const r = insertStep(empty(), {}, START, "condition")!
    expect(r.key).toBe("step_1")
    expect(r.body.start).toBe("step_1")
    expect(r.body.steps).toEqual([{ key: "step_1", type: "condition" }])
  })

  it("a step put on a line sends every way out to the step the line led to", () => {
    const r = insertStep(body(), {}, { from: "cool_off", way: "next" }, "condition")!
    expect(step(r.body, "cool_off").next).toBe(r.key)
    expect(step(r.body, r.key)).toEqual({ key: r.key, type: "condition", then: "is_high", else: "is_high" })
  })

  it("an End is refused where it would cut the next step off, and allowed where another path reaches it", () => {
    expect(canInsert(body(), { from: "cool_off", way: "next" }, "end")).toBe(false)
    expect(canInsert(body(), { from: "is_high", way: "else" }, "end")).toBe(true)
  })

  it("stops at 200 steps", () => {
    let b = empty()
    for (let i = 0; i < 200; i++) b = insertStep(b, {}, START, "timer")!.body
    expect(b.steps).toHaveLength(200)
    expect(insertStep(b, {}, START, "timer")).toBeNull()
  })

  it("never reuses a key that still has a label", () => {
    expect(insertStep(empty(), { step_4: "Old" }, START, "timer")!.key).toBe("step_5")
  })
})

describe("removing and moving", () => {
  it("sends every path that led to the removed step to the chosen one", () => {
    const next = removeStep(body(), "await_approval", "mark_approved")!
    expect(step(next, "is_high").then).toBe("mark_approved")
    expect(next.steps.map((s) => s.key)).not.toContain("await_approval")
  })

  it("can leave the paths open, and moves the start", () => {
    const next = removeStep(body(), "cool_off", undefined)!
    expect(next.start).toBe("")
  })

  it("offers no replacement that would make a loop", () => {
    expect(removalTargets(body(), "await_approval")).toEqual(["mark_approved", "done"])
    expect(removeStep(body(), "await_approval", "is_high")).toBeNull()
  })

  it("moves a step onto another line, and refuses a move that makes a loop", () => {
    const moved = moveStep(body(), "cool_off", { from: "mark_approved", way: "next" })!
    expect(moved.start).toBe("is_high")
    expect(step(moved, "mark_approved").next).toBe("cool_off")
    expect(step(moved, "cool_off").next).toBe("done")
    expect(moveStep(body(), "is_high", { from: "is_high", way: "then" })).toBeNull()
  })
})

describe("undo and redo", () => {
  it("walks back and forward, and a new change drops the redo", () => {
    let h = newHistory("a")
    h = push(h, "b")
    h = push(h, "c")
    expect(undo(h).present).toBe("b")
    expect(redo(undo(h)).present).toBe("c")
    expect(push(undo(h), "d").future).toEqual([])
    expect(undo(undo(undo(h))).present).toBe("a")
  })

  it("typing one name is one step back", () => {
    let h = newHistory("")
    h = push(h, "W", "name:step_1")
    h = push(h, "Wa", "name:step_1")
    expect(undo(h).present).toBe("")
  })
})

describe("outline", () => {
  const flat = (items: OutlineItem[], depth = 0): string[] =>
    items.flatMap((i) => {
      const pad = "  ".repeat(depth)
      if (i.kind === "continue") return [`${pad}-> ${i.key}`]
      if (i.kind === "empty") return [`${pad}(open)`]
      return [`${pad}${i.key}`, ...i.groups.flatMap((g) => [`${pad} [${g.ref.way}]`, ...flat(g.items, depth + 1)])]
    })

  it("is depth first, one group per way out, each step once", () => {
    expect(flat(outline(body()).items)).toEqual([
      "cool_off",
      " [next]",
      "  is_high",
      "   [then]",
      "    await_approval",
      "     [next]",
      "      mark_approved",
      "      done",
      "     [on_timeout]",
      "      -> done",
      "   [else]",
      "    -> done",
    ])
    expect(outline(body()).loose).toEqual([])
  })

  it("lists the steps nothing leads to", () => {
    const b = removeStep(body(), "cool_off", undefined)!
    expect(outline(b).items.map((i) => i.kind)).toEqual(["empty"])
    expect(flat(outline(b).loose)[0]).toBe("is_high")
  })
})

// The engine compares long integers and decimals exactly, so a number is written back as it was read.
describe("numbers", () => {
  const withValue = (n: string) => FIXTURE.replace('"value":"critical"', '"value":' + n)

  it.each(["9007199254740993", "0.12345678901234567890", "1e400", "-0", "1.0", "[9007199254740993,-1.50E+3]"])("keeps %s as written", (n) => {
    expect(writeBody(readBody(withValue(n)))).toBe(withValue(n))
  })

  it("keeps a number through an edit elsewhere, and leaves digits inside text alone", () => {
    const text = FIXTURE.replace('"value":"critical"', '"value":9007199254740993,"note":"id \\"9007199254740993\\" 1.0"')
    const next = connect(readBody(text), { from: "is_high", way: "else" }, "mark_approved")!
    expect(writeBody(next)).toBe(text.replace('"else":"done"', '"else":"mark_approved"'))
  })

  it("still refuses text that is not JSON", () => {
    expect(() => readBody(FIXTURE.replace('"value":"critical"', '"value":"x",1.50:2'))).toThrow()
  })

  // The engine's own examples. Only the white space between tokens may differ.
  const dir = new URL("../../../internal/configsurface/testdata/fixtures/workflow/", import.meta.url)
  it.each(readdirSync(dir))("reads and writes %s unchanged", (name) => {
    const text = readFileSync(new URL(name, dir), "utf8")
    const compact = text.replace(/("(?:\\.|[^"\\])*")|\s+/g, "$1")
    expect(writeBody(readBody(text))).toBe(compact)
  })
})

describe("a change that changes nothing", () => {
  it("a line dragged to the step it already leads to is not an edit, so redo is kept", () => {
    expect(connect(body(), { from: "is_high", way: "else" }, "done")).toBeNull()
    expect(connect(body(), START, "cool_off")).toBeNull()
  })
})

// TICK-1903: the server stores a body as `json`, so a saved text can hold U+0000 and look like the number mark.
describe("the number mark", () => {
  const wrap = (value: string) => `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"a_b"},"start":"s","steps":[{"key":"s","type":"end","x":${value}}]}`
  it.each([
    ['text that is the mark and a number', '"\\u0000number:5"'],
    ['text that is the mark and a letter', '"\\u0000number:E"'],
    ['the mark at the end of a longer text', '"see \\u0000number:5"'],
    ['the mark in a property name', '{"\\u0000number:5":1}'],
    ['a long number', "9007199254740993"],
    ['text that starts with U+0000', '"\\u0000text:a"'],
  ])("keeps %s as it was written", (_, value) => {
    expect(writeBody(readBody(wrap(value)))).toBe(wrap(value))
  })

  it("shows a number that stands as a step's key without the mark", () => {
    const body = readBody(wrap("1").replace('"key":"s"', '"key":2.0'))
    expect(plainText(body.steps[0]!.key)).toBe("2.0")
  })
})

// TICK-1903 part 5: a step the console may not change keeps the ways out it has; an empty one can be filled.
describe("a read-only step", () => {
  const RULES = [{ type: "condition", read_only_if: ["/policy"] }]
  const POLICY = `{"format":"nava.workflow/v1","trigger":{"on":"record.updated","entity":"incident"},"start":"can_edit","steps":[{"key":"can_edit","type":"condition","policy":{"entity_type":"incident","name":"assignee_edit"},"who":"assignee","op":"write","then":"yes","else":"wait"},{"key":"yes","type":"end"},{"key":"wait","type":"timer","duration":"P1D","next":"no"},{"key":"no","type":"end"}]}`
  const policy = () => readBody(POLICY)
  const THEN = { from: "can_edit", way: "then" }
  const ELSE = { from: "can_edit", way: "else" }

  it("locks a way out that leads to a step, and no other", () => {
    expect(isLocked(policy(), THEN, RULES)).toBe(true)
    expect(isLocked(policy(), { from: "wait", way: "next" }, RULES)).toBe(false)
    expect(isLocked(policy(), START, RULES)).toBe(false)
    expect(isLocked(removeStep(policy(), "yes", undefined)!, THEN, RULES)).toBe(false)
    // The rule is read_only_if, not the step type.
    expect(isLocked(policy(), THEN, [{ type: "condition", read_only_if: [] }])).toBe(false)
  })

  it("connect, insertStep and moveStep leave a filled way out as it is", () => {
    expect(connect(policy(), THEN, "no", RULES)).toBeNull()
    expect(connect(policy(), THEN, undefined, RULES)).toBeNull()
    expect(canInsert(policy(), ELSE, "timer", RULES)).toBe(false)
    expect(insertStep(policy(), {}, ELSE, "timer", {}, RULES)).toBeNull()
    // Onto the locked line, away from behind it, and the read-only step itself.
    expect(moveStep(policy(), "no", THEN, RULES)).toBeNull()
    expect(moveStep(policy(), "wait", { from: "no", way: "next" }, RULES)).toBeNull()
    expect(moveStep(policy(), "can_edit", { from: "wait", way: "next" }, RULES)).toBeNull()
  })

  it("removeStep still changes where it goes, and nothing else; the empty way out can then be filled once", () => {
    const open = removeStep(policy(), "yes", undefined)!
    expect(step(open, "can_edit")).toEqual({ key: "can_edit", type: "condition", policy: { entity_type: "incident", name: "assignee_edit" }, who: "assignee", op: "write", else: "wait" })
    const added = insertStep(open, {}, THEN, "end", {}, RULES)!
    expect(step(added.body, "can_edit").then).toBe(added.key)
    expect(isLocked(added.body, THEN, RULES)).toBe(true)
    expect(connect(open, THEN, "no", RULES)).not.toBeNull()
  })
})

describe("typed text that looks like the mark", () => {
  it("stays text", () => {
    const typed = "\u0000number:56"
    for (const held of [literalText(typed), literalNumber(typed)]) {
      expect(plainText(held)).toBe(typed)
      const b = empty()
      b.steps = [{ key: "a", type: "end", value: held }]
      expect((JSON.parse(writeBody(b)) as WorkflowBody).steps[0]!.value).toBe(typed)
    }
  })
})
