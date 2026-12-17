// TICK-1412 (P8A2-11): the portal request view's actions, taken through the transitions routes.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"
import { render } from "vitest-browser-react"
import { QueryClient } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { NavaProblem, VersionConflict } from "@nava/sdk"

import { I18nProvider } from "~/i18n/i18n"
import { createAppRouter } from "~/routes/router"
import { axeViolations, fakeApi, Providers, rec, renderApp, REQUESTER_TYPE } from "./harness"

const requester = { me: { group_paths: [{ id: "g", path: "/requesters" }] }, types: [REQUESTER_TYPE] }
const problem = (status: number) =>
  status === 412 ? new VersionConflict({ status, code: "version_conflict", title: "x", detail: "" }) : new NavaProblem({ status, code: "x", title: "x", detail: "" })

type Take = { to: string; version: number; comment: string | undefined; hasComment: boolean; key: string | undefined }

/** A record with the given actions; `take` answers what each element of `answers` says, then succeeds. */
function setup(actions: { to: string; label: string }[], answers: (Error | "hang")[] = []) {
  const record = { ...rec(7), state: "resolved", version: 3 }
  const fake = fakeApi({ ...requester, records: [record] })
  const takes: Take[] = []
  const lists: { acceptLanguage: string | undefined }[] = []
  let current = actions
  let release: () => void = () => {}
  fake.api.records.transitions = {
    list: async (_t, _i, o) => {
      lists.push({ acceptLanguage: o?.acceptLanguage })
      return current
    },
    take: async (_t, id, to, o) => {
      takes.push({ to, version: o.version, comment: o.comment, hasComment: "comment" in o, key: o.idempotencyKey })
      const answer = answers.shift()
      if (answer === "hang") await new Promise<void>((r) => (release = r))
      else if (answer) throw answer
      return { record_id: id, state: to, version: o.version + 1 }
    },
  }
  return { ...fake, takes, lists, record, path: `/portal/requests/incident/${record.id}`, setActions: (a: typeof actions) => (current = a), release: () => release() }
}

const REOPEN = { to: "in_progress", label: "Reopen" }
const CANCEL = { to: "cancelled", label: "Cancel request" }
const dialog = () => page.getByRole("dialog")
const button = (name: string) => page.getByRole("button", { name, exact: true })
const dialogText = () => document.querySelector('[role="dialog"]')?.textContent ?? ""
const actionNames = () => [...document.querySelectorAll('[data-testid="request-actions"] button')].map((b) => b.textContent)

