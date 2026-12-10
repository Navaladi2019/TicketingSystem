// TICK-1382: the CI-C8 portal journey on the real stack (the console_e2e stack case), as the seeded requester,
// in Chromium, Firefox and WebKit. The stub run of the same journey is portal-stub.spec.ts.
import { expect, test } from "./guards/fixture.ts"
import { keyboardRaise, portalJourney } from "./portal/journey.ts"
import { env, signInRequester } from "./portal/stack.ts"

async function guarded(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"]) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  guard.forbid(env("S47_TENANT_A_NAME", "Acme Corp"))
}

test("CI-C8 portal journey (stack): requester raises, lists, opens and comments; one record on a double click", async ({ guard }) => {
  test.slow()
  await guarded(guard)
  await portalJourney({ guard, title: `S47 journey ${Date.now()}`, signIn: signInRequester })
})

test("CI-C7 portal (stack): raise by keyboard alone", async ({ guard }) => {
  test.slow()
  await guarded(guard)
  await signInRequester(guard.page)
  await keyboardRaise(guard, "", `S47 keyboard ${Date.now()}`)
})
