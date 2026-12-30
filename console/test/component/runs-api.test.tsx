// TICK-1947 (S89), PR 2a: the card and the run page through the real client, over the SDK and HTTP. The answers
// are the sample data, so each screen must draw exactly what it draws from the sample client.
import * as React from "react"
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from "@tanstack/react-router"
import { createClient } from "@nava/sdk"
import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { createMockRunClient, CARD_SAMPLES, sampleRuns, type MockRunClient } from "~/drafts/runs/mock"
import { RunPage } from "~/runs/RunPage"
import { createRunClient, RunError, type RunClient } from "~/runs/client"
import { RunsCard } from "~/runs/RunsCard"
import { fakeApi, renderState } from "./harness"

/** A support address over the sample data: problems as the API writes them, and anything else as a lost connection. */
function server(mock: MockRunClient) {
  const requests: Request[] = []
  const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status < 400 ? "application/json" : "application/problem+json" } })
  const fetch = (async (input: Request) => {
    requests.push(input.clone())
    const url = new URL(input.url)
    const list = url.pathname.match(/^\/api\/v1\/records\/([^/]+)\/([^/]+)\/runs$/)
    const run = url.pathname.match(/^\/api\/v1\/workflow-runs\/([^/:]+)(:stop)?$/)
    try {
      if (list && input.method === "GET") return json(200, await mock.listRuns(list[1]!, list[2]!, url.searchParams.get("cursor") ?? undefined))
      if (run?.[2] && input.method === "POST") return json(200, await mock.stopRun(run[1]!, input.headers.get("Idempotency-Key")!))
      if (run && !run[2] && input.method === "GET") return json(200, await mock.getRun(run[1]!))
      return json(404, { code: "not_found", status: 404, title: "no such route" })
    } catch (error) {
      if (error instanceof RunError) return json(error.status, { code: error.code, status: error.status, title: error.code })
      throw error
    }
  }) as typeof globalThis.fetch
  const client = createRunClient(createClient({ baseUrl: window.location.origin, getToken: async () => "t", fetch }))
  return { client, requests }
}

function render(ui: React.ReactElement) {
  const router = createRouter({ routeTree: createRootRoute({ component: () => ui }), history: createMemoryHistory() })
  return renderState(fakeApi().api, <RouterProvider router={router as never} />)
}

/** The screen's HTML, without the ids React makes up. */
async function html(ui: React.ReactElement, ready: () => Promise<unknown>) {
  const screen = await render(ui)
  await ready()
  const out = screen.container.innerHTML.replace(/ (id|for|aria-labelledby|aria-describedby|aria-controls)="[^"]*"/g, "")
  await screen.unmount()
  return out
}

describe("the real run client", () => {
  it.each(sampleRuns().map((r) => r.id))("the run page draws %s as from the sample data", async (id) => {
    // The record number becomes a link once the areas are read, so wait for both links.
    const ready = () => expect.poll(() => document.querySelectorAll('a[href^="/workspace/tickets/"]').length).toBe(2)
    const sample = await html(<RunPage client={createMockRunClient()} runId={id} />, ready)
    expect(await html(<RunPage client={server(createMockRunClient()).client} runId={id} />, ready)).toBe(sample)
  })

  it.each(Object.entries(CARD_SAMPLES))("the card draws %s as from the sample data, over every page", async (_name, list) => {
    const card = (client: RunClient) => <RunsCard client={client} entity="incident" id="r-412" runPath={(run) => `/drafts/runs/${run}`} />
    const ready = () => expect.element(page.getByRole("region", { name: "Workflows" })).toBeVisible()
    const sample = await html(card(createMockRunClient({ list })), ready)
    expect(await html(card(server(createMockRunClient({ list, pageSize: 1 })).client), ready)).toBe(sample)
  })

  it.each([
    [403, "forbidden"],
    [404, "not_found"],
    [409, "run_closed"],
  ])("a %s problem arrives as a RunError with its code", async (status, code) => {
    const mock = createMockRunClient()
    mock.fail("stopRun", new RunError(status, code))
    await expect(server(mock).client.stopRun("waiting", "k")).rejects.toMatchObject({ name: "RunError", status, code })
  })

  it("a lost connection is not a RunError: the stop is not confirmed, and Try again sends the same key", async () => {
    const mock = createMockRunClient()
    mock.fail("stopRun", new TypeError("Failed to fetch"))
    const { client, requests } = server(mock)
    await render(<RunPage client={client} runId="waiting" />)
    await page.getByRole("button", { name: "Stop run" }).click()
    await page.getByRole("dialog").getByRole("button", { name: "Stop run" }).click()
    await expect.element(page.getByText("We couldn't confirm that the run stopped. Try again.")).toBeVisible()
    await page.getByRole("dialog").getByRole("button", { name: "Stop run" }).click()
    await expect.element(page.getByText("Run stopped.")).toBeVisible()
    const keys = requests.filter((r) => r.method === "POST").map((r) => r.headers.get("Idempotency-Key"))
    expect(keys).toHaveLength(2)
    expect(keys[1]).toBe(keys[0])
  })
})
