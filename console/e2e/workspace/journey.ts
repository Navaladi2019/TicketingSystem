// The CI-C8 fulfiller journey (ADR-013 D8, TICK-1385): queue -> ticket -> assign to me -> move to a group (when the
// caller has two) -> work note -> resolve -> queue. Run on the stub by workspace-ticket-stub.spec.ts (three engines, the
// console job) and on the real stack by workspace-stack.spec.ts (the cross-role journey, three engines, the console_e2e
// stack case; TICK-1616). The S48 kit (s48-kit.spec.ts) uses its helpers. Axe (CI-C7) at every state.
import { expect, type Page } from "@playwright/test"

import type { Guard } from "../guards/fixture.ts"

/** The number of PATCHes the browser sent to a record. */
export function countPatches(page: Page): () => number {
  let n = 0
  page.on("request", (r) => {
    if (r.method() === "PATCH" && /^\/api\/v1\/records\/[^/]+\/[^/]+$/.test(new URL(r.url()).pathname)) n++
  })
  return () => n
}

/**
 * Axe on the ticket page, skipped in Firefox only: the same Firefox crash as the portal's request view
 * (e2e/portal/journey.ts requestViewA11y) happens once a comment textarea has had focus.
 */
export async function ticketA11y(guard: Guard, page: Page, label: string) {
  if (page.context().browser()?.browserType().name() === "firefox") return
  await guard.a11y(page, label)
}

export interface FulfillerJourney {
  guard: Guard
  /** The ticket to work: its number as the queue lists it. */
  number: string
  note: string
  reply: string
  /** Opens the console as the fulfiller and waits for the account menu. */
  signIn: (page: Page) => Promise<void>
  /** Where the console is (default: the page's base URL). */
  base?: string
}

export async function fulfillerJourney({ guard, number, note, reply, signIn, base = "" }: FulfillerJourney) {
  const { page } = guard
  const patches = countPatches(page)
  await signIn(page)
  // Only when sign-in landed elsewhere: loading /workspace again cancels its fetches mid-flight, and WebKit reports a
  // cancelled fetch as an uncaught "due to access control checks" page error, which the guard rightly fails on.
  if (new URL(page.url()).pathname !== "/workspace") await page.goto(`${base}/workspace`)
  await expect(page.getByTestId("queue-table")).toBeVisible()
  await ticketA11y(guard, page, "workspace: queue") // same document as the ticket: see ticketA11y
  await page.getByRole("link", { name: `Open ${number}` }).click()
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await expect(page.getByTestId("ticket-view").getByRole("heading", { level: 1 })).toBeVisible()
  await ticketA11y(guard, page, "ticket: default")

  // Assign to me: one PATCH, then the button is gone and the name is on the page.
  await page.getByRole("button", { name: "Assign to me" }).click()
  await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
  await expect(page.getByRole("button", { name: "Assign to me" })).toHaveCount(0)
  expect(patches(), "assign to me saves once").toBe(1)

  // Move to one of my groups: only when the caller has another group to move to.
  // Firefox (Playwright 1.65.2, Windows) crashes the page some moments after a <select> is read or changed (inputValue,
  // selectOption), as it does for axe after a textarea (e2e/portal/journey.ts): the group move runs in Chromium and
  // WebKit, and in the component tests.
  const firefox = page.context().browser()?.browserType().name() === "firefox"
  const group = page.getByLabel("Group", { exact: true })
  const options = firefox ? [] : await group.locator("option:not([disabled])").evaluateAll((os) => os.map((o) => (o as HTMLOptionElement).value))
  // (Not `inputValue()`: it crashes Firefox on a select, Playwright 1.65.2.) A value the select does not hold now is another group.
  let other: string | undefined
  for (const v of options) {
    if (await expect(group).not.toHaveValue(v, { timeout: 1_000 }).then(() => true, () => false)) {
      other = v
      break
    }
  }
  if (other) {
    await group.selectOption(other)
    await expect(group).toHaveValue(other)
    expect(patches(), "move to a group saves once").toBe(2)
  }
  const before = patches()

  // A work note, then a public reply (separate).
  await page.getByLabel("Work note", { exact: true }).click() // (not check(): it crashes Firefox here)
  await page.getByLabel("Write a work note").fill(note)
  await ticketA11y(guard, page, "ticket: work note")
  await page.getByRole("button", { name: "Add work note" }).click()
  await expect(page.getByTestId("ticket-conversation")).toContainText(note)
  // Filtered to this note and this reply: on the real stack the ticket already holds the requester's public comment.
  await expect(page.getByTestId("ticket-conversation").locator('[data-visibility="internal"]').filter({ hasText: note })).toContainText("Work note · team only")
  await page.getByLabel("Public reply", { exact: true }).click()
  await page.getByLabel("Write a reply").fill(reply)
  await page.getByRole("button", { name: "Send reply" }).click()
  await expect(page.getByTestId("ticket-conversation").locator('[data-visibility="public"]').filter({ hasText: reply })).toHaveCount(1)

  // History, with names (never a bare id).
  await page.getByRole("tab", { name: "History" }).click()
  await expect(page.getByTestId("ticket-history")).toContainText("changed")
  await expect(page.getByTestId("ticket-history")).not.toContainText(/\bUser [0-9a-f]{8}\b/)
  await ticketA11y(guard, page, "ticket: history")
  await page.getByRole("tab", { name: "Conversation" }).click()

  // Resolve: the message goes first, then the state.
  await page.getByRole("button", { name: "Resolve", exact: true }).click()
  await expect(page.getByTestId("resolve-dialog")).toBeVisible()
  await ticketA11y(guard, page, "ticket: resolve dialog")
  await page.getByLabel("Message to the requester").fill("Fixed, please confirm.")
  await page.getByRole("button", { name: "Resolve ticket" }).dblclick() // a double click: one PATCH
  await expect(page.getByTestId("resolve-dialog")).toHaveCount(0)
  await expect(page.getByTestId("ticket-toast")).toContainText("resolved")
  expect(patches() - before, "resolve saves once").toBe(1)
  await expect(page.getByTestId("ticket-view")).toContainText("resolved")
  await ticketA11y(guard, page, "ticket: resolved")

  // Back to the queue: the open-states queue no longer lists it.
  await page.getByRole("link", { name: "Back to the queue" }).click()
  await expect(page.getByTestId("queue-table")).toBeVisible()
  await expect(page.getByRole("link", { name: `Open ${number}` })).toHaveCount(0)
  await guard.storage(page, "fulfiller journey end")
}
