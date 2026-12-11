// Shared by every S1 host. Each host renders both v2 elements through its own framework, passes getToken as a JS property,
// and handles nava-open / nava-created through the framework's own event binding. The result is written to #out for the spec.
export const state = { tokenCalls: 0, opened: [], created: [], commented: [], transitioned: [] };
export const getToken = () => {
  state.tokenCalls++;
  return fetch("/__token", { cache: "no-store" }).then((r) => r.text());
};
/** The stub's first record (e2e/server.mjs FIRST_ID): the one <nava-request> shows. */
export const requestId = "00000000-0000-4000-8000-000000000001";
export const baseUrl = location.origin;
export function record(kind, detail) {
  state[kind].push(detail);
  const out = document.getElementById("out");
  if (out) out.textContent = JSON.stringify({ tokenCalls: state.tokenCalls, opened: state.opened, created: state.created, commented: state.commented, transitioned: state.transitioned });
  window.__s1 = state;
}
