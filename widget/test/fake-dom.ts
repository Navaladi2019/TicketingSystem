// Just enough DOM for the element: node:test has none, and a DOM library would be a new dependency.
class FakeNode {
  children: FakeElement[] = [];
  textContent = "";
  attrs = new Map<string, string>();
  tag = "";
  value = "";
  checked = false;
  hidden = false;
  selected = false;
  #nodeListeners = new Map<string, Array<(e: unknown) => void>>();
  setAttribute(k: string, v: string) { this.attrs.set(k, v); }
  getAttribute(k: string) { return this.attrs.get(k) ?? null; }
  removeAttribute(k: string) { this.attrs.delete(k); }
  hasAttribute(k: string) { return this.attrs.has(k); }
  append(...n: FakeElement[]) { this.children.push(...n); }
  addEventListener(t: string, f: (e: unknown) => void) { this.#nodeListeners.set(t, [...(this.#nodeListeners.get(t) ?? []), f]); }
  /** Test helper: fires the listeners a user interaction would. */
  fire(t: string, extra: Record<string, unknown> = {}): Record<string, any> {
    const ev: Record<string, any> = { type: t, target: this, defaultPrevented: false, preventDefault() { ev.defaultPrevented = true; }, ...extra };
    for (const f of this.#nodeListeners.get(t) ?? []) f(ev);
    return ev;
  }
  replaceChildren(...n: FakeElement[]) { this.children = n; }
  focus() { (globalThis as any).document.activeElement = this; }
}
type FakeElement = FakeNode;

class FakeShadow extends FakeNode { adoptedStyleSheets: unknown[] = []; }

class FakeEvent {
  type: string;
  detail: unknown;
  bubbles: boolean;
  composed: boolean;
  cancelable: boolean;
  defaultPrevented = false;
  constructor(type: string, init: { detail?: unknown; bubbles?: boolean; composed?: boolean; cancelable?: boolean } = {}) {
    this.type = type;
    this.detail = init.detail;
    this.bubbles = init.bubbles ?? false;
    this.composed = init.composed ?? false;
    this.cancelable = init.cancelable ?? false;
  }
  preventDefault() { if (this.cancelable) this.defaultPrevented = true; }
}

class FakeHTMLElement extends FakeNode {
  static observedAttributes: string[] = [];
  isConnected = false;
  shadowRoot: FakeShadow | null = null;
  #listeners = new Map<string, Array<(e: FakeEvent) => void>>();
  attachShadow() { this.shadowRoot = new FakeShadow(); return this.shadowRoot; }
  override addEventListener(t: string, f: (e: any) => void) { this.#listeners.set(t, [...(this.#listeners.get(t) ?? []), f]); }
  dispatchEvent(e: FakeEvent) { for (const f of this.#listeners.get(e.type) ?? []) f(e); return !e.defaultPrevented; }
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

/** Every node in the tree that satisfies `pred`, in document order. */
export function findAll(n: FakeNode, pred: (n: FakeNode) => boolean): FakeNode[] {
  return [...(pred(n) ? [n] : []), ...n.children.flatMap((c) => findAll(c, pred))];
}
