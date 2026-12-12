// @ts-check
// The S51 framework pages (TICK-1409, story line 5): React, Angular, Vue and Svelte. Each page is the S1 sample host
// of that framework (widget/e2e/hosts/src/, built into widget/e2e/hosts/dist/) running against the real stack.
// This file signs the page in (the Keycloak session from the first sign-in makes it silent), hands the host
// getToken, the platform URL, the entity and the incident to show, then imports the framework bundle.
import { signIn } from "./signin.js";

async function main() {
  /** @type {import("./signin.js").SiteConfig} */
  const cfg = await (await fetch("/config.json", { cache: "no-store" })).json();
  const { getToken, email } = await signIn(cfg);
  const who = document.getElementById("who");
  if (who) who.textContent = `${email} · acme`;
  const id = new URLSearchParams(location.search).get("id") || cfg.records.open;
  Object.defineProperty(globalThis, "__navaHost", { value: Object.freeze({ getToken, baseUrl: cfg.platform_url, entity: cfg.entity, requestId: id }) });
  await import(`/hosts/${document.body.dataset.fw}.js`);
}

main().catch((e) => {
  const el = document.getElementById("host-error");
  if (el) { el.textContent = e instanceof Error ? e.message : String(e); el.hidden = false; }
});
