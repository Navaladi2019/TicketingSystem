// The seeded pure requester for the stack specs (TICK-1550, ADR-010-A7). requester-none@tenant-a.test
// is in no group but /requesters, so under the default incident ACL she is a requester and nothing
// else: /capabilities lists short_description and description, and the widget's create form sends
// only those. Alice, the proxy's default user, is in /service-desk: /capabilities offers her every
// field, but the requester rule, the only one that admits a new incident with no group, refuses
// priority or state if she sets them (422 field_not_writable). Untouched defaults are not sent
// (ADR-010-E5).
import { expect, type APIRequestContext, type Page } from "@playwright/test";

export const REQUESTER = { username: "requester-none@tenant-a.test", password: "dev-only-requester-none" };

/** Makes the page's getToken (/__token) return the requester's token instead of Alice's. */
export async function signInAsRequester(page: Page, request: APIRequestContext): Promise<void> {
  const kc = process.env.KEYCLOAK_URL;
  expect(kc, "KEYCLOAK_URL is not set (make widget-e2e-stack sets it)").toBeTruthy();
  const tok = await request.post(`${kc}/realms/${process.env.NAVA_REALM || "nava"}/protocol/openid-connect/token`, {
    form: { grant_type: "password", client_id: "nava-test", scope: "openid", ...REQUESTER },
  });
  expect(tok.status(), "the requester's password-grant token").toBe(200);
  const token = ((await tok.json()) as { access_token: string }).access_token;
  await page.route("**/__token", (route) => route.fulfill({ status: 200, contentType: "text/plain", body: token }));
}
