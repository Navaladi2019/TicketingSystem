import { tok } from "./tokens.ts";

/**
 * v2 theming surface: only `var(--nava-x, <fallback>)` (never a declaration of `--nava-*`), container queries, no automatic dark switch.
 * Paints on `surface`, never on `color-bg` (v1's meaning of it changed).
 */
export const CSS_V2 = `
:host { display: block; container-type: inline-size; font-family: ${tok("font-family-sans")}; font-size: ${tok("font-size-body")}; line-height: ${tok("line-height-body")}; color: ${tok("color-text")}; }
* { box-sizing: border-box; }
[hidden] { display: none !important; }
[part~="header"] { display: flex; align-items: center; justify-content: space-between; gap: ${tok("space-8")}; margin-block-end: ${tok("space-12")}; }
[part~="title"] { margin: 0; font-size: ${tok("font-size-title")}; line-height: ${tok("line-height-title")}; font-weight: ${tok("font-weight-semibold")}; }
[part~="list"] { list-style: none; margin: 0; padding: 0; background: ${tok("color-surface")}; border: ${tok("border-width-default")} solid ${tok("color-border")}; border-radius: ${tok("radius-lg")}; }
[part~="row"] { display: flex; align-items: center; justify-content: space-between; gap: ${tok("space-12")}; width: 100%; padding: ${tok("space-12")} ${tok("space-16")}; background: transparent; border: 0; border-block-end: ${tok("border-width-default")} solid ${tok("color-border")}; color: inherit; font: inherit; text-align: start; text-decoration: none; cursor: pointer; min-height: 44px; }
[part~="row"]:hover { background: ${tok("color-surface-sunken")}; }
[part~="row-title"] { font-weight: ${tok("font-weight-medium")}; }
[part~="row-meta"] { color: ${tok("color-text-2")}; font-size: ${tok("font-size-callout")}; }
[part~="status"] { display: inline-flex; align-items: center; gap: ${tok("space-4")}; padding: 2px ${tok("space-8")}; border-radius: ${tok("radius-pill")}; font-size: ${tok("font-size-caption")}; font-weight: ${tok("font-weight-medium")}; }
[part~="status"]::before { content: ""; width: 8px; height: 8px; border-radius: ${tok("radius-pill")}; background: currentColor; }
[part~="status-open"] { background: ${tok("color-accent-subtle")}; color: ${tok("color-accent-text")}; }
[part~="status-closed"] { background: ${tok("color-success-subtle")}; color: ${tok("color-success")}; }
[part~="empty"] { padding: ${tok("space-24")}; text-align: center; color: ${tok("color-text-2")}; }
[part~="skeleton"] { height: 44px; border-radius: ${tok("radius-md")}; background: ${tok("color-surface-sunken")}; }
[part~="banner"] { padding: ${tok("space-12")}; border-radius: ${tok("radius-md")}; background: ${tok("color-success-subtle")}; color: ${tok("color-text")}; border: ${tok("border-width-default")} solid ${tok("color-success")}; }
[part~="error-summary"] { padding: ${tok("space-12")}; border-radius: ${tok("radius-md")}; background: ${tok("color-danger-subtle")}; color: ${tok("color-danger")}; border: ${tok("border-width-default")} solid ${tok("color-danger")}; margin-block-end: ${tok("space-12")}; }
[part~="field"] { display: flex; flex-direction: column; gap: ${tok("space-4")}; margin-block-end: ${tok("space-16")}; border: 0; padding: 0; min-width: 0; }
fieldset[part~="field"] { border: ${tok("border-width-default")} solid ${tok("color-border")}; border-radius: ${tok("radius-md")}; padding: ${tok("space-12")}; }
[part~="label"] { font-weight: ${tok("font-weight-medium")}; }
[part~="hint"] { color: ${tok("color-text-2")}; font-size: ${tok("font-size-callout")}; }
[part~="label"] [part~="hint"] { font-size: inherit; font-weight: normal; }
[part~="input"] { min-height: 44px; padding: ${tok("space-8")} ${tok("space-12")}; background: ${tok("color-surface")}; color: inherit; font: inherit; border: ${tok("border-width-default")} solid ${tok("color-border-strong")}; border-radius: ${tok("radius-md")}; }
[part~="input"][type="checkbox"] { min-height: 24px; width: 24px; }
[part~="invalid"] { border-color: ${tok("color-danger")}; }
[part~="field-error"] { color: ${tok("color-danger")}; font-size: ${tok("font-size-callout")}; }
[part~="button"] { min-height: 44px; min-width: 44px; padding: ${tok("space-8")} ${tok("space-16")}; border-radius: ${tok("radius-md")}; border: ${tok("border-width-default")} solid transparent; font: inherit; font-weight: ${tok("font-weight-medium")}; cursor: pointer; }
[part~="primary"] { background: ${tok("color-accent")}; color: ${tok("color-on-accent")}; }
[part~="primary"]:hover { background: ${tok("color-accent-hover")}; }
[part~="secondary"] { background: ${tok("color-surface")}; color: ${tok("color-text")}; border-color: ${tok("color-border-strong")}; }
[part~="ghost"] { background: transparent; color: ${tok("color-accent-text")}; }
[part~="danger"] { background: ${tok("color-danger")}; color: ${tok("color-text-inv")}; }
[part~="button"][disabled] { opacity: 0.6; cursor: not-allowed; }
[part~="button"]:focus-visible, [part~="row"]:focus-visible, [part~="input"]:focus-visible { outline: ${tok("border-width-focus")} solid ${tok("color-focus")}; outline-offset: 3px; }
[part~="timeline"] { list-style: none; margin: 0 0 ${tok("space-16")}; padding: 0; display: flex; flex-direction: column; gap: ${tok("space-8")}; }
[part~="entry"] { padding: ${tok("space-12")}; background: ${tok("color-surface")}; border: ${tok("border-width-default")} solid ${tok("color-border")}; border-radius: ${tok("radius-md")}; overflow-wrap: anywhere; }
[part~="entry"] p { margin: ${tok("space-4")} 0 0; white-space: pre-wrap; }
[part~="entry-author"] { font-weight: ${tok("font-weight-medium")}; margin-inline-end: ${tok("space-8")}; }
[part~="entry-time"] { color: ${tok("color-text-2")}; font-size: ${tok("font-size-caption")}; }
[part~="composer"] { display: flex; flex-direction: column; gap: ${tok("space-8")}; margin-block-end: ${tok("space-16")}; }
textarea[part~="input"] { min-height: 96px; resize: vertical; }
[part~="details"] { margin: 0 0 ${tok("space-16")}; display: grid; gap: ${tok("space-8")}; }
[part~="details-row"] { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); gap: ${tok("space-8")}; overflow-wrap: anywhere; }
[part~="details-row"] dt { color: ${tok("color-text-2")}; }
[part~="details-row"] dd { margin: 0; }
[part~="actions"] { display: flex; flex-wrap: wrap; gap: ${tok("space-8")}; }
@media (prefers-reduced-motion: no-preference) { [part~="row"], [part~="button"] { transition: background ${tok("motion-fast")}; } }
@container (max-width: 640px) { [part~="row"] { flex-direction: column; align-items: flex-start; } [part~="details-row"] { grid-template-columns: 1fr; } }
`;

let sheet: CSSStyleSheet | undefined;
/** One constructable sheet per document; styles reach the shadow root only through adoptedStyleSheets (CSP: no inline style). */
export function styleSheetV2(): CSSStyleSheet {
  if (!sheet) {
    sheet = new CSSStyleSheet();
    sheet.replaceSync(CSS_V2);
  }
  return sheet;
}
