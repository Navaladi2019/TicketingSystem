// Classic same-origin script (CSP: no inline script). Sets base-url and the getToken property on each v2 element; getToken is never an attribute.
for (const el of document.querySelectorAll("nava-my-requests, nava-raise")) {
  el.setAttribute("base-url", location.origin);
  el.getToken = function () {
    return fetch("/__token", { cache: "no-store" }).then(function (r) { return r.text(); });
  };
}
// Records every v2 event the way a host would: bubbling and composed events reach the document.
window.__events = [];
for (const name of ["nava-created", "nava-open", "nava-commented", "nava-transitioned"]) {
  document.addEventListener(name, function (e) {
    window.__events.push({ type: name, detail: e.detail, cancelable: e.cancelable, composed: e.composed, bubbles: e.bubbles, target: e.target.id });
  });
}
// A host that handles navigation itself cancels nava-open on #mine; #plain is left alone.
document.querySelector("#mine").addEventListener("nava-open", function (e) { e.preventDefault(); });
