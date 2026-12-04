// The host's own script (TICK-836): a classic same-origin script that runs before the deferred
// module defines <nava-records>, so getToken lands on the element before its upgrade. The token
// comes from the dev server (/__token), as a host app would get it from its own session.
// Whether <nava-records> was already defined when this host script ran: the upgrade-order test
// requires false, or the page no longer exercises the pre-upgrade getToken path (TICK-832).
window.__definedBeforeHost = customElements.get("nava-records") !== undefined;
document.querySelector("nava-records").getToken = function () {
  return fetch("/__token", { cache: "no-store" }).then(function (r) {
    if (!r.ok) throw new Error("token endpoint answered HTTP " + r.status);
    return r.text();
  });
};
