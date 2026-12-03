// Just enough DOM for the element: node:test has none, and a DOM library would be a new dependency.
class FakeNode {
  children: FakeElement[] = [];
  textContent = "";
  attrs = new Map<string, string>();
  tag = "";
  setAttribute(k: string, v: string) { this.attrs.set(k, v); }
  getAttribute(k: string) { return this.attrs.get(k) ?? null; }
  append(...n: FakeElement[]) { this.children.push(...n); }
  replaceChildren(...n: FakeElement[]) { this.children = n; }
}
type FakeElement = FakeNode;

class FakeShadow extends FakeNode { adoptedStyleSheets: unknown[] = []; }

class FakeEvent {
  type: string;
  detail: unknown;
  constructor(type: string, init: { detail?: unknown } = {}) { this.type = type; this.detail = init.detail; }
}

class FakeHTMLElement extends FakeNode {
  static observedAttributes: string[] = [];
  isConnected = false;
  shadowRoot: FakeShadow | null = null;
  #listeners = new Map<string, Array<(e: FakeEvent) => void>>();
  attachShadow() { this.shadowRoot = new FakeShadow(); return this.shadowRoot; }
  addEventListener(t: string, f: (e: FakeEvent) => void) { this.#listeners.set(t, [...(this.#listeners.get(t) ?? []), f]); }
  dispatchEvent(e: FakeEvent) { for (const f of this.#listeners.get(e.type) ?? []) f(e); return true; }
  setAttribute(k: string, v: string) {
    const old = this.getAttribute(k);
    super.setAttribute(k, v);
    const ctor = this.constructor as typeof FakeHTMLElement & { prototype: { attributeChangedCallback?: (n: string, o: unknown, v: string) => void } };
    if (ctor.observedAttributes.includes(k)) (this as unknown as { attributeChangedCallback?: (n: string, o: unknown, v: string) => void }).attributeChangedCallback?.(k, old, v);
  }
  connect() { this.isConnected = true; (this as unknown as { connectedCallback?: () => void }).connectedCallback?.(); }
}

export class FakeStorage {
  calls: string[] = [];
  getItem(k: string) { this.calls.push(`get ${k}`); return null; }
  setItem(k: string, v: string) { this.calls.push(`set ${k}=${v}`); }
  removeItem(k: string) { this.calls.push(`remove ${k}`); }
  clear() { this.calls.push("clear"); }
  key() { this.calls.push("key"); return null; }
  get length() { this.calls.push("length"); return 0; }
}

const registry = new Map<string, unknown>();

export function installDom() {
  const g = globalThis as Record<string, unknown>;
  g.HTMLElement = FakeHTMLElement;
  g.CustomEvent = FakeEvent;
  g.CSSStyleSheet = class { text = ""; replaceSync(t: string) { this.text = t; } };
  g.document = { createElement: (tag: string) => Object.assign(new FakeNode(), { tag }) };
  g.customElements = { get: (n: string) => registry.get(n), define: (n: string, c: unknown) => void registry.set(n, c) };
  const local = new FakeStorage();
  const session = new FakeStorage();
  g.localStorage = local;
  g.sessionStorage = session;
  return { local, session };
}

/** Walks a fake tree for the first node whose `part` attribute matches. */
export function findPart(n: FakeNode, part: string): FakeNode | undefined {
  if (n.getAttribute("part") === part) return n;
  for (const c of n.children) { const f = findPart(c, part); if (f) return f; }
  return undefined;
}
