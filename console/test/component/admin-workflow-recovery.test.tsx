// TICK-1903 (S87), the review of PR 1: lost answers, a draft that is gone, and leaving with an unsaved change.
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { render } from "vitest-browser-react"
import { QueryClient } from "@tanstack/react-query"
import { createBrowserHistory, createMemoryHistory, RouterProvider } from "@tanstack/react-router"

import { axeViolations, fakeApi, Providers, renderState, tokenColour } from "./harness"
import { createAppRouter } from "~/routes/router"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { WorkflowError, type WorkflowClient } from "~/admin/workflows/client"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"
import { WorkflowClientContext } from "~/admin/workflows/route"

const KEY = "network_incident_escalation"
const OMAR = { id: "u2", display_name: "Omar Haddad" }
const FAST = { pause: 50, retries: [200, 50] }
const offline = () => new Error("offline")
const gone = () => new WorkflowError(404, "not_found")

async function open(client: MockWorkflowClient = createMockWorkflowClient(), props: Partial<React.ComponentProps<typeof BuilderPage>> = {}) {
  const published: number[] = []
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} onPublished={(v) => published.push(v)} timing={FAST} {...props} />)
  await expect.element(page.getByRole("heading", { name: "Network incident escalation", level: 1 })).toBeVisible()
  return { client, published }
}
const text = (t: string | RegExp) => page.getByText(t)
const button = (name: string | RegExp) => page.getByRole("button", { name, exact: typeof name === "string" })
const heading = (name: string) => page.getByRole("heading", { name })
const title = (name: string) => page.getByRole("heading", { level: 1, name })
async function rename(name: string) {
  await button("Rename workflow").click()
  await page.getByRole("textbox", { name: "Workflow name" }).fill(name)
  await userEvent.keyboard("{Enter}")
}
const check = () => button("Check and publish").click()
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

/** The server stores the next save, and its answer is lost. */
function loseNextSave(client: MockWorkflowClient) {
  const save = client.saveDraft
  let lost = false
  client.saveDraft = vi.fn(async (...args: Parameters<WorkflowClient["saveDraft"]>) => {
    const answer = await save(...args)
    if (!lost) {
      lost = true
      throw offline()
    }
    return answer
  })
}

describe("a lost answer to a save", () => {
  it("takes the new ETag and saves what was typed since", async () => {
    const client = createMockWorkflowClient()
    loseNextSave(client)
    await open(client)
    await rename("Escalation")
    await expect.element(text("Not saved. Trying again.")).toBeVisible()
    await rename("Escalation, again")
    await expect.poll(() => client.saved(KEY)?.name).toBe("Escalation, again")
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(text(/changed this draft/).elements()).toHaveLength(0)
  })

  it("compares names and labels by value, whatever order they come back in", async () => {
    const client = createMockWorkflowClient()
    loseNextSave(client)
    const read = client.draft
    client.draft = async (key) => {
      const { draft, etag } = await read(key)
      return { draft: { ...draft, labels: Object.fromEntries(Object.entries(draft.labels).reverse()) }, etag }
    }
    await open(client)
    await rename("Escalation")
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(text(/changed this draft/).elements()).toHaveLength(0)
  })

  it("still shows a conflict when the draft holds something else", async () => {
    const client = createMockWorkflowClient()
    await open(client)
    client.fail("saveDraft", offline())
    client.touch(KEY, OMAR)
    await rename("Mine")
    await expect.element(text(/^Omar Haddad changed this draft at /)).toBeVisible()
  })

  it("stops saying it tries again once the change is undone", async () => {
    const client = createMockWorkflowClient()
    await open(client, { timing: { pause: 50, retries: [600, 50] } })
    client.fail("saveDraft", offline())
    await rename("Escalation")
    await expect.element(text("Not saved. Trying again.")).toBeVisible()
    await button("Undo").click()
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(client.saved(KEY)!.name).toBe("Network incident escalation")
  })

  it("keeps the pause while a save is on its way", async () => {
    const client = createMockWorkflowClient()
    const real = client.saveDraft
    const save = vi.fn(async (...args: Parameters<WorkflowClient["saveDraft"]>) => {
      await sleep(30)
      return real(...args)
    })
    client.saveDraft = save
    await open(client, { timing: { pause: 400, retries: [50] } })
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    const name = page.getByRole("textbox", { name: "Name" })
    await name.fill("W")
    await expect.poll(() => save.mock.calls.length, { interval: 5 }).toBe(1)
    for (let i = 2; i <= 8; i++) {
      await name.fill("W".repeat(i))
    }
    await expect.element(text(/^Saved /), { timeout: 5000 }).toBeVisible()
    expect(save.mock.calls.length).toBe(2)
  })
})

