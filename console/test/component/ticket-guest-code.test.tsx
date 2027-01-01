// TICK-1728 (S72, ADR-017-E1 E1-5, E4-5): staff replace a guest's ticket code from the ticket page. One test per row
// of the answer table, who sees the button, the dialog's keyboard rules, and that the code is nowhere after "Done".
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { QueryClient } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { NavaProblem, type NavaClient } from "@nava/sdk"
import { render } from "vitest-browser-react"

import { createAppRouter } from "~/routes/router"
import { expireSession } from "~/auth/session"
import { axeViolations, fakeApi, FULFILLER_TYPE, ME, Providers, rec, type FakeType } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const G1 = "11111111-1111-4111-8111-111111111111"
const GUEST = "6d6d6d6d-aaaa-4bbb-8ccc-dddd00000002"
const fulfiller = { me: { groups: [G1], group_paths: [{ id: G1, path: "/service-desk" }] } }
const guest = { id: GUEST, kind: "user" as const, display_name: "Guest", guest: true }
const ticket = () => ({ ...rec(1, { short_description: "Wi-Fi keeps dropping", requester: GUEST }), assignment_group: { id: G1, removed: false } })
const URL1 = "/workspace/tickets/incident/00000000-0000-4000-8000-000000000001"
const CODE = "R3VN8CKP6WJA"
const SHOWN = "R3VN-8CKP-6WJA"
const COPIED = "Code copied. Paste it somewhere you'll find it later."
const NOT_COPIED = "We couldn't copy the code. Select it and copy it, or write it down."
const FAILED = "We couldn't replace the code. Try again."

const settle = () => new Promise((r) => setTimeout(r, 400))
const problem = (status: number, code: string) => new NavaProblem({ status, code, title: code, detail: "" })
const button = (name: string) => page.getByRole("button", { name, exact: true })
const dialog = () => page.getByRole("dialog")
const trigger = () => button("Replace ticket code")

const says = (text: string) => expect.poll(() => dialog().element().textContent).toContain(text)

type Answer = NavaProblem | Error | { code: string } | Promise<{ code: string }>

async function open(answers: Answer[] = [{ code: CODE }], over: Parameters<typeof fakeApi>[0] = {}) {
  const made = fakeApi({ ...fulfiller, records: [ticket()], principals: [guest], ...over })
  const keys: string[] = []
  const api: NavaClient = {
    ...made.api,
    guestTickets: {
      ...made.api.guestTickets,
      reissueCode: async (_type, _id, o) => {
        keys.push(o?.idempotencyKey ?? "")
        const answer = answers[Math.min(keys.length, answers.length) - 1]!
        if (answer instanceof Error) throw answer
        return answer
      },
    },
  }
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: [URL1] }), undefined, undefined)
  await render(
    <Providers api={api} queryClient={queryClient}>
      <RouterProvider router={router} />
    </Providers>,
  )
  await expect.element(page.getByRole("heading", { level: 1, name: "Wi-Fi keeps dropping" })).toBeVisible()
  return { ...made, keys, queryClient, router }
}

/** Opens the confirm dialog and presses "Replace code". */
async function replace() {
  await trigger().click()
  await button("Replace code").click()
}

