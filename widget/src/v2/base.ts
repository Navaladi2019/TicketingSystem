import { createClient, NavaProblem } from "@nava/sdk";
import type { NavaClient } from "@nava/sdk";
import type { EventName } from "./contract.ts";
import { BaseElement, defineOnce } from "../ssr.ts";
import { styleSheetV2 } from "./styles.ts";


export { BaseElement, defineOnce };
/** `rejected` is the token the API just refused (a 401): the host must not return it again. */
export type GetToken = (ctx?: { rejected: string }) => Promise<string>;

export function el<K extends keyof HTMLElementTagNameMap>(tag: K, part?: string, text?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (part) e.setAttribute("part", part);
  if (text !== undefined) e.textContent = text; // text only (SEC-S3): never innerHTML
  return e;
}

/**
 * Shared plumbing of the v2 elements: one shadow root, one adopted sheet, the `getToken` JS property (never an attribute),
 * an SDK client built from it, a refresh generation counter, and event helpers whose `detail` is built from ids only.
 */
export abstract class V2Element extends BaseElement {
  #getToken: GetToken | undefined;
  #client: NavaClient | undefined;
  #connected = false;
  #run = 0;
  protected readonly root: HTMLElement;

  constructor() {
    super();
    const shadow = this.attachShadow({ mode: "open" });
    shadow.adoptedStyleSheets = [styleSheetV2()];
    this.root = document.createElement("div");
    shadow.append(this.root);
  }

  get getToken(): GetToken | undefined {
    return this.#getToken;
  }
  /**
   * Setting a function when the element already has one only replaces it: the client calls the current function, so a host that
   * re-renders with a new inline `getToken` neither reloads the element nor loses what the user typed. Setting `undefined` clears the
   * element (nothing of the previous user stays on screen, late responses are dropped), and the next function loads it fresh.
   */
  set getToken(fn: GetToken | undefined) {
    const had = this.#getToken !== undefined;
    // Anything that is not a function is a sign-out: `undefined`, `null`, and `false` from `signedIn && fn` in a plain JavaScript host.
    this.#getToken = typeof fn === "function" ? fn : undefined;
    if (typeof fn !== "function") {
      this.#run++;
      this.#client = undefined;
      if (this.#connected) this.root.replaceChildren();
      return;
    }
    if (!had && this.#connected) this.refresh();
  }

  protected get client(): NavaClient | undefined {
    if (!this.#client && this.getAttribute("base-url")) {
      // Reads the current getToken on every call, so replacing the function never needs a new client. A client is tied to its session: once
      // cleared it is no longer `this.#client`, so a 401 retry still in flight can never fetch the next user's token and re-send this user's request.
      const client: NavaClient = createClient({
        baseUrl: this.getAttribute("base-url")!,
        // The session is checked again after the host's function resolves: a switch during a token refresh must not hand the next user's token to this user's request.
        getToken: async (ctx) => {
          const fn = this.#client === client ? this.#getToken : undefined;
          const token = fn && (await fn(ctx));
          if (!token || this.#client !== client) throw new Error("getToken was cleared");
          return token;
        },
      });
      this.#client = client;
    }
    return this.#client;
  }

  connectedCallback(): void {
    // A property set before the element was upgraded hides the accessor: restore it and keep the value.
    if (Object.prototype.hasOwnProperty.call(this, "getToken")) {
      const v = (this as unknown as Record<string, unknown>).getToken as GetToken | undefined;
      delete (this as unknown as Record<string, unknown>).getToken;
      this.#getToken = v;
    }
    this.#connected = true;
    this.refresh();
  }
  disconnectedCallback(): void {
    this.#connected = false;
    this.#run++;
  }
  attributeChangedCallback(name: string): void {
    if (name === "base-url") this.#client = undefined;
    if (this.#connected) this.refresh();
  }

  /** The attributes and `getToken` the element needs, or the message to show when one is missing. */
  protected missing(attrs: readonly string[]): string | undefined {
    if (!this.#getToken) return `getToken is required: set the getToken property on <${this.localName}>`;
    if (!this.getAttribute("base-url")) return "base-url attribute is required";
    for (const a of attrs) if (!this.getAttribute(a)) return `${a} attribute is required`;
    return undefined;
  }

  protected refresh(): void {
    const run = ++this.#run;
    const problem = this.configProblem();
    if (problem) {
      this.show("error-summary", problem, "alert");
      this.emitError(new NavaProblem({ status: 0, code: "client_config", title: "invalid configuration", detail: problem }));
      return;
    }
    void this.load(() => run === this.#run).catch((err) => {
      if (run === this.#run) this.fail(err);
    });
  }

  protected abstract configProblem(): string | undefined;
  protected abstract load(current: () => boolean): Promise<void>;

  /** Replaces the root with one text node in one part. Inline `role=status`/`alert`, never a toast. */
  protected show(part: string, text: string, role?: "status" | "alert"): HTMLElement {
    const e = el("div", part, text);
    if (role) e.setAttribute("role", role);
    this.root.replaceChildren(e);
    return e;
  }

  protected fail(err: unknown): NavaProblem {
    const problem = this.emitError(err);
    this.show("error-summary", problem.detail || problem.title || problem.code, "alert");
    return problem;
  }

  /**
   * Fires `nava-error` (v1 shape) and returns the problem. Only a server problem (NavaProblem) keeps its text. Anything else gets fixed text:
   * an engine error can quote the host's getToken value (a malformed token in Headers.set), and the host's own message can hold a secret.
   */
  protected emitError(err: unknown): NavaProblem {
    const problem = err instanceof NavaProblem ? err : new NavaProblem({ status: 0, code: "client_error", title: "request failed", detail: "The request could not be completed." });
    this.dispatchEvent(new CustomEvent("nava-error", { detail: problem, bubbles: true, composed: true }));
    return problem;
  }

  /** Fires a v2 event. Returns false when a listener cancelled it. `detail` is built from ids and a state only. */
  protected emit(name: Exclude<EventName, "nava-error">, detail: Record<string, string>, cancelable = false): boolean {
    return this.dispatchEvent(new CustomEvent(name, { detail, bubbles: true, composed: true, cancelable }));
  }
}
