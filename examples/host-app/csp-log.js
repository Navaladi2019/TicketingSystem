// Loaded first by the sample host page (TICK-838): every CSP violation goes to window.__csp and
// the console, so "zero violations" can be read off the page. The nava-error and nava-created
// events are kept too, for the S26 kit and the cross-origin tests.
window.__csp = [];
window.__navaErrors = [];
window.__navaCreated = [];
document.addEventListener("securitypolicyviolation", function (e) {
  var v = { directive: e.effectiveDirective || e.violatedDirective, blocked: String(e.blockedURI || ""), sample: String(e.sample || ""), source: String(e.sourceFile || "") };
  window.__csp.push(v);
  console.error("securitypolicyviolation " + JSON.stringify(v));
});
document.addEventListener("nava-error", function (e) {
  var d = e.detail || {};
  window.__navaErrors.push({ status: d.status, code: d.code, detail: d.detail });
});
document.addEventListener("nava-created", function (e) {
  window.__navaCreated.push(e.detail);
});
