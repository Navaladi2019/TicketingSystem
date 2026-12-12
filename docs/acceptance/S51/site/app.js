// @ts-check
// The S51 plain HTML page (TICK-1409; story TICK-1400 lines 1 to 4). No framework: the three v2 elements on `incident`,
// loaded from the platform's /embed/v2/ with their SRI hash (index.html), getToken set before each element is attached.
//
//   <nava-my-requests>  the requester's own incidents. A click fires nava-open: the page cancels it and shows that
//                       incident in <nava-request>. Ctrl/Cmd-click follows href-template (/?id=<id>) in a new tab.
//   <nava-raise>        raise an incident. On nava-created the page sets the list's entity again, which reloads it.
//   <nava-request>      one incident: timeline, comment box, details, Reopen / Cancel request.
//
// Every nava-* event is written to the "Events" panel, so the ids each one carries can be read off the page.
import { signIn } from "./signin.js";

const $ = (/** @type {string} */ id) => /** @type {HTMLElement} */ (document.getElementById(id));

/** @param {string} msg */
function showError(msg) {
  const e = $("host-error");
  e.textContent = msg;
  e.hidden = false;
}

async function main() {
  /** @type {import("./signin.js").SiteConfig} */
  const cfg = await (await fetch("/config.json", { cache: "no-store" })).json();
  const { getToken, email } = await signIn(cfg);
  $("who").textContent = `${email} · acme`;
  $("app").hidden = false;

  /** getToken first, then the attributes, then attach: the element never runs without it. */
  const make = (/** @type {string} */ tag, /** @type {Record<string, string>} */ attrs) => {
    const el = document.createElement(tag);
    /** @type {any} */ (el).getToken = getToken;
    el.setAttribute("base-url", cfg.platform_url);
    el.setAttribute("entity", cfg.entity);
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
    return el;
  };
  const list = make("nava-my-requests", { "href-template": "/?id={record_id}" });
  const raise = make("nava-raise", {});
  const request = make("nava-request", {});
  $("list").append(list);
  $("raise").append(raise);

  /** @param {string} id */
  const show = (id) => {
    request.setAttribute("record-id", id);
    if (!request.isConnected) $("request").replaceChildren(request);
  };
  const wanted = new URLSearchParams(location.search).get("id");
  if (wanted) show(wanted);

  const log = $("events");
  for (const name of ["nava-open", "nava-created", "nava-commented", "nava-transitioned", "nava-error"]) {
    document.addEventListener(name, (e) => {
      const line = document.createElement("li");
      line.textContent = `${name} ${JSON.stringify(/** @type {CustomEvent} */ (e).detail)}`;
      log.prepend(line);
    });
  }
  // Line 1: the page handles navigation itself, so it cancels nava-open (no link is followed) and shows the incident.
  list.addEventListener("nava-open", (e) => {
    e.preventDefault();
    const d = /** @type {CustomEvent<{ record_id: string }>} */ (e).detail;
    history.pushState(null, "", `/?id=${encodeURIComponent(d.record_id)}`);
    show(d.record_id);
  });
  // Line 2: the list does not notice a new record by itself; setting entity again reloads it.
  raise.addEventListener("nava-created", () => list.setAttribute("entity", cfg.entity));
  // A status change in <nava-request> (line 3) shows in the list too.
  request.addEventListener("nava-transitioned", () => list.setAttribute("entity", cfg.entity));

  // Line 4: switch the brand theme (theme.css, html.brand) on and off to see the buttons recolour.
  const brand = /** @type {HTMLInputElement | null} */ (document.getElementById("brand"));
  if (brand) brand.addEventListener("change", () => document.documentElement.classList.toggle("brand", brand.checked));
}

main().catch((e) => showError(e instanceof Error ? e.message : String(e)));
