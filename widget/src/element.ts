import { createClient, NavaProblem } from "@nava/sdk";
import type { NavaClient } from "@nava/sdk";
import { BaseElement } from "./ssr.ts";
import { styleSheet } from "./styles.ts";
import { renderCreate, renderList, renderRecord } from "./views.ts";

export type View = "list" | "record" | "create";
export const VIEWS: readonly View[] = ["list", "record", "create"];

export interface CreatedDetail {
  id: string;
  number: string;
}

/**
 * `<nava-records>` (contract C7).
 * Attributes: base-url, entity, view (list|record|create), record-id.
 * Property: getToken (required). Events: nava-created {id, number}, nava-error {NavaProblem}.
 * The element never logs in and never keeps the token: getToken is handed to the SDK, which calls it per request.
 */
export class NavaRecords extends BaseElement {
  static observedAttributes = ["base-url", "entity", "view", "record-id"];

  #getToken: (() => Promise<string>) | undefined;
  #client: NavaClient | undefined;
  #root: HTMLElement;
  #run = 0;
  // Set once connectedCallback has adopted an early getToken. During an upgrade the browser runs attributeChangedCallback for every
  // present attribute first, while isConnected is already true; refreshing then would report a false "getToken is required".
  #connected = false;

  constructor() {
    super();
    const shadow = this.attachShadow({ mode: "open" });
    shadow.adoptedStyleSheets = [styleSheet()];
    this.#root = document.createElement("div");
    this.#root.setAttribute("part", "root");
    shadow.append(this.#root);
  }

  get getToken(): (() => Promise<string>) | undefined {
    return this.#getToken;
  }
  set getToken(fn: (() => Promise<string>) | undefined) {
    this.#getToken = fn;
    this.#client = undefined;
    if (this.#connected) void this.#refresh();
  }

  /** The SDK client for this element; undefined until getToken and base-url are set. */
  protected get client(): NavaClient | undefined {
    if (!this.#client && this.#getToken && this.getAttribute("base-url")) {
      this.#client = createClient({ baseUrl: this.getAttribute("base-url")!, getToken: this.#getToken });
    }
    return this.#client;
  }

  connectedCallback(): void {
    this.#upgradeProperty("getToken");
    this.#connected = true;
    void this.#refresh();
  }

  disconnectedCallback(): void {
    this.#connected = false;
  }

  /** A property set on the element before it was upgraded is an own property that hides the accessor: restore the accessor and keep the value. The caller refreshes, so the setter's refresh is skipped. */
  #upgradeProperty(name: "getToken"): void {
    if (Object.prototype.hasOwnProperty.call(this, name)) {
      const value = (this as unknown as Record<string, unknown>)[name];
      delete (this as unknown as Record<string, unknown>)[name];
      this.#getToken = value as (() => Promise<string>) | undefined;
      this.#client = undefined;
    }
  }

  attributeChangedCallback(name: string): void {
    if (name === "base-url") this.#client = undefined;
    if (this.#connected) void this.#refresh();
  }

  /** Shows a message in the error part and fires `nava-error`. Later views call this for every failure. */
  fail(err: unknown): void {
    const problem = this.report(err);
    this.#show("error", problem.detail || problem.title || problem.code);
  }

  /** Fires `nava-error` and returns the problem, leaving the current view in place. */
  report(err: unknown): NavaProblem {
    const problem =
      err instanceof NavaProblem
        ? err
        : // Fixed text: an engine error can quote the host's getToken value (a malformed token in Headers.set), and the host's own message can hold a secret.
          new NavaProblem({ status: 0, code: "client_error", title: "request failed", detail: "The request could not be completed." });
    this.dispatchEvent(new CustomEvent("nava-error", { detail: problem, bubbles: true, composed: true }));
    return problem;
  }

  /** Fires `nava-created` once a record is created (called by the create view). */
  created(detail: CreatedDetail): void {
    this.dispatchEvent(new CustomEvent("nava-created", { detail, bubbles: true, composed: true }));
  }

  /** Replaces the content of the root with one part. Text only: nothing is parsed as markup. */
  #show(part: string, text: string): void {
    const el = document.createElement("div");
    el.setAttribute("part", part);
    if (part === "error") el.setAttribute("role", "alert");
    if (part === "status") el.setAttribute("role", "status");
    el.textContent = text;
    this.#root.replaceChildren(el);
  }

  #config(): { entity: string; view: View; recordId: string | null } | string {
    if (!this.#getToken) return "getToken is required: set the getToken property on <nava-records>";
    if (!this.getAttribute("base-url")) return "base-url attribute is required";
    const entity = this.getAttribute("entity");
    if (!entity) return "entity attribute is required";
    const view = this.getAttribute("view") ?? "list";
    if (!(VIEWS as readonly string[]).includes(view)) return `view must be one of ${VIEWS.join(", ")}`;
    const recordId = this.getAttribute("record-id");
    if (view === "record" && !recordId) return "record-id attribute is required for view=record";
    return { entity, view: view as View, recordId };
  }

  async #refresh(): Promise<void> {
    const run = ++this.#run;
    const cfg = this.#config();
    if (typeof cfg === "string") {
      // A configuration mistake is shown, and reported to the host, but never opens a login.
      this.#show("error", cfg);
      this.dispatchEvent(
        new CustomEvent("nava-error", {
          detail: new NavaProblem({ status: 0, code: "client_config", title: "invalid configuration", detail: cfg }),
          bubbles: true,
          composed: true,
        }),
      );
      return;
    }
    this.#show("status", "Loading…");
    try {
      const ctx = { client: this.client!, entity: cfg.entity, root: this.#root, current: () => run === this.#run, fail: (e: unknown) => this.fail(e), report: (e: unknown) => this.report(e), created: (d: CreatedDetail) => this.created(d) };
      if (cfg.view === "record") await renderRecord(ctx, cfg.recordId!);
      else if (cfg.view === "create") await renderCreate(ctx);
      else await renderList(ctx);
    } catch (err) {
      if (run === this.#run) this.fail(err);
    }
  }
}
