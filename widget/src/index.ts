import { NavaRecords } from "./element.ts";

export { NavaRecords, VIEWS } from "./element.ts";
export type { View, CreatedDetail } from "./element.ts";
export { NavaProblem } from "@nava/sdk";

/** Registers `<nava-records>` once; calling it again, or after another bundle registered it, is a no-op. */
export function defineNavaRecords(): void {
  if (!customElements.get("nava-records")) customElements.define("nava-records", NavaRecords);
}

defineNavaRecords();

export { renderCreateForm, readOnlyJson, fieldKind, optionsOf, ruleVisible } from "./render.ts";
export type { RenderResult, RenderedForm, JsonSchema, Kind, Rule, Option } from "./render.ts";
