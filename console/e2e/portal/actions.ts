// TICK-1412: incidents for the Reopen and Cancel journeys on the real stack, through the public API: the
// requester raises one and tenant A's admin (who may write it) moves it along.
import { expect, type Page } from "@playwright/test"

import { call, token, USERS } from "../category/seed.ts"
import { env } from "./stack.ts"

export const requester = () => ({ username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") })

/** A new incident raised by `by`, then moved through `moves` by the admin. Returns its id. */
export async function incident(title: string, moves: string[], by = requester()): Promise<string> {
  const made = await call(await token(by), "POST", "/api/v1/records/incident", { data: { short_description: title } })
  expect(made.status, made.text).toBe(201)
  const { id, version } = made.body as { id: string; version: number }
  const admin = await token(USERS.fulfiller)
  let v = version
  for (const to of moves) {
    const moved = await call(admin, "POST", `/api/v1/records/incident/${id}/transitions`, { to }, { "if-match": `W/"${v}"` })
    expect(moved.status, moved.text).toBe(200)
    v = (moved.body as { version: number }).version
  }
  return id
}

export async function state(id: string): Promise<string | undefined> {
  const got = await call(await token(USERS.fulfiller), "GET", `/api/v1/records/incident/${id}`)
  expect(got.status, got.text).toBe(200)
  return (got.body as { state?: string }).state
}

/** The number of POSTs the browser sent to the record's transitions route. */
export function countPosts(page: Page, id: string): () => number {
  let n = 0
  page.on("request", (r) => {
    if (r.method() === "POST" && new URL(r.url()).pathname === `/api/v1/records/incident/${id}/transitions`) n++
  })
  return () => n
}
