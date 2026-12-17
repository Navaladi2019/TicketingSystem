import type { FieldError, NavaClient } from "@nava/sdk";
import { fieldKind as coreFieldKind, isRecord, isScalar, optionsOf as coreOptionsOf, parseRule, ruleVisible as coreRuleVisible, schemaPointer, typeOf, unsupportedRequired } from "@nava/forms-core";

// @nava/forms-core is private and bundled into dist/index.js, so no published .d.ts may name it (TICK-1469).
// These shapes are declared here instead; `test/core-types.test.ts` fails the typecheck if they drift from forms-core.
export type JsonSchema = Record<string, unknown>;
export type Kind = "text" | "textarea" | "date" | "date-time" | "email" | "number" | "integer" | "boolean" | "select" | "object" | "unsupported";
type Scalar = string | number | boolean;
export interface Rule {
  effect: "SHOW" | "HIDE";
  when: { field: string; const?: Scalar; enum?: Scalar[] };
}
export interface Option {
  value: Scalar;
  label: string;
}

export const fieldKind: (schema: JsonSchema, depth?: 0 | 1) => Kind = coreFieldKind;
export const optionsOf: (schema: JsonSchema) => Option[] | undefined = coreOptionsOf;
export const ruleVisible: (rule: Rule, sibling: unknown) => boolean = coreRuleVisible;

/**
 * Form renderer for the v1 field kinds of ADR-007 D8, built straight from the entity type's published JSON Schema.
 * Hand-written on purpose (the D8 fallback): no schema compiler, no eval, no `new Function`, no dependency.
 * No client-side validation beyond the HTML input type; the server's RFC 9457 field errors are shown against fields (setErrors).
 * Every control is a native element inside the shadow root, so there is no popover to portal to `document.body`.
 */

/** The problem `code` of a 422 whose fields the caller may not write (ADR-010-E5 E5-3a: copy follows the code, never `rule: "mask"`). */
export const FIELD_NOT_WRITABLE = "field_not_writable";
export const FIELD_NOT_WRITABLE_BANNER = "You cannot set one or more fields on this request.";

export type RenderResult = { ok: true; form: RenderedForm } | { ok: false; message: string; fields: string[] };

export interface RenderedForm {
  element: HTMLElement;
  /** The values to send: visible, non-empty fields only. */
  value(): Record<string, unknown>;
  /** Shows server field errors against their fields; returns those whose pointer matches no field. */
  setErrors(fields: readonly FieldError[] | undefined, code?: string): FieldError[];
}

let seq = 0;

interface Field {
  name: string;
  pointer: string;
  wrapper: HTMLElement;
  errorEl: HTMLElement;
  control: HTMLElement;
  rule: Rule | undefined;
  required: boolean;
  children?: Group;
  kind: Kind;
  /** undefined = nothing to send. */
  read(): unknown;
  /** The raw value rules compare against. */
  raw(): unknown;
  /** A top-level field whose schema has a `default` (ADR-010-E5 E5-3d picks its refusal copy from this and `required`). */
  hasDefault: boolean;
}

interface Group {
  fields: Field[];
  /** Every property name of the schema at this level, drawn or not: a rule may name one the caller cannot write. */
  names: ReadonlySet<string>;
}

/** Part-name overrides for one renderCreateForm call (v2 renames `control` to `input`). A name mapped to null gets no part. */
export type PartMap = Partial<Record<string, string | null>>;
let partMap: PartMap = {};
const partOf = (part: string): string | undefined => {
  const m = partMap[part];
  return m === undefined ? part : (m ?? undefined);
};

function el<K extends keyof HTMLElementTagNameMap>(tag: K, part?: string, text?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  const p = part === undefined ? undefined : partOf(part);
  if (p) e.setAttribute("part", p);
  if (text !== undefined) e.textContent = text;
  return e;
}

function buildGroup(schema: JsonSchema, depth: 0 | 1, base: string, onChange: () => void, writable?: readonly string[]): { group: Group; nodes: HTMLElement[] } {
  const props = isRecord(schema.properties) ? schema.properties : {};
  const required = new Set(Array.isArray(schema.required) ? schema.required.filter((x): x is string => typeof x === "string") : []);
  const group: Group = { fields: [], names: new Set(Object.keys(props)) };
  const nodes: HTMLElement[] = [];
  for (const [name, raw] of Object.entries(props)) {
    if (!isRecord(raw)) continue;
    if (writable && !writable.includes(name)) continue;
    const kind = fieldKind(raw, depth);
    // An optional field of an unsupported kind is not shown on create; a required one has already refused the whole form.
    if (kind === "unsupported") continue;
    const field = buildField(name, raw, kind, required.has(name), `${base}/${name}`, onChange);
    group.fields.push(field);
    nodes.push(field.wrapper);
  }
  return { group, nodes };
}

