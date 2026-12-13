import { NavaProblem } from "@nava/sdk";
import type { NavaRecord } from "@nava/sdk";
import { V2Element, defineOnce, el } from "./base.ts";
import { fieldKind } from "../render.ts";
import type { JsonSchema } from "../render.ts";

/** States that read as "closed". Tenant states carry no category yet (ADR-007-A2 RR-A2-2), so this is presentation only: colour plus dot plus the word. */
export const CLOSED = new Set(["resolved", "closed", "cancelled", "canceled", "done", "completed", "rejected"]);

const PROBE = "https://href-probe.invalid";

/**
 * Substitutes `{record_id}` and accepts the result only if the URL parser agrees it is safe: a relative path on the host's own origin, or an http(s) URL.
 * Checking the raw string is not enough: the parser drops tabs, CR, LF and leading C0 controls and reads "\\" as "/" (`java<TAB>script:`, `/\\evil.test`).
 * So control characters and backslashes are refused outright, and the rest is parsed with `new URL()` and its result checked.
 */
export function hrefFor(template: string, recordId: string): string | undefined {
  const href = template.replaceAll("{record_id}", encodeURIComponent(recordId));
  if (/[\u0000-\u0020\u007f-\u009f\\\\]/.test(href)) return undefined;
  let url: URL;
  try {
    url = new URL(href, PROBE);
  } catch {
    return undefined;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return undefined;
  // A template with no scheme of its own must stay on the host's origin: "//evil.test/x" would not.
  const hasScheme = /^[a-z][a-z0-9+.-]*:/i.test(href);
  if (!hasScheme && url.origin !== PROBE) return undefined;
  return href;
}

/** The type's form: `form_schema ?? schema` from `GET /entity-types/{key}` (the same rule as `<nava-raise>`). */
export const formSchemaOf = (type: unknown): JsonSchema | undefined => {
  const t = type as { form_schema?: unknown; schema?: unknown } | undefined;
  return (t?.form_schema ?? t?.schema) as JsonSchema | undefined;
};

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

/** The portal's `summaryOf` (console/src/shared/raise/data.ts): the first non-empty text/textarea property in schema order; the record's number when there is none. */
export const titleOf = (r: NavaRecord, schema?: JsonSchema): string => {
  const props = isObj((schema as { properties?: unknown } | undefined)?.properties) ? (schema as { properties: Record<string, unknown> }).properties : {};
  for (const [key, p] of Object.entries(props)) {
    const v = r.data[key];
    if (typeof v === "string" && v !== "" && isObj(p) && ["text", "textarea"].includes(fieldKind(p as JsonSchema))) return v;
  }
  return r.number;
};

/** True for a click that must keep its browser meaning (new tab, new window, download): Ctrl, Cmd, Shift, Alt or a non-primary button. */
export function isModified(e: { ctrlKey?: boolean; metaKey?: boolean; shiftKey?: boolean; altKey?: boolean; button?: number }): boolean {
  return !!(e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || (e.button ?? 0) !== 0);
}

/**
 * `<nava-my-requests entity [href-template]>` (ADR-007-A2 A2-3, A2-7). "Mine" is `GET /me` -> `filter[requester]=<user_id>`; the server's ACL still scopes rows.
 * A plain click or Enter on a row fires the cancelable `nava-open {entity, record_id}`. With `href-template` rows are links, followed unless the host cancels.
 * Modified clicks never fire `nava-open`. The element never touches `location` or `history`.
 */
export class NavaMyRequests extends V2Element {
  static observedAttributes = ["base-url", "entity", "href-template"];
  #list: HTMLElement | undefined;
  #rows = 0;

  protected configProblem(): string | undefined {
    return this.missing(["entity"]);
  }

  protected async load(current: () => boolean): Promise<void> {
    const entity = this.getAttribute("entity")!;
    const client = this.client!;
    const skeleton = el("div", "skeleton");
    skeleton.setAttribute("role", "status");
    skeleton.setAttribute("aria-label", "Loading");
    this.root.replaceChildren(skeleton);
    let page;
    let schema: JsonSchema | undefined;
    try {
      const me = await client.me.get();
      if (!current()) return;
      // One type read per list, not per row. A type that cannot be read leaves rows titled by their number.
      const [first, type] = await Promise.all([
        client.records.listPage(entity, { filter: { requester: me.user_id } }),
        client.entityTypes.get(entity).then(formSchemaOf, () => undefined),
      ]);
      page = first;
      schema = type;
    } catch (err) {
      if (!current()) return;
      this.#problem(err);
      return;
    }
    if (!current()) return;
    const header = el("div", "header");
    header.append(el("h2", "title", "My requests"));
    const list = el("ul", "list");
    list.setAttribute("role", "list");
    this.#list = list;
    this.#rows = 0;
    this.root.replaceChildren(header);
    this.#append(entity, page.items, schema);
    this.root.append(this.#rows === 0 ? el("div", "empty", "You have no requests yet.") : list);
    this.#more(entity, page.next_cursor ?? undefined, current, schema);
  }

  #problem(err: unknown): void {
    const p = this.emitError(err);
    // Another tenant's entity (or one that does not exist) is the same 404: show the not-found state, with nothing that names it.
    if (p instanceof NavaProblem && p.status === 404) this.show("empty", "Not found", "status");
    else this.show("error-summary", p.detail || p.title || p.code, "alert");
  }

  #more(entity: string, cursor: string | undefined, current: () => boolean, schema: JsonSchema | undefined): void {
    if (!cursor || this.#rows === 0) return;
    const more = el("button", "button ghost", "Load more");
    more.setAttribute("type", "button");
    // A failed page is shown here, inline and as an alert, as well as fired as nava-error: the list above stays.
    const failed = el("div", "error-summary");
    failed.setAttribute("role", "alert");
    failed.hidden = true;
    more.addEventListener("click", () => {
      more.setAttribute("disabled", "");
      failed.hidden = true;
      void (async () => {
        try {
          const me = await this.client!.me.get();
          const page = await this.client!.records.listPage(entity, { filter: { requester: me.user_id }, cursor });
          if (!current()) return;
          this.#append(entity, page.items, schema);
          this.root.replaceChildren(...Array.from(this.root.children).filter((c) => c !== more && c !== failed));
          this.#more(entity, page.next_cursor ?? undefined, current, schema);
        } catch (err) {
          if (!current()) return;
          const p = this.emitError(err);
          failed.textContent = p.detail || p.title || p.code;
          failed.hidden = false;
          more.removeAttribute("disabled");
        }
      })();
    });
    this.root.append(failed, more);
  }

  #append(entity: string, items: readonly NavaRecord[], schema: JsonSchema | undefined): void {
    const template = this.getAttribute("href-template");
    for (const r of items) {
      const href = template ? hrefFor(template, r.id) : undefined;
      const row = href ? el("a", "row") : el("button", "row");
      if (href) row.setAttribute("href", href);
      else row.setAttribute("type", "button");
      const text = el("span");
      text.append(el("span", "row-title", titleOf(r, schema)));
      const meta = el("span", "row-meta", ` ${r.number}`);
      text.append(meta);
      row.append(text);
      if (r.state) {
        const tone = CLOSED.has(r.state.toLowerCase()) ? "status status-closed" : "status status-open";
        row.append(el("span", tone, r.state));
      }
      row.addEventListener("click", (e) => {
        if (isModified(e as MouseEvent)) return; // the browser's own meaning: new tab, new window
        const proceed = this.emit("nava-open", { entity, record_id: r.id }, true);
        // A cancelled nava-open means the host handles navigation itself; a link must not also be followed.
        if (!proceed) (e as Event).preventDefault();
      });
      const li = el("li");
      li.append(row);
      this.#list!.append(li);
      this.#rows++;
    }
  }
}

defineMyRequests();
export function defineMyRequests(): void {
  defineOnce("nava-my-requests", NavaMyRequests);
}