describe("request actions", () => {
  it("shows exactly the listed actions, in server order, and asks for labels in the caller's locale", async () => {
    const s = setup([REOPEN, CANCEL])
    await renderApp(s.api, s.path)
    await expect.element(button("Reopen")).toBeVisible()
    expect(actionNames()).toEqual(["Reopen", "Cancel request"])
    expect(s.lists[0]!.acceptLanguage).toBe("en")
    await expect.poll(() => axeViolations()).toEqual([])
  })

  it("asks for labels in a locale other than en", async () => {
    const s = setup([REOPEN])
    const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: [s.path] }))
    await render(
      <Providers api={s.api}>
        <I18nProvider locale="fr">
          <RouterProvider router={router} />
        </I18nProvider>
      </Providers>,
    )
    await expect.element(button("Reopen")).toBeVisible()
    expect(s.lists.map((l) => l.acceptLanguage)).toEqual(["fr"])
  })

  it("describes a too long comment's box by the hint and the error", async () => {
    const s = setup([REOPEN])
    await renderApp(s.api, s.path)
    await button("Reopen").click()
    const box = page.getByLabelText("Comment (optional)")
    await expect.element(box).toHaveAccessibleDescription("Visible to you and the support team.")
    await box.fill("x".repeat(65_537))
    await expect.element(box).toHaveAccessibleDescription("Visible to you and the support team. A comment can have at most 65,536 characters.")
  })

  it("shows no action area for an empty list", async () => {
    const s = setup([])
    await renderApp(s.api, s.path)
    await expect.element(page.getByTestId("request-view")).toBeVisible()
    await expect.poll(() => s.lists.length).toBeGreaterThan(0)
    expect(document.querySelector('[data-testid="request-actions"]')).toBeNull()
  })

  it("shows the request without buttons when the list fails", async () => {
    const s = setup([])
    s.api.records.transitions.list = async () => {
      throw problem(500)
    }
    await renderApp(s.api, s.path)
    await expect.element(page.getByTestId("request-view")).toBeVisible()
    await expect.element(page.getByTestId("request-details")).toBeVisible()
    expect(document.querySelector('[data-testid="request-actions"]')).toBeNull()
  })

  it("is not-found, with no actions, when the list answers 404", async () => {
    const s = setup([])
    s.api.records.transitions.list = async () => {
      throw problem(404)
    }
    await renderApp(s.api, s.path)
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Go to My requests" }).or(button("Go to My requests"))).toBeVisible()
  })

  it("renders a markup label as text (SEC-S3)", async () => {
    const label = "<img src=x onerror=alert(1)>"
    const s = setup([{ to: "in_progress", label }])
    await renderApp(s.api, s.path)
    await expect.element(button(label)).toBeVisible()
    await button(label).click()
    await expect.element(dialog()).toBeVisible()
    expect(document.querySelector("img")).toBeNull()
    expect(document.querySelector("[onerror]")).toBeNull()
  })

  it("reopens with a public comment, sending the version last read, then re-reads", async () => {
    const s = setup([REOPEN])
    await renderApp(s.api, s.path)
    await button("Reopen").click()
    await expect.poll(dialogText).toContain("Reopen INC0007")
    await expect.poll(dialogText).toContain("Your request moves back to In progress.")
    await expect.poll(() => document.activeElement?.tagName).toBe("TEXTAREA")
    await expect.poll(() => axeViolations()).toEqual([])
    await page.getByLabelText("Comment (optional)").fill("Still broken")
    const [gets, hist, lists] = [s.calls.get, s.calls.history, s.lists.length]
    s.setActions([])
    await dialog().getByRole("button", { name: "Reopen", exact: true }).click()
    await expect.poll(() => document.querySelector('[role="dialog"]')).toBeNull()
    expect(s.takes).toEqual([{ to: "in_progress", version: 3, comment: "Still broken", hasComment: true, key: expect.any(String) }])
    await expect.poll(() => s.calls.get).toBeGreaterThan(gets)
    await expect.poll(() => s.calls.history).toBeGreaterThan(hist)
    await expect.poll(() => s.lists.length).toBeGreaterThan(lists)
    await expect.poll(() => document.querySelector('[data-testid="request-actions"]')).toBeNull()
  })

  it("leaves the comment out when the box is only spaces, and omits the In progress line for another state", async () => {
    const s = setup([{ to: "new", label: "Send back" }])
    await renderApp(s.api, s.path)
    await button("Send back").click()
    await expect.poll(dialogText).toContain("Send back INC0007")
    expect(document.querySelector('[role="dialog"]')!.textContent).not.toContain("In progress")
    await page.getByLabelText("Comment (optional)").fill("   ")
    await dialog().getByRole("button", { name: "Send back" }).click()
    await expect.poll(() => s.takes.length).toBe(1)
    expect(s.takes[0]!.hasComment).toBe(false)
  })

  it("opens the confirmation for to: cancelled whatever the label, and Keep request sends nothing", async () => {
    const s = setup([{ to: "cancelled", label: "Withdraw" }])
    await renderApp(s.api, s.path)
    await button("Withdraw").click()
    await expect.poll(dialogText).toContain("Cancel request INC0007?")
    await expect.poll(dialogText).toContain("This marks the request as cancelled. The support team will see the change.")
    expect(document.querySelector('[role="dialog"] textarea')).toBeNull()
    await expect.poll(() => document.activeElement?.textContent).toBe("Keep request")
    await expect.poll(() => axeViolations()).toEqual([])
    await button("Keep request").click()
    await expect.poll(() => document.querySelector('[role="dialog"]')).toBeNull()
    expect(s.takes).toEqual([])
    await expect.poll(() => document.activeElement?.textContent).toBe("Withdraw")
    await button("Withdraw").click()
    await dialog().getByRole("button", { name: "Withdraw" }).click()
    await expect.poll(() => s.takes.length).toBe(1)
    expect(s.takes[0]).toMatchObject({ to: "cancelled", hasComment: false })
  })

  it("sends one POST on a double click and disables both buttons while in flight", async () => {
    const s = setup([CANCEL], ["hang"])
    await renderApp(s.api, s.path)
    await button("Cancel request").click()
    await dialog().getByRole("button", { name: "Cancel request" }).dblClick()
    await expect.element(dialog().getByRole("button", { name: "Keep request" })).toBeDisabled()
    await expect.element(dialog().getByRole("button", { name: "Cancel request" })).toBeDisabled()
    await userEvent.keyboard("{Escape}")
    await expect.element(dialog()).toBeVisible()
    expect(s.takes).toHaveLength(1)
    s.release()
    await expect.poll(() => document.querySelector('[role="dialog"]')).toBeNull()
  })

  it("keeps the dialog and the Idempotency-Key after a 5xx or no answer, and renews it after an edit or another answer", async () => {
    const s = setup([REOPEN], [problem(503), new TypeError("offline"), problem(503), problem(422), problem(503)])
    await renderApp(s.api, s.path)
    await button("Reopen").click()
    const box = page.getByLabelText("Comment (optional)")
    await box.fill("Still broken")
    const submit = dialog().getByRole("button", { name: "Reopen", exact: true })
    const send = async (n: number) => {
      await submit.click()
      await expect.poll(() => s.takes.length).toBe(n)
      await expect.element(submit).toBeEnabled()
      await expect.element(dialog().getByRole("alert")).toHaveTextContent("We couldn't complete that action. Try again.")
    }
    await send(1)
    await expect.element(box).toHaveValue("Still broken")
    await send(2)
    expect(s.takes[1]!.key).toBe(s.takes[0]!.key)
    await box.fill("Still broken!")
    await send(3)
    expect(s.takes[2]!.key).not.toBe(s.takes[1]!.key)
    await send(4) // answers 422
    expect(s.takes[3]!.key).toBe(s.takes[2]!.key)
    await send(5)
    expect(s.takes[4]!.key).not.toBe(s.takes[3]!.key)
  })

  it.each([
    [403, "You can no longer take that action on this request. Reloaded the latest version and available actions."],
    [412, "This request changed since you opened it. Reloaded the latest version and available actions."],
  ])("closes the dialog on %i, says so, and shows the re-read actions", async (status, message) => {
    const s = setup([CANCEL], [problem(status)])
    await renderApp(s.api, s.path)
    await button("Cancel request").click()
    const gets = s.calls.get
    s.setActions([REOPEN])
    await dialog().getByRole("button", { name: "Cancel request" }).click()
    await expect.element(page.getByText(message)).toBeVisible()
    expect(document.querySelector('[role="alert"]')!.textContent).toContain(message)
    expect(document.querySelector('[role="dialog"]')).toBeNull()
    await expect.poll(actionNames).toEqual(["Reopen"])
    expect(s.calls.get).toBeGreaterThan(gets)
    await expect.poll(() => axeViolations()).toEqual([])
    await button("Dismiss").click()
    await expect.poll(() => document.querySelector('[role="alert"]')).toBeNull()
  })

  it("is not-found with no actions when the POST answers 404", async () => {
    const s = setup([CANCEL], [problem(404)])
    await renderApp(s.api, s.path)
    await button("Cancel request").click()
    await dialog().getByRole("button", { name: "Cancel request" }).click()
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
    expect(document.body.textContent).not.toContain("Printer on fire")
    expect(document.querySelector('[data-testid="request-actions"]')).toBeNull()
  })

  it("is not-found when the record answers 404 after a 200", async () => {
    const s = setup([CANCEL])
    await renderApp(s.api, s.path)
    await button("Cancel request").click()
    s.api.records.get = async () => {
      throw problem(404)
    }
    await dialog().getByRole("button", { name: "Cancel request" }).click()
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
  })

  it("shows a loading status while the request is read", async () => {
    const s = setup([])
    s.api.records.get = () => new Promise(() => {})
    await renderApp(s.api, s.path)
    await expect.element(page.getByTestId("request-loading")).toBeVisible()
    await expect.element(page.getByRole("status")).toHaveTextContent("Loading request...")
  })
})
