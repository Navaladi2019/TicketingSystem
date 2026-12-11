// Shared by every S1 host. Each host renders both v2 elements through its own framework, passes getToken as a JS property,
// and handles nava-open / nava-created through the framework's own event binding. The result is written to #out for the spec.
export const state = { tokenCalls: 0, opened: [], created: [] };
export const getToken = () => {
  state.tokenCalls++;
  return fetch("/__token", { cache: "no-store" }).then((r) => r.text());
};
export const baseUrl = location.origin;
export function record(kind, detail) {
  state[kind].push(detail);
  const out = document.getElementById("out");
  if (out) out.textContent = JSON.stringify({ tokenCalls: state.tokenCalls, opened: state.opened, created: state.created });
  window.__s1 = state;
}
