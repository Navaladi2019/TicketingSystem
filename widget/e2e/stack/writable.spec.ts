// ADR-010-A7 against the CI stack (TICK-1550; TICK-1551 criterion 6). Run by the widget_e2e stack
// case through make widget-e2e-stack. The page signs in as requester-none@tenant-a.test (dev-only
// seed password), who is in no group but /requesters: under the default incident ACL she is a
// requester and nothing else, whose write policy lists only short_description and description.
// (Alice, the proxy's default user, is in /service-desk, whose rule lists no fields.) The widget's
// create form reads /capabilities from the running nava-core (A7-6, A7-9) and must draw those two
// fields and nothing else. The answer must be a real 200: the widget's fallback, when /capabilities
// fails, draws every field, so a refused or broken call cannot pass this test.
import { test, expect, armed, part } from "../fixtures.ts";
import { signInAsRequester } from "./requester.ts";

// ADR-010-E5 (TICK-1561): Alice, the proxy's default user, is a seeded service-desk member. With no assignment group she
// writes only as the requester, so the form must not send the state and priority defaults she never touched.
test("a service-desk member raises an incident with no assignment group (ADR-010-E5)", async ({ page }) => {
  await page.goto("/?view=create&entity=incident");
  await page.getByLabel(/^Short description/).fill("VPN disconnects");
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === "POST" && r.url().includes("/api/v1/records/incident")),
    page.getByRole("button", { name: "Create" }).click(),
  ]);
  expect(response.status()).toBe(201);
  // The server filled what the form left out.
  const record = (await response.json()) as { state: string; data: Record<string, unknown> };
  expect(record.state).toBe("new");
  expect(record.data.priority).toBe(3);
  await armed(page);
});

test("a requester's create form shows only Short description and Description (ADR-010-A7)", async ({ page, request }) => {
  await signInAsRequester(page, request);

  const capabilities: Array<{ status: number; writable: unknown }> = [];
  page.on("response", async (r) => {
    if (r.request().method() === "GET" && r.url().includes("/api/v1/entity-types/incident/capabilities")) {
      const body = (await r.json().catch(() => undefined)) as { writable?: unknown } | undefined;
      capabilities.push({ status: r.status(), writable: body?.writable });
    }
  });
  const warnings: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "warning" && m.text().includes("capabilities")) warnings.push(m.text());
  });

  await page.goto("/?view=create&entity=incident");
  await expect(page.getByRole("button", { name: "Create" })).toBeVisible();

  expect(capabilities, "the form must have read /capabilities from nava-core").toHaveLength(1);
  expect(capabilities[0]!.status).toBe(200);
  expect([...(capabilities[0]!.writable as string[])].sort()).toEqual(["description", "short_description"]);
  expect(warnings, "the widget fell back to every field").toEqual([]);

  // Top-level fields only: each field wrapper of the form, by its label.
  const labels = page.locator('nava-records [part~="form"] [part~="field"] > [part~="label"]');
  // A required field's label ends with the "(required)" hint (TICK-1551); the name is before it.
  const names = (await labels.allTextContents()).map((t) => t.replace(/\s*\(required\)\s*$/, "").trim());
  expect(names.sort()).toEqual(["Description", "Short description"]);
  for (const hidden of ["Priority", "Assignee", "Assignment group", "Requester", "State"]) {
    await expect(page.getByLabel(hidden, { exact: true }), `${hidden} must not be offered`).toHaveCount(0);
  }
  await expect(part(page, "error")).toBeHidden();
  await armed(page);
});
