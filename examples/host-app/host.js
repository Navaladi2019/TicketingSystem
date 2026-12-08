// @ts-check
// The sample host page (TICK-838). It signs the user in as the registered host app with the
// tenant's pair (pkce.js), keeps the tokens in memory, and puts <nava-records> on the page with
// getToken set before the element is attached. The view is chosen from the address-bar hash:
//   #view=list   #view=create   #view=record&id=<id>[&entity=<key>]
// The widget itself is loaded by index.html from the platform URL with its SRI hash.
import { beginSignIn, completeSignIn, tokenSource } from "./pkce.js";

/**
 * /config.json, written by whoever deploys the host (the S26 kit writes it from the D13 answers):
 * @typedef {object} HostConfig
 * @property {string} platform_url   the API origin, also <nava-records base-url>
 * @property {string} issuer
 * @property {string} client_id
 * @property {string} redirect_uri
 * @property {string} entity         the entity type key for list and record
 * @property {string} [create_entity] the entity type key for create (default: entity)
 * @property {Array<{ id: string, label: string, pair: import("./pkce.js").HostPair }>} tenants
 */

const stats = { getToken: 0, refresh: 0, signedIn: "", subject: "" };
// For the S26 kit and the cross-origin tests: what the host has done so far. No token is exposed.
Object.defineProperty(window, "__host", { value: stats });

const $ = (/** @type {string} */ id) => /** @type {HTMLElement} */ (document.getElementById(id));

/** @param {string} msg */
function showError(msg) {
  const e = $("host-error");
  e.textContent = msg;
  e.hidden = false;
}

/** @param {string} jwt */
function claims(jwt) {
  try {
    const p = jwt.split(".")[1].replace(/-/g, "+").replace(/_/g, "/");
    return JSON.parse(decodeURIComponent(escape(atob(p))));
  } catch {
    return {};
  }
}

async function main() {
  /** @type {HostConfig} */
  const cfg = await (await fetch("/config.json", { cache: "no-store" })).json();

  const picker = $("sign-in");
  for (const t of cfg.tenants) {
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = `Sign in to ${t.label}`;
    b.dataset.tenant = t.id;
    b.addEventListener("click", () => beginSignIn(cfg, t.pair, t.id).catch((e) => showError(String(e))));
    picker.append(b);
  }

  const done = await completeSignIn(cfg);
  if (!done) return;
  let session = done.session;
  const tenant = cfg.tenants.find((t) => t.id === done.tenant);
  const who = claims(session.access_token);
  stats.signedIn = done.tenant;
  stats.subject = who.email || who.preferred_username || "";
  picker.hidden = true;
  $("who").textContent = [stats.subject, tenant ? tenant.label : done.tenant].filter(Boolean).join(" · ");
  $("app").hidden = false;

  const getToken = tokenSource(cfg, () => session, (s) => { session = s; }, (ev) => { stats[ev === "token" ? "getToken" : "refresh"]++; });

  function render() {
    const q = new URLSearchParams(location.hash.replace(/^#/, ""));
    const view = q.get("view") === "create" ? "create" : q.get("view") === "record" && q.get("id") ? "record" : "list";
    const id = view === "record" ? /** @type {string} */ (q.get("id")) : "";
    const entity = q.get("entity") || (view === "create" ? cfg.create_entity || cfg.entity : cfg.entity);
    const el = document.createElement("nava-records");
    // getToken first, then the attributes, then attach: the element never sees a call without it.
    /** @type {any} */ (el).getToken = getToken;
    el.setAttribute("base-url", cfg.platform_url);
    el.setAttribute("entity", entity);
    el.setAttribute("view", view);
    if (id) el.setAttribute("record-id", id);
    $("widget").replaceChildren(el);
    for (const a of document.querySelectorAll("nav a")) a.toggleAttribute("aria-current", a.getAttribute("href") === `#view=${view}`);
  }
  window.addEventListener("hashchange", render);
  render();

  $("open").addEventListener("submit", (e) => {
    e.preventDefault();
    const v = /** @type {HTMLInputElement} */ ($("open-id")).value.trim();
    if (v) location.hash = new URLSearchParams({ view: "record", id: v }).toString();
  });
  document.addEventListener("nava-created", (e) => {
    const d = /** @type {CustomEvent<{ id: string, number: string }>} */ (e).detail;
    const a = /** @type {HTMLAnchorElement} */ ($("created"));
    a.href = `#${new URLSearchParams({ view: "record", entity: cfg.create_entity || cfg.entity, id: d.id })}`;
    a.textContent = `Open ${d.number}`;
    a.hidden = false;
  });
}

main().catch((e) => showError(e instanceof Error ? e.message : String(e)));
