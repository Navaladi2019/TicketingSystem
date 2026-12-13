/**
 * SSR-safe base class (ADR-007-A2 TA-C1): declaring an element class must not throw where there is no DOM (Node, Next.js, Nuxt, Angular SSR).
 * The constructors only run in a browser, where `HTMLElement` exists.
 */
export const BaseElement = (typeof HTMLElement === "undefined" ? class {} : HTMLElement) as typeof HTMLElement;

/** Defines `name` only when the platform has a registry and the name is free (another bundle or version may have registered it). */
export function defineOnce(name: string, ctor: CustomElementConstructor): void {
  if (typeof customElements === "undefined") return;
  if (!customElements.get(name)) customElements.define(name, ctor);
}