describe("while a publish is on its way", () => {
  it("offers no way back to the draft", async () => {
    const client = createMockWorkflowClient()
    let release = () => {}
    const publish = client.publishDraft
    client.publishDraft = async (...args) => {
      await new Promise<void>((r) => (release = r))
      return publish(...args)
    }
    const { published } = await open(client)
    await check()
    await button("Publish version 5").click()
    await expect.element(button("Back to the draft")).toBeDisabled()
    const crumbs = page.getByRole("navigation", { name: "Breadcrumb" })
    await expect.element(crumbs.getByRole("button", { name: "Workflows" })).toBeDisabled()
    await expect.element(crumbs.getByRole("button", { name: "Network incident escalation" })).toBeDisabled()
    release()
    await expect.poll(() => published).toEqual([5])
  })
})

describe("a draft that no longer exists", () => {
  /** Back in the builder, with the edits on screen, nothing to check and nothing sent again. */
  async function stays(name: string) {
    await expect.element(title(name)).toBeVisible()
    await expect.element(button("Check and publish")).toBeDisabled()
    await expect.element(page.getByText("Not saved", { exact: true })).toBeVisible()
    expect(text(/changed this draft/).elements()).toHaveLength(0)
  }

  it("on save: no retries", async () => {
    const client = createMockWorkflowClient()
    await open(client)
    await client.discardDraft(KEY)
    const save = vi.spyOn(client, "saveDraft")
    await rename("Mine")
    await stays("Mine")
    await sleep(500)
    expect(save.mock.calls.length).toBe(1)
  })

  it("on check: does not call the draft safe", async () => {
    const client = createMockWorkflowClient()
    await open(client)
    client.fail("checkDraft", gone())
    await check()
    await stays("Network incident escalation")
    expect(text(/Your draft is safe/).elements()).toHaveLength(0)
  })

  it("on publish: is an answer, not an unconfirmed publish", async () => {
    const client = createMockWorkflowClient()
    await open(client)
    await check()
    await expect.element(heading("No problems found")).toBeVisible()
    await client.discardDraft(KEY)
    await button("Publish version 5").click()
    await stays("Network incident escalation")
    expect(text(/couldn.t confirm/).elements()).toHaveLength(0)
  })

  it("after an unanswered publish that went through: offers the same publish again", async () => {
    const client = createMockWorkflowClient()
    const real = client.publishDraft
    let lost = false
    const publish = vi.fn(async (...args: Parameters<WorkflowClient["publishDraft"]>) => {
      const answer = await real(...args)
      if (!lost) {
        lost = true
        throw offline()
      }
      return answer
    })
    client.publishDraft = publish
    const { published } = await open(client)
    await check()
    await button("Publish version 5").click()
    await expect.element(heading("We couldn't confirm that version 5 was published")).toBeVisible()
    await button("Back to the draft").click()
    await check()
    await expect.element(heading("We couldn't confirm that version 5 was published")).toBeVisible()
    await button("Try again").click()
    await expect.poll(() => published).toEqual([5])
    expect(publish.mock.calls[1]![1]).toEqual(publish.mock.calls[0]![1])
  })

  it("after an unanswered publish that didn't: a saved change makes it a new check", async () => {
    const client = createMockWorkflowClient()
    await open(client)
    await check()
    client.fail("publishDraft", offline())
    await button("Publish version 5").click()
    await button("Back to the draft").click()
    await rename("Escalation")
    await expect.element(text(/^Saved /)).toBeVisible()
    await check()
    await expect.element(heading("No problems found")).toBeVisible()
  })
})

describe("after a 412 during the check", () => {
  it("loads their draft into the builder, not the check page", async () => {
    const client = createMockWorkflowClient()
    await open(client, { timing: { pause: 5000, retries: [50] } })
    client.touch(KEY, OMAR)
    await rename("Mine")
    await check()
    await button("Load their draft").click()
    await expect.element(title("Network incident escalation")).toBeVisible()
    expect(heading("No problems found").elements()).toHaveLength(0)
  })
})

