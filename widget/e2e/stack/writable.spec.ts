// ADR-010-A7 against the CI stack (TICK-1550; TICK-1551 criterion 6). Run by the widget_e2e stack
// case through make widget-e2e-stack, as tenant A's Alice: a plain member, so the default incident
// ACL makes her a requester, whose write policy lists only short_description and description.
// The widget's create form reads /capabilities from the running nava-core (A7-6, A7-9) and must
// draw those two fields and nothing else. The answer must be a real 200: the widget's fallback,
// when /capabilities fails, draws every field, so a refused or broken call cannot pass this test.
import { test, expect, armed, part } from "../fixtures.ts";

test("a requester's create form shows only Short description and Description (ADR-010-A7)", async ({ page }) => {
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