/** Applies SHOW/HIDE down the tree: a field counts as visible only when its ancestors are, and only visible required fields keep the HTML `required` attribute. */
function applyRules(group: Group, ancestorsVisible = true): void {
  const byName = new Map(group.fields.map((f) => [f.name, f]));
  for (const f of group.fields) {
    const src = f.rule ? byName.get(f.rule.when.field) : undefined;
    // A source that is in the schema but not drawn reads as empty, as in the console; an unknown source leaves the field shown.
    const own = f.rule && group.names.has(f.rule.when.field) ? ruleVisible(f.rule, src?.raw()) : true;
    f.wrapper.hidden = !own;
    const visible = ancestorsVisible && own;
    // A required boolean only means "present" in JSON Schema, and false is valid: never block a checkbox.
    if (f.required && f.kind !== "object" && f.kind !== "boolean") {
      if (visible) f.control.setAttribute("required", "");
      else f.control.removeAttribute("required");
    }
    if (f.children) applyRules(f.children, visible);
  }
}

function readGroup(group: Group): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const f of group.fields) {
    if (f.wrapper.hidden) continue;
    const v = f.read();
    if (v !== undefined) out[f.name] = v;
  }
  return out;
}

const INPUT_TYPE: Partial<Record<Kind, string>> = { text: "text", email: "email", date: "date", "date-time": "datetime-local", number: "number", integer: "number" };

function buildField(name: string, schema: JsonSchema, kind: Kind, required: boolean, pointer: string, onChange: () => void): Field {
  const id = `nava-f${++seq}`;
  const wrapper = el("div", "field");
  const title = typeof schema.title === "string" && schema.title ? schema.title : name;
  const errorEl = el("div", "field-error");
  errorEl.setAttribute("role", "alert");
  errorEl.hidden = true;
  errorEl.setAttribute("id", `${id}-err`);

  let control: HTMLElement;
  let read: () => unknown;
  let raw: () => unknown;
  let group: Group | undefined;

  const label = el("label", "label", title);
  label.setAttribute("for", id);
  if (required) label.append(el("span", "hint", " (required)"));

  if (kind === "object") {
    // One nested level: a fieldset whose fields obey the same kinds and rules.
    const set = el("fieldset", "object");
    set.append(el("legend", "label", title));
    const built = buildGroup(schema, 1, pointer, onChange);
    group = built.group;
    set.append(...built.nodes);
    control = set;
    raw = () => readGroup(built.group);
    read = () => {
      const v = readGroup(built.group);
      return Object.keys(v).length > 0 || required ? v : undefined;
    };
    wrapper.append(set, errorEl);
  } else if (kind === "select") {
    const options = optionsOf(schema)!;
    const select = el("select", "control");
    select.setAttribute("id", id);
    const blank = el("option", undefined, "");
    blank.value = "";
    select.append(blank);
    options.forEach((o, i) => {
      const opt = el("option", undefined, o.label);
      opt.value = String(i);
      select.append(opt);
    });
    const dflt = schema.default;
    const di = dflt === undefined ? -1 : options.findIndex((o) => o.value === dflt);
    select.value = di >= 0 ? String(di) : "";
    select.addEventListener("change", onChange);
    raw = () => (select.value === "" ? undefined : options[Number(select.value)]?.value);
    read = raw;
    control = select;
    wrapper.append(label, select, errorEl);
  } else if (kind === "boolean") {
    const box = el("input", "control");
    box.setAttribute("type", "checkbox");
    box.setAttribute("id", id);
    box.checked = schema.default === true;
    box.addEventListener("change", onChange);
    raw = () => box.checked;
    read = raw;
    control = box;
    wrapper.append(box, label, errorEl);
  } else if (kind === "textarea") {
    const area = el("textarea", "control");
    area.setAttribute("id", id);
    if (typeof schema.default === "string") area.value = schema.default;
    area.addEventListener("input", onChange);
    raw = () => (area.value === "" ? undefined : area.value);
    read = raw;
    control = area;
    wrapper.append(label, area, errorEl);
  } else {
    const input = el("input", "control");
    input.setAttribute("type", INPUT_TYPE[kind] ?? "text");
    input.setAttribute("id", id);
    if (kind === "integer") input.setAttribute("step", "1");
    if (kind === "number") input.setAttribute("step", "any");
    if (schema.default !== undefined && isScalar(schema.default)) input.value = String(schema.default);
    input.addEventListener("input", onChange);
    raw = () => {
      if (input.value === "") return undefined;
      if (kind === "number" || kind === "integer") {
        const n = Number(input.value);
        // Not a number: send the text as typed and let the server say so.
        return Number.isNaN(n) ? input.value : n;
      }
      if (kind === "date-time") {
        const d = new Date(input.value);
        return Number.isNaN(d.getTime()) ? input.value : d.toISOString();
      }
      return input.value;
    };
    read = raw;
    control = input;
    wrapper.append(label, input, errorEl);
  }
  if (required && kind !== "object" && kind !== "boolean") control.setAttribute("required", "");
  control.setAttribute("aria-describedby", `${id}-err`);
  // ADR-010-E5 E5-1: a top-level field with a schema default is sent only when the user changed it. The seed is the control's
  // own value right after it was built (not schema.default), so a changed-and-restored control is left out again.
  const hasDefault = pointer.split("/").length === 2 && kind !== "object" && schema.default !== undefined;
  if (hasDefault) {
    const seed = JSON.stringify(raw());
    const sent = read;
    read = () => (JSON.stringify(raw()) === seed ? undefined : sent());
  }
  return { name, pointer, wrapper, errorEl, control, rule: parseRule(schema), required, kind, read, raw, hasDefault, ...(group ? { children: group } : {}) };
}