describe("leaving with an unsaved change", () => {
  it("tells the route, and a narrow window does not close the builder", async () => {
    const client = createMockWorkflowClient()
    const onBack = vi.fn()
    const unsaved: boolean[] = []
    await open(client, { onBack, onUnsaved: (u: boolean) => unsaved.push(u) })
    expect(unsaved.at(-1)).toBe(false)
    client.fail("saveDraft", offline(), 9)
    await rename("Mine")
    await expect.element(text("Your last change isn't saved")).toBeVisible()
    expect(unsaved.at(-1)).toBe(true)
    await page.viewport(800, 800)
    try {
      await sleep(300)
      expect(onBack).not.toHaveBeenCalled()
      await expect.element(title("Mine")).toBeInTheDocument()
    } finally {
      await page.viewport(1280, 800)
    }
  })
})

describe("after the retries ran out", () => {
  it("still counts as unsaved while the next change waits or is on its way", async () => {
    const client = createMockWorkflowClient()
    const unsaved: boolean[] = []
    await open(client, { onUnsaved: (u: boolean) => unsaved.push(u), timing: { pause: 300, retries: [50] } })
    client.fail("saveDraft", offline(), 9)
    await rename("Mine")
    await expect.element(text("Your last change isn't saved")).toBeVisible()
    const from = unsaved.length
    await rename("Mine, again")
    await sleep(800)
    expect(unsaved.slice(from)).not.toContain(false)
    await expect.element(text("Your last change isn't saved")).toBeVisible()
    client.fail("saveDraft", offline(), 0)
    await button("Try again").click()
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(unsaved.at(-1)).toBe(false)
  })
})

