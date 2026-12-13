// ADR-010-A7 against the CI stack (TICK-1550; TICK-1551 criterion 6). Run by the widget_e2e stack
// case through make widget-e2e-stack. The page signs in as requester-none@tenant-a.test (dev-only
// seed password), who is in no group but /requesters: under the default incident ACL she is a
// requester and nothing else, whose write policy lists only short_description and description.
// (Alice, the proxy's default user, is in /service-desk, whose rule lists no fields.) The widget's
// create form reads /capabilities from the running nava-core (A7-6, A7-9) and must draw those two
// fields and nothing else. The answer must be a real 200: the widget's fallback, when /capabilities
// fails, draws every field, so a refused or broken call cannot pass this test.
import { test, expect, armed, part } from "../fixtures.ts";

const REQUESTER = { username: "requester-none@tenant-a.test", password: "dev-only-requester-none" };

test("a requester's create form shows only Short description and Description (ADR-010-A7)", async ({ page, request }) => {
  const kc = process.env.KEYCLOAK_URL;
  expect(kc, "KEYCLOAK_URL is not set (make widget-e2e-stack sets it)").toBeTruthy();
  const tok = await request.post(`${kc}/realms/${process.env.NAVA_REALM || "nava"}/protocol/openid-connect/token`, {
    form: { grant_type: "password", client_id: "nava-test", scope: "openid", ...REQUESTER },
  });
  expect(tok.status(), "the requester's password-grant token").toBe(200);
  const token = ((await tok.json()) as { access_token: string }).access_token;
  // The page's getToken reads /__token: hand it the requester's token instead of Alice's.
  await page.route("**/__token", (route) => route.fulfill({ status: 200, contentType: "text/plain", body: token }));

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
  expect((await labels.allTextContents()).map((t) => t.trim()).sort()).toEqual(["Description", "Short description"]);
  for (const hidden of ["Priority", "Assignee", "Assignment group", "Requester", "State"]) {
    await expect(page.getByLabel(hidden, { exact: true }), `${hidden} must not be offered`).toHaveCount(0);
  }
  await expect(part(page, "error")).toBeHidden();
  await armed(page);
});
