// TICK-1387 item 9: "Copy id" on each comment and history author, in the portal and the workspace.
import { afterEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"

import { axeViolations, fakeApi, ME, rec, renderApp, REQUESTER_TYPE } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

afterEach(() => void vi.restoreAllMocks())

const GRACE = "5c5c5c5c-aaaa-4bbb-8ccc-dddd00000001"
const DANA = "7a7a7a7a-aaaa-4bbb-8ccc-dddd00000002"
const ASSIGNEE = "9e9e9e9e-aaaa-4bbb-8ccc-dddd00000003"
const G1 = "11111111-1111-4111-8111-111111111111"
const ID1 = "00000000-0000-4000-8000-000000000001"

const people = [
  { id: ME.user_id, kind: "user" as const, display_name: "Ada Lovelace" },
  { id: GRACE, kind: "user" as const, display_name: "Grace Hopper" },
  { id: DANA, kind: "user" as const, display_name: "Dana Lee" },
  { id: ASSIGNEE, kind: "user" as const, display_name: "Alan Turing" },
]
const at = "2026-12-01T10:00:00Z"
const comments = [
  { id: "c1", record_id: "r", visibility: "public" as const, body: "Public hello", author_id: GRACE, author_label: null, created_at: at },
  { id: "c2", record_id: "r", visibility: "internal" as const, body: "Secret plan", author_id: DANA, author_label: null, created_at: at },
]
const history = [
  { at: "2026-12-01T12:00:00Z", actor_id: null, actor_label: null, source: "workflow", action: "update" as const, changed: ["/data/priority"], before: { priority: 3 }, after: { priority: 1 } },
  { at: "2026-12-01T11:00:00Z", actor_id: ME.user_id, actor_label: null, source: "api", action: "update" as const, changed: ["/data/assignee"], before: {}, after: { assignee: ASSIGNEE } },
  { at: "2026-12-01T10:30:00Z", actor_id: DANA, actor_label: null, source: "api", action: "create" as const, subject: "comment" as const, changed: [], after: { visibility: "internal" } },
  { at: "2026-12-01T09:00:00Z", actor_id: GRACE, actor_label: null, source: "api", action: "create" as const, changed: [], after: {} },
]
const ticket = { ...rec(1, { short_description: "Printer on fire" }), assignment_group: { id: G1, removed: false } }

const clipboard = () => vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue()
const rows = (testid: string) => Array.from(document.querySelectorAll<HTMLElement>(`[data-testid="${testid}"] li`))
const copyButtons = (testid: string) => Array.from(document.querySelectorAll<HTMLButtonElement>(`[data-testid="${testid}"] button[aria-label^="Copy id"]`))
const names = (testid: string) => copyButtons(testid).map((b) => b.getAttribute("aria-label"))
const button = (testid: string, name: string) => page.getByTestId(testid).getByRole("button", { name: `Copy id of ${name}`, exact: true })
const said = (b: Element) => b.parentElement!.querySelector('[role="status"]')!.textContent

/** Tab until `target` has focus: the button is reachable without a pointer. */
async function tabTo(target: Element) {
  for (let i = 0; i < 60 && document.activeElement !== target; i++) await userEvent.tab()
  expect(document.activeElement).toBe(target)
}

/** By mouse, then by keyboard alone (Enter and Space): each copies the full id and says so. */
async function copies(testid: string, name: string, id: string, write: ReturnType<typeof clipboard>) {
  const target = button(testid, name)
  await expect.element(target).toBeVisible()
  const el = target.element()
  expect(said(el)).toBe("")
  write.mockClear()
  await target.click()
  await expect.poll(() => said(el)).toBe("Copied")
  expect(write.mock.calls).toEqual([[id]])
  ;(document.activeElement as HTMLElement | null)?.blur()
  await tabTo(el)
  await userEvent.keyboard("{Enter}")
  await expect.poll(() => write.mock.calls.length).toBe(2)
  await userEvent.keyboard(" ")
  await expect.poll(() => write.mock.calls.length).toBe(3)
  expect(write.mock.calls).toEqual([[id], [id], [id]])
}

async function portal() {
  const { api } = fakeApi({ me: { group_paths: [{ id: "g", path: "/requesters" }] }, types: [REQUESTER_TYPE], records: [ticket], principals: people, comments, history })
  await renderApp(api, `/portal/requests/incident/${ID1}`)
  await expect.element(button("request-comments", "Grace Hopper")).toBeVisible()
}

async function workspace(tab: "Conversation" | "History") {
  const { api } = fakeApi({ me: { groups: [G1], group_paths: [{ id: G1, path: "/service-desk" }] }, records: [ticket], principals: people, comments, history })
  await renderApp(api, `/workspace/tickets/incident/${ID1}`)
  await expect.element(page.getByTestId("ticket-view")).toBeVisible()
  if (tab === "History") await page.getByRole("tab", { name: "History" }).click()
}

describe("Copy id", () => {
  it("portal comments: copies the author's full id, by mouse and keyboard", async () => {
    const write = clipboard()
    await portal()
    expect(names("request-comments")).toEqual(["Copy id of Grace Hopper"]) // the work note is never drawn here
    await copies("request-comments", "Grace Hopper", GRACE, write)
  })

  it("portal history: copies the actor's full id; the system entry has no button", async () => {
    const write = clipboard()
    await portal()
    await expect.element(button("request-history", "Ada Lovelace")).toBeVisible()
    expect(names("request-history")).toEqual(["Copy id of Ada Lovelace", "Copy id of Grace Hopper"])
    expect(rows("request-history")[0]!.textContent).toContain("system")
    expect(rows("request-history")[0]!.querySelector("button")).toBeNull()
    await copies("request-history", "Ada Lovelace", ME.user_id, write)
    expect(await axeViolations()).toEqual([])
  })

  it("workspace conversation: copies the author's full id, on work notes too", async () => {
    const write = clipboard()
    await workspace("Conversation")
    await expect.element(button("ticket-conversation", "Dana Lee")).toBeVisible()
    expect(names("ticket-conversation")).toEqual(["Copy id of Grace Hopper", "Copy id of Dana Lee"])
    await copies("ticket-conversation", "Grace Hopper", GRACE, write)
    await copies("ticket-conversation", "Dana Lee", DANA, write)
    expect(await axeViolations()).toEqual([])
  })

  it("workspace history: copies the actor's full id, on comment entries too; none for the system or a person in a changed value", async () => {
    const write = clipboard()
    await workspace("History")
    await expect.element(button("ticket-history", "Dana Lee")).toBeVisible()
    await expect.poll(() => document.querySelector('[data-testid="ticket-history"]')!.textContent).toContain("Alan Turing")
    expect(names("ticket-history")).toEqual(["Copy id of Ada Lovelace", "Copy id of Dana Lee", "Copy id of Grace Hopper"])
    await copies("ticket-history", "Ada Lovelace", ME.user_id, write)
    await copies("ticket-history", "Dana Lee", DANA, write)
    expect(await axeViolations()).toEqual([])
  })

  it("a refused clipboard write says so and never says Copied; a later success does", async () => {
    const write = clipboard().mockRejectedValueOnce(new DOMException("denied", "NotAllowedError"))
    await portal()
    const target = button("request-comments", "Grace Hopper")
    await target.click()
    const el = target.element()
    await expect.poll(() => said(el)).toBe("Could not copy id")
    expect(document.body.textContent).not.toContain("Copied")
    await target.click()
    await expect.poll(() => said(el)).toBe("Copied")
    expect(write).toHaveBeenCalledTimes(2)
  })

  it("says nothing until the write has succeeded", async () => {
    let done!: () => void
    clipboard().mockImplementation(() => new Promise<void>((resolve) => (done = resolve)))
    await portal()
    const target = button("request-comments", "Grace Hopper")
    await target.click()
    const el = target.element()
    expect(said(el)).toBe("")
    done()
    await expect.poll(() => said(el)).toBe("Copied")
  })

  it("without a clipboard (an insecure context) it says it couldn't copy", async () => {
    vi.spyOn(navigator, "clipboard", "get").mockReturnValue(undefined as unknown as Clipboard)
    await portal()
    const target = button("request-comments", "Grace Hopper")
    await target.click()
    await expect.poll(() => said(target.element())).toBe("Clipboard is not available")
    expect(document.body.textContent).not.toContain("Copied")
  })

  it("two quick clicks with the writes finishing out of order: the last click's result shows", async () => {
    const finish: Array<(ok: boolean) => void> = []
    clipboard().mockImplementation(() => new Promise<void>((resolve, reject) => finish.push((ok) => (ok ? resolve() : reject(new Error("late"))))))
    await portal()
    const target = button("request-comments", "Grace Hopper")
    await target.click()
    await target.click()
    await expect.poll(() => finish.length).toBe(2)
    finish[1]!(true) // the second write succeeds first
    await expect.poll(() => said(target.element())).toBe("Copied")
    finish[0]!(false) // the first, slower write fails afterwards: it must not replace the result
    await new Promise((r) => setTimeout(r, 100))
    expect(said(target.element())).toBe("Copied")
  })

  it("history: the button follows the actor's name, before the rest of the sentence", async () => {
    await portal()
    await expect.element(button("request-history", "Ada Lovelace")).toBeVisible()
    const first = rows("request-history")[1]!
    expect(first.textContent).toMatch(/^Ada Lovelace.*changed Assignee/)
    expect(first.firstElementChild!.tagName).toBe("SPAN")
    expect(first.children[1]!.querySelector("button")).not.toBeNull()
  })
})