describe("back to the draft, and a save that failed before the check", () => {
  it("marks the steps with problems from the button and from the breadcrumb", async () => {
    const client = createMockWorkflowClient()
    const checked = client.checkDraft
    client.checkDraft = async (key) => ({ ...(await checked(key)), problems: [{ step: "step_3", code: "unreachable", pointer: "" }] })
    await open(client)
    for (const back of [() => button("Back to the draft"), () => page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Network incident escalation" })]) {
      await check()
      await expect.element(back()).toBeVisible()
      await back().click()
      await expect.element(text("No step leads here. Connect it or remove it.")).toBeVisible()
    }
  })

  it("does not call the draft safe", async () => {
    const client = createMockWorkflowClient()
    await open(client, { timing: { pause: 5000, retries: [] } })
    client.fail("saveDraft", offline())
    await rename("Mine")
    await check()
    await expect.element(heading("Your last change isn't saved")).toBeVisible()
    await expect.element(text("Keep this page open and try again.")).toBeVisible()
    await expect.element(button("Check again")).toBeVisible()
    expect(text(/Your draft is safe/).elements()).toHaveLength(0)
  })
})

describe("the draft-is-gone notice", () => {
  async function lose(client = createMockWorkflowClient(), props = {}) {
    await open(client, props)
    await client.discardDraft(KEY)
    await rename("Mine")
    await expect.element(text("This draft no longer exists")).toBeVisible()
    await expect.element(text("Someone published or discarded it. Your edits are still on this page.")).toBeVisible()
    return client
  }

  it("keeps the edits as a new draft of the same version", async () => {
    const client = createMockWorkflowClient()
    const save = vi.spyOn(client, "saveDraft")
    await lose(client)
    expect(await axeViolations()).toEqual([])
    await button("Keep as a new draft").click()
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(save.mock.lastCall![2]).toBeNull()
    expect(client.saved(KEY)).toMatchObject({ name: "Mine", base_version: 4 })
    await expect.element(text("This draft no longer exists")).not.toBeInTheDocument()
    await expect.element(button("Check and publish")).toBeEnabled()
  })

  it("shows the conflict when someone has started another draft", async () => {
    const client = await lose()
    client.touch(KEY, OMAR)
    await button("Keep as a new draft").click()
    await expect.element(text(/^Omar Haddad changed this draft at /)).toBeVisible()
    await expect.element(text("This draft no longer exists")).not.toBeInTheDocument()
    expect(client.saved(KEY)).toBeUndefined()
  })

  it("leads to the list", async () => {
    const onBack = vi.fn()
    await lose(createMockWorkflowClient(), { onBack })
    await button("Go to workflows").click()
    expect(onBack).toHaveBeenCalled()
  })
})

describe("a narrow window", () => {
  const narrow = () => page.viewport(800, 800)
  const wide = () => page.viewport(1280, 800)
  const title = () => heading("Make this window wider to keep editing")

  it("keeps a change that is not saved, and offers to save it", async () => {
    const client = createMockWorkflowClient()
    const onBack = vi.fn()
    await open(client, { onBack })
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    client.fail("saveDraft", offline(), 3)
    await page.getByRole("textbox", { name: "Name" }).fill("Mine")
    await expect.element(text("Your last change isn't saved")).toBeVisible()
    try {
      await narrow()
      await expect.element(title()).toBeVisible()
      await expect.element(text("Your last changes aren't saved. They stay on this page while it's open.")).toBeVisible()
      expect(await axeViolations()).toEqual([])
      expect(onBack).not.toHaveBeenCalled()
      await wide()
      await expect.element(page.getByRole("textbox", { name: "Name" })).toHaveValue("Mine")
      await narrow()
      await button("Try saving again").click()
      // Saved while narrow: the list opens.
      await expect.poll(() => onBack.mock.calls.length).toBeGreaterThan(0)
      expect(client.saved(KEY)!.labels.step_3).toBe("Mine")
    } finally {
      await wide()
    }
  })

  it("keeps an unanswered publish, which Try again then confirms, with one new version", async () => {
    const client = createMockWorkflowClient()
    const real = client.publishDraft
    let lose = () => {}
    let lost = false
    const publish = vi.fn(async (...args: Parameters<WorkflowClient["publishDraft"]>) => {
      const answer = await real(...args)
      if (lost) return answer
      lost = true
      await new Promise<void>((r) => (lose = r))
      throw offline()
    })
    client.publishDraft = publish
    const onBack = vi.fn()
    const { published } = await open(client, { onBack })
    await check()
    await button("Publish version 5").click()
    try {
      // Still on its way: the same page, without a second paragraph.
      await narrow()
      await expect.element(title()).toBeVisible()
      expect(text(/aren't saved|couldn.t confirm that/).elements().filter((e) => (e as HTMLElement).checkVisibility())).toHaveLength(0)
      lose()
      await expect.element(text("We couldn't confirm that version 5 was published. Make the window wider to try again.")).toBeVisible()
      expect(onBack).not.toHaveBeenCalled()
    } finally {
      await wide()
    }
    await button("Try again").click()
    await expect.poll(() => published).toEqual([5])
    expect(publish.mock.calls[1]![1]).toEqual(publish.mock.calls[0]![1])
    expect((await client.list()).find((w) => w.key === KEY)!.published!.version).toBe(5)
  })
})

describe("the question before leaving", () => {
  const dialog = () => page.getByRole("dialog", { name: "Leave without saving?" })

  // The console's own routes, over the sample client. Its one client lives across the tests, as the server does.
  const shared = createMockWorkflowClient({ delayMs: 150 })
  const workflows = () => shared
  const admin = () => fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api
  async function app(history: ReturnType<typeof createBrowserHistory>) {
    const api = admin()
    const router = createAppRouter(new QueryClient(), history)
    await render(
      <Providers api={api}>
        <WorkflowClientContext value={shared}>
          <RouterProvider router={router} />
        </WorkflowClientContext>
      </Providers>,
    )
  }

  async function start(failures: number) {
    const client = workflows()
    await app(createMemoryHistory({ initialEntries: [`/admin/workflows/${KEY}`] }))
    await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
    client.fail("saveDraft", offline(), failures)
    return client
  }
  const toList = () => page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Workflows" }).click()

  it("asks on a link with a change not saved; staying keeps it, leaving drops it", async () => {
    await start(99)
    await rename("Mine")
    await expect.element(text("Your last change isn't saved"), { timeout: 20000 }).toBeVisible()
    await toList()
    await expect.element(dialog()).toBeVisible()
    await expect.element(button("Stay on this page")).toHaveFocus()
    await expect.poll(() => getComputedStyle(button("Leave without saving").element()).backgroundColor).toBe(tokenColour("danger"))
    expect(await axeViolations()).toEqual([])
    await userEvent.keyboard("{Escape}")
    await expect.element(dialog()).not.toBeInTheDocument()
    await expect.element(title("Mine")).toBeVisible()
    await expect.element(page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Workflows" })).toHaveFocus()
    await toList()
    await button("Leave without saving").click()
    await expect.element(page.getByRole("heading", { level: 1, name: "Workflows" })).toBeVisible()
    workflows().fail("saveDraft", offline(), 0)
  }, 40000)

  it("sends nothing more once the person has left without saving", async () => {
    const client = await start(99)
    const save = vi.spyOn(client, "saveDraft")
    await rename("Dropped")
    await expect.element(text("Not saved. Trying again.")).toBeVisible()
    await toList()
    await button("Leave without saving").click()
    await expect.element(page.getByRole("heading", { level: 1, name: "Workflows" })).toBeVisible()
    const sent = save.mock.calls.length
    await sleep(4500)
    expect(save.mock.calls.length).toBe(sent)
    save.mockRestore()
    client.fail("saveDraft", offline(), 0)
  })

  // A real browser history: the router's memory history runs no blocker on Back.
  it("asks on the browser's Back button too", async () => {
    const url = window.location.href
    window.history.replaceState(null, "", "/admin/workflows")
    const history = createBrowserHistory()
    try {
      await app(history)
      await expect.element(page.getByRole("heading", { level: 1, name: "Workflows" })).toBeVisible()
      history.push(`/admin/workflows/${KEY}`)
      await expect.element(button("Rename workflow")).toBeVisible()
      workflows().fail("saveDraft", offline(), 99)
      await rename("Mine")
      await expect.element(text("Not saved. Trying again.")).toBeVisible()
      window.history.back()
      await expect.element(dialog()).toBeVisible()
      await button("Stay on this page").click()
      await expect.element(title("Mine")).toBeVisible()
      expect(window.location.pathname).toBe(`/admin/workflows/${KEY}`)
    } finally {
      workflows().fail("saveDraft", offline(), 0)
      history.destroy()
      window.history.replaceState(null, "", url)
    }
  })

  it("closes by itself when a retry gets through, and the person stays", async () => {
    await start(2)
    await rename("Escalation")
    await expect.element(text("Not saved. Trying again.")).toBeVisible()
    await toList()
    await expect.element(dialog()).toBeVisible()
    await expect.element(dialog(), { timeout: 20000 }).not.toBeInTheDocument()
    await expect.element(title("Escalation")).toBeVisible()
    await expect.element(text(/^Saved /)).toBeVisible()
  })

  it("sends nothing more after leaving while Keep as a new draft is on its way", async () => {
    const client = await start(0)
    const real = client.saveDraft
    let fail = () => {}
    const save = vi.fn(async (..._: Parameters<WorkflowClient["saveDraft"]>): ReturnType<WorkflowClient["saveDraft"]> => {
      await new Promise<void>((r) => (fail = r))
      throw offline()
    })
    try {
      await client.discardDraft(KEY)
      await rename("Given up")
      await expect.element(text("This draft no longer exists")).toBeVisible()
      client.saveDraft = save
      await button("Keep as a new draft").click()
      await expect.poll(() => save.mock.calls.length).toBe(1)
      // A change typed meanwhile waits for its pause: leaving drops it too.
      await rename("Given up, again")
      await toList()
      await button("Leave without saving").click()
      await expect.element(page.getByRole("heading", { level: 1, name: "Workflows" })).toBeVisible()
      fail()
      await sleep(2500)
      expect(save.mock.calls.length).toBe(1)
    } finally {
      client.saveDraft = real
      fail()
    }
  })

  it("asks while their draft loads, and on the page that says it could not", async () => {
    // The test above discarded the draft of this workflow.
    const client = await start(0)
    const real = client.draft
    client.touch(KEY, OMAR)
    await rename("Mine")
    await expect.element(text(/^Omar Haddad changed this draft at /)).toBeVisible()
    let fail = () => {}
    client.draft = () => new Promise((_, reject) => (fail = () => reject(offline())))
    const menu = () => page.getByRole("navigation", { name: "Main navigation" }).getByRole("link", { name: "Entity types" })
    try {
      await button("Load their draft").click()
      await expect.element(page.getByRole("status", { name: "Loading the workflow" })).toBeVisible()
      await menu().click()
      await expect.element(dialog()).toBeVisible()
      await button("Stay on this page").click()
      fail()
      await expect.element(heading("We couldn't load this draft")).toBeVisible()
      await button("Workflows").click()
      await expect.element(dialog()).toBeVisible()
      await button("Leave without saving").click()
      await expect.element(page.getByRole("heading", { level: 1, name: "Workflows" })).toBeVisible()
    } finally {
      client.draft = real
    }
  })
})
