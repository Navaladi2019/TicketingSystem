// Loaded first by the e2e host page (TICK-836, CI-E9). Records every CSP violation and every
// nava-error / nava-created event in window globals the Playwright tests read.
window.__csp = [];
window.__navaErrors = [];
window.__navaCreated = [];
document.addEventListener("securitypolicyviolation", function (e) {
  window.__csp.push({ directive: e.effectiveDirective || e.violatedDirective, blocked: String(e.blockedURI || ""), sample: String(e.sample || ""), source: String(e.sourceFile || "") });
});
document.addEventListener("nava-error", function (e) {
  var d = e.detail || {};
  window.__navaErrors.push({ status: d.status, code: d.code, detail: d.detail });
});
document.addEventListener("nava-created", function (e) {
  window.__navaCreated.push(e.detail);
});
