// Shared by every S1 host. Each host renders both v2 elements through its own framework, passes getToken as a JS property,
// and handles nava-open / nava-created through the framework's own event binding. The result is written to #out for the spec.
//
// Two modes. On the stub (s1-hosts.spec.ts) nothing is set and the defaults below apply. On a real stack the S51 kit's
// page (docs/acceptance/S51/site/framework.js) signs the user in first, sets globalThis.__navaHost = { getToken, baseUrl,
// entity, requestId }, and only then imports the host bundle.
const host = globalThis.__navaHost;
export const state = { tokenCalls: 0, opened: [], created: [], commented: [], transitioned: [] };
const stubToken = () => fetch("/__token", { cache: "no-store" }).then((r) => r.text());
export const getToken = (ctx) => {
  state.tokenCalls++;
  return host ? host.getToken(ctx) : stubToken();
};
/** The stub's first record (e2e/server.mjs FIRST_ID), or the record the S51 page names: the one <nava-request> shows. */
export const requestId = host ? host.requestId : "00000000-0000-4000-8000-000000000001";
export const baseUrl = host ? host.baseUrl : location.origin;
/** The entity type every element uses: the stub's loan_application, or the S51 kit's incident. */
export const entity = host ? host.entity : "loan_application";
export function record(kind, detail) {
  state[kind].push(detail);
  const out = document.getElementById("out");
  if (out) out.textContent = JSON.stringify({ tokenCalls: state.tokenCalls, opened: state.opened, created: state.created, commented: state.commented, transitioned: state.transitioned });
  window.__s1 = state;
  // Line 2 on a real stack: <nava-my-requests> does not notice a new record; setting entity again reloads it.
  if (kind === "created") for (const el of document.querySelectorAll("nava-my-requests")) el.setAttribute("entity", el.getAttribute("entity") || entity);
}
