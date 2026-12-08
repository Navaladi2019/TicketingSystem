/** Theming surface (contract C7): `--nava-*` custom properties and the `part` names, both listed in the README. */
export const CSS = `
:host { display: block; font-family: var(--nava-font-family, system-ui, sans-serif); color: var(--nava-color-text, #1a1a1a); }
[part~="root"] { background: var(--nava-color-bg, transparent); border-radius: var(--nava-radius, 4px); padding: var(--nava-spacing, 8px); }
[part~="error"] { color: var(--nava-color-error, #b00020); border: 1px solid var(--nava-color-error, #b00020); border-radius: var(--nava-radius, 4px); padding: var(--nava-spacing, 8px); }
[part~="status"] { color: var(--nava-color-muted, #555); }
[hidden] { display: none !important; }
[part~="field"] { display: flex; flex-direction: column; gap: 2px; margin-bottom: var(--nava-spacing, 8px); }
[part~="field-error"] { color: var(--nava-color-error, #b00020); }
[part~="json"] { white-space: pre-wrap; font-family: monospace; overflow: auto; }
[part~="button"], [part~="next"], [part~="control"] { min-height: 44px; min-width: 44px; box-sizing: border-box; }
[part~="button"]:focus-visible, [part~="next"]:focus-visible, [part~="control"]:focus-visible, [part~="row"]:focus-visible, [part~="total"]:focus-visible { outline: 2px solid var(--nava-color-text, #1a1a1a); outline-offset: 2px; }
[part~="table"] { border-collapse: collapse; width: 100%; }
[part~="header"], [part~="cell"] { text-align: start; padding: var(--nava-spacing, 8px); vertical-align: top; }
[part~="fieldset"] { margin-bottom: var(--nava-spacing, 8px); }
[part~="empty"] { color: var(--nava-color-muted, #555); }
`;

/** One constructable sheet per document; styles reach the shadow root only through adoptedStyleSheets (CSP: no inline style). */
let sheet: CSSStyleSheet | undefined;
export function styleSheet(): CSSStyleSheet {
  if (!sheet) {
    sheet = new CSSStyleSheet();
    sheet.replaceSync(CSS);
  }
  return sheet;
}