/**
 * The top-level fields the caller may write, from `/capabilities` (ADR-010-A7 rule A7-9). Never rejects: undefined means "show every
 * field", also when the call fails. It is a hint for the screen; the server still answers 422 `field_not_writable`.
 */
export async function writableFields(client: NavaClient, entity: string): Promise<string[] | undefined> {
  try {
    const { writable } = await client.entityTypes.capabilities(entity);
    return Array.isArray(writable) ? writable : undefined;
  } catch {
    // Fixed text: an engine error can quote the host's token.
    console.warn("nava: capabilities could not be read; the form shows every field");
    return undefined;
  }
}

/**
 * Renders the create form for a published entity-type schema, or refuses with a message when a required field is of a kind v1 cannot show.
 * With `writable`, only those top-level fields are drawn; a required field outside it is left to the server, as in the console.
 */
export function renderCreateForm(schema: JsonSchema, parts: PartMap = {}, writable?: readonly string[]): RenderResult {
  partMap = parts;
  try {
    return buildCreateForm(schema, parts, writable);
  } finally {
    partMap = {};
  }
}

function buildCreateForm(schema: JsonSchema, parts: PartMap, writable: readonly string[] | undefined): RenderResult {
  if (!isRecord(schema) || typeOf(schema) !== "object" || !isRecord(schema.properties)) {
    return { ok: false, message: "This form cannot be shown: the entity type schema is not an object with properties.", fields: [] };
  }
  if (writable && writable.length === 0) {
    return { ok: false, message: "This form cannot be shown: no fields are writable for your role.", fields: [] };
  }
  const bad = unsupportedRequired(schema, 0, "");
  if (bad.length > 0) {
    return {
      ok: false,
      message: `This form cannot be shown: required field${bad.length > 1 ? "s" : ""} ${bad.join(", ")} ${bad.length > 1 ? "have" : "has"} a type the widget does not support (arrays and other complex types).`,
      fields: bad,
    };
  }
  const root = el("div", "form");
  const refresh = () => refreshAll(top);
  const { group: top, nodes } = buildGroup(schema, 0, "", refresh, writable);
  root.append(...nodes);
  refreshAll(top);
  const all = (): Field[] => {
    const out: Field[] = [];
    const walk = (g: Group) => g.fields.forEach((f) => { out.push(f); if (f.children) walk(f.children); });
    walk(top);
    return out;
  };
  // Fields a rule hides (or whose parent is hidden) cannot show an error; theirs are reported as unmatched.
  const visible = (): Field[] => {
    const out: Field[] = [];
    const walk = (g: Group) => g.fields.forEach((f) => { if (f.wrapper.hidden) return; out.push(f); if (f.children) walk(f.children); });
    walk(top);
    return out;
  };
  return {
    ok: true,
    form: {
      element: root,
      value: () => readGroup(top),
      setErrors(fields, code) {
        const byPointer = new Map(visible().map((f) => [f.pointer, f]));
        for (const f of all()) {
          f.errorEl.textContent = "";
          f.errorEl.hidden = true;
          f.control.removeAttribute("aria-invalid");
          setInvalidPart(f.control, false, parts.invalid ?? undefined);
        }
        const unmatched: FieldError[] = [];
        for (const fe of fields ?? []) {
          const f = byPointer.get(schemaPointer(fe.pointer));
          if (!f) {
            unmatched.push(fe);
            continue;
          }
          f.errorEl.textContent = code === FIELD_NOT_WRITABLE ? refusal(f) : (fe.rule ?? "Invalid value");
          f.errorEl.hidden = false;
          f.control.setAttribute("aria-invalid", "true");
          setInvalidPart(f.control, true, parts.invalid ?? undefined);
        }
        return unmatched;
      },
    },
  };
}

/** E5-3d copy: optional field, or a required field that has a default (reset it). */
function refusal(f: Field): string {
  return f.required && f.hasDefault ? "You cannot change this field on a new request. Reset it to its default value." : "You cannot set this field on this request.";
}

/** v2 only: the `invalid` part is added to an invalid control (parts cannot see attributes). */
function setInvalidPart(control: HTMLElement, on: boolean, inv: string | undefined): void {
  if (!inv) return;
  const names = (control.getAttribute("part") ?? "").split(/\s+/).filter((n) => n && n !== inv);
  if (on) names.push(inv);
  control.setAttribute("part", names.join(" "));
}

function refreshAll(g: Group): void {
  applyRules(g);
}

/** Read-only, formatted JSON for a value the widget cannot edit (arrays and other kinds in the view screen). Text only. */
export function readOnlyJson(value: unknown): HTMLElement {
  const pre = el("pre", "json", JSON.stringify(value, null, 2) ?? "");
  return pre;
}