describe("Replace ticket code: who sees the button", () => {
  it("shows it under a guest requester, with no accessibility violations", async () => {
    await open()
    await expect.element(trigger()).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  const absent = async (over: Parameters<typeof fakeApi>[0]) => {
    const { calls } = await open([], over)
    await expect.poll(() => calls.principals.length).toBeGreaterThan(0)
    await settle()
    await expect.element(trigger()).not.toBeInTheDocument()
  }
  it("is absent for a customer", () => absent({ principals: [{ id: GUEST, kind: "user", display_name: "Casey Customer" }] }))
  it("is absent for staff as requester", () => absent({ records: [{ ...ticket(), data: { short_description: "Wi-Fi keeps dropping", requester: ME.user_id } }], principals: [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }] }))
  it("is absent for someone who can't write the ticket", () => {
    const noWrite: FakeType = { ...FULFILLER_TYPE, ops: ["read", "internal"], writable: [] }
    return absent({ types: [noWrite] })
  })
})

describe("Replace ticket code: each answer", () => {
  it("confirm: names the ticket, opens on Cancel, and calls nothing until Replace code", async () => {
    const { keys } = await open()
    await trigger().click()
    await expect.element(dialog()).toHaveAccessibleName("Replace the ticket code for INC0001?")
    await says("The old code stops working at once, and anyone using it is signed out.")
    await says("Check that you're speaking to the guest who raised this ticket.")
    await expect.element(button("Cancel")).toHaveFocus()
    await settle()
    expect(await axeViolations()).toEqual([])
    await button("Cancel").click()
    await expect.element(dialog()).not.toBeInTheDocument()
    await expect.element(trigger()).toHaveFocus()
    expect(keys).toEqual([])
  })

  it("201: shows the code once as three groups of four, opening on Copy code", async () => {
    const { keys } = await open()
    await replace()
    await expect.element(dialog()).toHaveAccessibleName("New ticket code for INC0001")
    await says(SHOWN)
    await says("We can't show this code again after you close this.")
    await expect.element(page.getByRole("img", { name: "R 3 V N, 8 C K P, 6 W J A" })).toBeVisible()
    await expect.element(button("Copy code")).toHaveFocus()
    expect(keys).toHaveLength(1)
    expect(keys[0]).not.toBe("")
    await settle()
    expect(await axeViolations()).toEqual([])
  })

  it("409 guest_ticket_closed: ticket finished", async () => {
    await open([problem(409, "guest_ticket_closed")])
    await replace()
    await expect.element(dialog()).toHaveAccessibleName("This ticket's code can't be replaced")
    await says("INC0001 is finished and hasn't changed for 30 days, or this type of ticket is no longer on the support page. Its ticket code has stopped.")
    await says("If the person has an account on the support page, you can make them the requester instead.")
    await expect.element(button("Close")).toHaveFocus()
    await settle()
    expect(await axeViolations()).toEqual([])
    await button("Close").click()
    await expect.element(trigger()).toHaveFocus()
  })

  it("409 not_a_guest_ticket: not a guest", async () => {
    await open([problem(409, "not_a_guest_ticket")])
    await replace()
    await expect.element(dialog()).toHaveAccessibleName("INC0001 has no ticket code")
    await says("A ticket code opens only the ticket the guest raised. This ticket's requester didn't raise it as a guest, or it has moved to someone's own account.")
    await expect.element(button("Close")).toHaveFocus()
    await settle()
    expect(await axeViolations()).toEqual([])
  })

  it("409 code_already_issued: the code is not shown, and Replace again sends a new key", async () => {
    const { keys } = await open([problem(503, "unavailable"), problem(409, "code_already_issued"), { code: CODE }])
    await replace()
    await button("Replace code").click()
    await expect.element(dialog()).toHaveAccessibleName("The code was replaced, but we can't show it")
    await says("The connection dropped before the new code reached this page. The old code has stopped working.")
    await expect.element(button("Close")).toHaveFocus()
    await settle()
    expect(await axeViolations()).toEqual([])
    await button("Replace again").click()
    await says(SHOWN)
    expect(keys[1]).toBe(keys[0])
    expect(keys[2]).not.toBe(keys[1])
  })

  for (const [status, code] of [[403, "forbidden"], [404, "not_found"]] as const) {
    it(`${status}: can't replace, with Close only, and closing reads the ticket again`, async () => {
      const { calls } = await open([problem(status, code)])
      await replace()
      await expect.element(dialog()).toHaveAccessibleName("You can't replace this ticket's code")
      await says("You may no longer have access to this ticket, or it may have been removed.")
      await expect.element(button("Close")).toHaveFocus()
      await expect.element(page.getByRole("alert")).not.toBeInTheDocument()
      await expect.element(button("Replace code")).not.toBeInTheDocument()
      await expect.element(button("Cancel")).not.toBeInTheDocument()
      await settle()
      expect(await axeViolations()).toEqual([])
      const before = calls.get
      await button("Close").click()
      await expect.element(trigger()).toHaveFocus()
      await expect.poll(() => calls.get).toBeGreaterThan(before)
    })
  }

  // Focus moves to "Close" inside a dialog that is already open, so the button itself carries what happened.
  for (const [what, answers, title, body] of [
    ["ticket finished", [problem(409, "guest_ticket_closed")], "This ticket's code can't be replaced", "Its ticket code has stopped."],
    ["not a guest", [problem(409, "not_a_guest_ticket")], "INC0001 has no ticket code", "A ticket code opens only the ticket the guest raised."],
    ["new code not shown", [problem(409, "code_already_issued")], "The code was replaced, but we can't show it", "The old code has stopped working."],
    ["can't replace", [problem(403, "forbidden")], "You can't replace this ticket's code", "or it may have been removed."],
  ] as const) {
    it(`${what}: Close is described by the title and the text`, async () => {
      await open([...answers])
      await replace()
      await expect.element(button("Close")).toHaveFocus()
      const description = () =>
        (button("Close").element().getAttribute("aria-describedby") ?? "")
          .split(" ")
          .map((id) => document.getElementById(id)?.textContent ?? "")
          .join(" ")
      await expect.poll(description).toContain(title)
      expect(description()).toContain(body)
    })
  }

  it("a second failure is announced again: the error goes while the call runs and comes back", async () => {
    let fail!: (e: Error) => void
    const second = new Promise<{ code: string }>((_, reject) => (fail = reject))
    second.catch(() => {})
    await open([problem(503, "unavailable"), second])
    await replace()
    await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
    await button("Replace code").click()
    await expect.element(page.getByRole("alert")).not.toBeInTheDocument()
    fail(problem(503, "unavailable"))
    await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
    await expect.element(button("Replace code")).toHaveFocus()
  })

  for (const [what, answer] of [
    ["429", problem(429, "rate_limited")],
    ["503", problem(503, "unavailable")],
    ["409 idempotency_in_flight", problem(409, "idempotency_in_flight")],
    ["no network", new TypeError("Failed to fetch")],
  ] as const) {
    it(`${what}: trying again in the dialog sends the same key; after closing, the next press uses a new one`, async () => {
      const { keys } = await open([answer])
      await replace()
      await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
      await expect.element(button("Replace code")).toHaveFocus()
      await button("Replace code").click()
      await expect.poll(() => keys).toHaveLength(2)
      expect(keys[1]).toBe(keys[0])
      await button("Cancel").click()
      await expect.element(dialog()).not.toBeInTheDocument()
      await replace()
      await expect.poll(() => keys).toHaveLength(3)
      expect(keys[2]).not.toBe(keys[0])
      await settle()
      expect(await axeViolations()).toEqual([])
    })
  }

  it("401: hands over to the console's sign-in handling", async () => {
    await open([problem(401, "invalid_token")])
    await replace()
    await expect.poll(() => vi.mocked(expireSession).mock.calls.length).toBeGreaterThan(0)
    await expect.element(page.getByRole("alert")).not.toBeInTheDocument()
  })
})

describe("Replace ticket code: the dialog", () => {
  it("while the call runs, Replace code is busy, Cancel is disabled and Escape does nothing", async () => {
    let answer!: (v: { code: string }) => void
    const { keys } = await open([new Promise<{ code: string }>((r) => (answer = r))])
    await replace()
    await expect.element(button("Cancel")).toBeDisabled()
    await expect.element(button("Replace code")).toHaveAttribute("aria-disabled", "true")
    await expect.element(button("Replace code")).toHaveFocus()
    await userEvent.keyboard("{Enter}")
    await userEvent.keyboard("{Escape}")
    await settle()
    await expect.element(dialog()).toBeVisible()
    expect(keys).toHaveLength(1)
    answer({ code: CODE })
    await says(SHOWN)
  })

  it("Escape and a click outside do nothing on the new code; only Done closes it, and focus returns to the button", async () => {
    await open()
    await replace()
    await says(SHOWN)
    await userEvent.keyboard("{Escape}")
    await userEvent.click(document.body, { position: { x: 5, y: 5 } })
    await settle()
    await says(SHOWN)
    await button("Done").click()
    await expect.element(dialog()).not.toBeInTheDocument()
    await expect.element(trigger()).toHaveFocus()
  })

  it("Escape closes every other dialog and focus returns to the button", async () => {
    await open([problem(409, "not_a_guest_ticket")])
    await replace()
    await expect.element(button("Close")).toBeVisible()
    await userEvent.keyboard("{Escape}")
    await expect.element(dialog()).not.toBeInTheDocument()
    await expect.element(trigger()).toHaveFocus()
  })

  it("works by keyboard alone", async () => {
    await open()
    await expect.element(trigger()).toBeVisible()
    ;(trigger().element() as HTMLElement).focus()
    await userEvent.keyboard("{Enter}")
    await expect.element(button("Cancel")).toHaveFocus()
    await userEvent.keyboard("{Tab}{Enter}")
    await expect.element(button("Copy code")).toHaveFocus()
    await userEvent.keyboard("{Tab}")
    await expect.element(button("Done")).toHaveFocus()
    await userEvent.keyboard("{Enter}")
    await expect.element(trigger()).toHaveFocus()
  })

  it("fits a 320 px window: nothing in the new code dialog is wider than it", async () => {
    await page.viewport(320, 700)
    try {
      await open()
      await replace()
      await says(SHOWN)
      await settle()
      const box = document.querySelector<HTMLElement>('[data-testid="guest-code-dialog"]')!
      expect(box.scrollWidth).toBeLessThanOrEqual(box.clientWidth)
    } finally {
      await page.viewport(1280, 900)
    }
  })

  it("Copy code copies it with its dashes and says so", async () => {
    const write = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue()
    await open()
    await replace()
    await button("Copy code").click()
    await expect.element(page.getByRole("status").filter({ hasText: COPIED })).toBeVisible()
    expect(write).toHaveBeenCalledWith(SHOWN)
    write.mockRestore()
  })

  it("says when the browser refuses the copy", async () => {
    const write = vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("denied"))
    await open()
    await replace()
    await button("Copy code").click()
    await expect.element(page.getByRole("alert")).toHaveTextContent(NOT_COPIED)
    write.mockRestore()
  })

  it("after Done the code is not in the page, the query cache, the address or storage", async () => {
    const { queryClient, router } = await open()
    await replace()
    await says(SHOWN)
    const everywhere = () =>
      JSON.stringify({
        page: document.documentElement.outerHTML,
        queries: queryClient.getQueryCache().getAll().map((q) => [q.queryKey, q.state.data]),
        mutations: queryClient.getMutationCache().getAll().map((m) => m.state),
        address: [window.location.href, router.state.location.href],
        storage: [{ ...window.localStorage }, { ...window.sessionStorage }],
      })
    // While it shows, it is in the page and nowhere else.
    const { page: _shown, ...kept } = JSON.parse(everywhere())
    for (const form of [CODE, SHOWN]) expect(JSON.stringify(kept)).not.toContain(form)
    await button("Done").click()
    await expect.element(dialog()).not.toBeInTheDocument()
    await settle()
    for (const form of [CODE, SHOWN, "R 3 V N"]) expect(everywhere()).not.toContain(form)
    await trigger().click()
    await expect.element(dialog()).toHaveAccessibleName("Replace the ticket code for INC0001?")
  })
})
