// CI-E8 for the widget against the CI stack (TICK-836; RFC-017 CI-E8, I7). Run by the widget_e2e
// stack case through make widget-e2e-stack: e2e/server.mjs proxies /api/ to nava-core and hands
// the page a token; this test hands it tenant A's requester-none's instead (requester.ts). The first create reaches
// nava-core but the browser loses the answer; the widget's retry of the same data sends the same
// Idempotency-Key. The case then counts records and audit_log rows in Postgres: one each.
import { writeFileSync } from "node:fs";
import { test, expect, armed, part } from "../fixtures.ts";
import { signInAsRequester } from "./requester.ts";

test("widget create replayed with one Idempotency-Key gives one record (CI-E8)", async ({ page, request }) => {
  // As the pure requester: her form sends only what she may write (ADR-010-A7; see requester.ts).
  await signInAsRequester(page, request);
  const marker = process.env.WIDGET_IT_MARKER || `widget-it ${Date.now()}`;
  const keys: string[] = [];
  const statuses: number[] = [];
  let first = true;
  await page.route("**/api/v1/records/incident", async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    keys.push(route.request().headers()["idempotency-key"] ?? "");
    if (first) {
      first = false;
      statuses.push((await route.fetch()).status());
      return route.abort("failed");
    }
    return route.continue();
  });
  page.on("response", (r) => {
    if (r.request().method() === "POST" && r.url().includes("/api/v1/records/incident")) statuses.push(r.status());
  });

  await page.goto("/?view=create&entity=incident");
  await page.getByLabel("Short description").fill(marker);
  const create = page.getByRole("button", { name: "Create" });
  await create.click();
  await expect(part(page, "error")).toBeVisible();
  await create.click();
  await expect(part(page, "status")).toHaveText(/^Created INC/);

  expect(statuses, "the first create must have reached nava-core and been created").toEqual([201, expect.any(Number)]);
  expect(statuses[1]! < 300, `the replay answered ${statuses[1]}`).toBe(true);
  expect(keys).toHaveLength(2);
  expect(keys[0], "the create sent no Idempotency-Key").not.toBe("");
  expect(keys[1]).toBe(keys[0]);
  const w = await armed(page);
  expect(w.navaCreated).toHaveLength(1);
  if (process.env.WIDGET_IT_OUT) writeFileSync(process.env.WIDGET_IT_OUT, `${w.navaCreated[0]!.id}\n`);
});
