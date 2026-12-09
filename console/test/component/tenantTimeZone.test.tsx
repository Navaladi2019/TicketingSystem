import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { TenantDateTime } from "~/i18n/TenantDateTime"
import { fakeApi, renderState } from "./harness"

const instant = "2026-12-09T09:30:00Z"

describe("TenantDateTime reads the zone from Me (ADR-013-E2)", () => {
  it("renders Berlin time and names the zone for a non-admin, without calling the admin route", async () => {
    const { api, calls } = fakeApi({ me: { tenant_time_zone: "Europe/Berlin", group_paths: [] } })
    await renderState(api, <TenantDateTime value={instant} />)
    await expect.element(page.getByText(/10:30.*(GMT\+1|CET)/)).toBeVisible()
    expect(calls.timeZone).toBe(0)
  })

  it("renders UTC and says so for an invalid zone", async () => {
    const { api, calls } = fakeApi({ me: { tenant_time_zone: "Mars/Olympus" } })
    await renderState(api, <TenantDateTime value={instant} />)
    await expect.element(page.getByText(/9:30.*UTC/)).toBeVisible()
    expect(calls.timeZone).toBe(0)
  })
})
