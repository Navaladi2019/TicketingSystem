/**
 * @nava/forms-core: the framework-free half of the form renderer (ADR-013 D1, shared by the widget and the console).
 * The schema -> field model and the ADR-007 D8 rule interpreter. No React, DOM or UI SDK import (lint rule).
 * Hand-written on purpose (the D8 fallback): no schema compiler, no eval, no `new Function`.
 */

export type JsonSchema = Record<string, unknown>;
export type Scalar = string | number | boolean;

export type Kind = "text" | "textarea" | "date" | "date-time" | "email" | "number" | "integer" | "boolean" | "select" | "object" | "unsupported";

/** `x-nava-rule` on a property: SHOW/HIDE that property from one sibling field's `const` or `enum`. */
export interface Rule {
  effect: "SHOW" | "HIDE";
  when: { field: string; const?: Scalar; enum?: Scalar[] };
}

export interface Option {
  value: Scalar;
  label: string;
}

export const isRecord = (v: unknown): v is JsonSchema => typeof v === "object" && v !== null && !Array.isArray(v);
export const isScalar = (v: unknown): v is Scalar => ["string", "number", "boolean"].includes(typeof v);

/** The single non-null JSON type of a schema, or undefined when it has none or several. */
export function typeOf(s: JsonSchema): string | undefined {
  const t = s.type;
  if (typeof t === "string") return t;
  if (Array.isArray(t)) {
    const rest = t.filter((x) => x !== "null");
    if (rest.length === 1 && typeof rest[0] === "string") return rest[0];
  }
  return undefined;
}

/** Choices of a single-select: `enum`, or `oneOf` where every branch is a `const` (label from `title`). */
export function optionsOf(s: JsonSchema): Option[] | undefined {
  if (Array.isArray(s.enum)) {
    // `null` (as in type ["string","null"]) is the blank choice, not an option.
    const vals = s.enum.filter((v) => v !== null);
    if (vals.length > 0 && vals.every(isScalar)) return vals.map((v) => ({ value: v, label: String(v) }));
  }
  if (Array.isArray(s.oneOf) && s.oneOf.length > 0 && s.oneOf.every((b) => isRecord(b) && isScalar(b.const))) {
    return (s.oneOf as JsonSchema[]).map((b) => ({ value: b.const as Scalar, label: typeof b.title === "string" ? b.title : String(b.const) }));
  }
  return undefined;
}

/** Which control a property gets. `depth` is 0 at the top level; only one nested object level is supported. */
export function fieldKind(s: JsonSchema, depth: 0 | 1 = 0): Kind {
  if (optionsOf(s)) return "select";
  switch (typeOf(s)) {
    case "string":
      if (s.format === "date") return "date";
      if (s.format === "date-time") return "date-time";
      if (s.format === "email") return "email";
      return s["x-nava-widget"] === "textarea" ? "textarea" : "text";
    case "number":
      return "number";
    case "integer":
      return "integer";
    case "boolean":
      return "boolean";
    case "object":
      return depth === 0 && isRecord(s.properties) ? "object" : "unsupported";
    default:
      return "unsupported";
  }
}

/** The `x-nava-rule` of a property, or undefined when it is absent or cannot be read. */
export function parseRule(s: JsonSchema): Rule | undefined {
  const r = s["x-nava-rule"];
  if (!isRecord(r) || (r.effect !== "SHOW" && r.effect !== "HIDE") || !isRecord(r.when)) return undefined;
  const w = r.when;
  if (typeof w.field !== "string") return undefined;
  const hasConst = isScalar(w.const);
  const hasEnum = Array.isArray(w.enum) && w.enum.every(isScalar);
  if (!hasConst && !hasEnum) return undefined;
  return { effect: r.effect, when: { field: w.field, ...(hasConst ? { const: w.const as Scalar } : {}), ...(hasEnum ? { enum: w.enum as Scalar[] } : {}) } };
}

/** The whole interpreter: is the rule's condition true for the sibling's current value? A rule it cannot read leaves the field shown. */
export function ruleVisible(rule: Rule, sibling: unknown): boolean {
  const hit = rule.when.const !== undefined ? sibling === rule.when.const : (rule.when.enum ?? []).includes(sibling as Scalar);
  return rule.effect === "SHOW" ? hit : !hit;
}

/** Fields (by JSON pointer) that are required but have a kind the form cannot render. */
export function unsupportedRequired(schema: JsonSchema, depth: 0 | 1, base: string): string[] {
  const props = isRecord(schema.properties) ? schema.properties : {};
  const required = Array.isArray(schema.required) ? schema.required : [];
  const out: string[] = [];
  for (const name of required) {
    if (typeof name !== "string") continue;
    const prop = props[name];
    const ptr = `${base}/${name}`;
    if (!isRecord(prop)) out.push(ptr);
    else if (fieldKind(prop, depth) === "unsupported") out.push(ptr);
    else if (fieldKind(prop, depth) === "object") out.push(...unsupportedRequired(prop, 1, ptr));
  }
  return out;
}

/** nava-core reports record field errors under /data (api/paths/records.yaml); fields are keyed by schema pointer. Also accepts #/... and bare /... */
export function schemaPointer(pointer: string): string {
  const p = pointer.replace(/^#/, "");
  return p === "/data" ? "" : p.startsWith("/data/") ? p.slice("/data".length) : p;
}

// ---- Categories (ADR-015 D11, S60) -------------------------------------------------------------------------------
// Pure rules for a type whose form changes with one selector field. All inputs come from `GET /entity-types/{key}`
// (`form_schema`, `categories`) and `/capabilities`. A type without them draws exactly as before.

export interface CategoryItem {
  required: string[];
  retired: boolean;
}
export interface Categories {
  /** The selector property (a top-level property of the shared schema). */
  field: string;
  items: Record<string, CategoryItem>;
}

/** The `categories` member, or undefined when it is absent or not readable (the type then has none). */
export function parseCategories(v: unknown): Categories | undefined {
  if (!isRecord(v) || typeof v.field !== "string" || !isRecord(v.items)) return undefined;
  const items: Record<string, CategoryItem> = {};
  for (const [k, raw] of Object.entries(v.items)) {
    if (!isRecord(raw)) continue;
    items[k] = {
      required: Array.isArray(raw.required) ? raw.required.filter((x): x is string => typeof x === "string") : [],
      retired: raw.retired === true,
    };
  }
  return { field: v.field, items };
}

/** The schema a form renders: `form_schema` when the type has categories, else `schema`. */
export function formSchemaOf(type: { form_schema?: unknown; schema?: unknown } | undefined): JsonSchema {
  const s = type?.form_schema ?? type?.schema;
  return isRecord(s) ? s : {};
}

/** Property names that belong to a category (those the form schema carries a `SHOW` rule on, or the items declare). */
export function categoryFieldKeys(formSchema: JsonSchema, categories: Categories | undefined): Set<string> {
  const out = new Set<string>();
  if (!categories) return out;
  const props = isRecord(formSchema.properties) ? formSchema.properties : {};
  for (const [k, p] of Object.entries(props)) {
    const r = isRecord(p) ? parseRule(p) : undefined;
    if (r && r.when.field === categories.field) out.add(k);
  }
  return out;
}

/** Required names for the selected category: the schema's own plus the category's. */
export function requiredNames(schema: JsonSchema, categories: Categories | undefined, selected: unknown): string[] {
  const own = Array.isArray(schema.required) ? schema.required.filter((x): x is string => typeof x === "string") : [];
  const item = categories && typeof selected === "string" ? categories.items[selected] : undefined;
  return item ? [...new Set([...own, ...item.required])] : own;
}

/** Choices for the selector: retired categories are not offered as new choices unless one is the saved value. */
export function categoryChoices(options: Option[], categories: Categories | undefined, saved?: unknown): Option[] {
  if (!categories) return options;
  return options.filter((o) => categories.items[String(o.value)]?.retired !== true || o.value === saved);
}

/** The lock: the selector carries `x-nava-immutable: true` and the saved ticket has a category. Never on create. */
export function categoryLocked(schema: JsonSchema, categories: Categories | undefined, saved: unknown): boolean {
  if (!categories) return false;
  const props = isRecord(schema.properties) ? schema.properties : {};
  const sel = props[categories.field];
  const has = saved !== undefined && saved !== null && saved !== "";
  return isRecord(sel) && sel["x-nava-immutable"] === true && has;
}

/** Fields shown: shared first, then category fields (no layout), each dropped when its rule is false for `values`. */
export function visibleKeys(schema: JsonSchema, values: Record<string, unknown>, categoryKeys: ReadonlySet<string> = new Set()): string[] {
  const props = isRecord(schema.properties) ? schema.properties : {};
  const keys = Object.keys(props).filter((k) => {
    const p = props[k];
    const r = isRecord(p) ? parseRule(p) : undefined;
    return !r || ruleVisible(r, values[r.when.field]);
  });
  return [...keys.filter((k) => !categoryKeys.has(k)), ...keys.filter((k) => categoryKeys.has(k))];
}

/** Which fields a form draws: readable ones only (undefined `readable` = all); not-writable ones are drawn disabled. */
export function drawnKeys(keys: string[], readable?: readonly string[]): string[] {
  return readable ? keys.filter((k) => readable.includes(k)) : keys;
}

const blank = (v: unknown) => v === undefined || v === null || v === "";

/** Create body: only drawn (visible, readable, writable) fields with a value. */
export function createBody(drawn: readonly string[], writable: readonly string[] | undefined, values: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const k of drawn) {
    if (writable && !writable.includes(k)) continue;
    if (!blank(values[k])) out[k] = values[k];
  }
  return out;
}

/**
 * Edit body: only drawn, writable fields the person touched. A touched field cleared sends `null`; an untouched one is
 * never sent, so the server restores a value it set aside (ADR-015 D5). A value typed, hidden and shown again before
 * saving is still in `touched`, so it is kept.
 */
export function editBody(drawn: readonly string[], writable: readonly string[] | undefined, touched: ReadonlySet<string>, values: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const k of drawn) {
    if (!touched.has(k) || (writable && !writable.includes(k))) continue;
    out[k] = blank(values[k]) ? null : values[k];
  }
  return out;
}

/** Where a 422 pointer's message goes: on the field when it is drawn, else in the summary (without the field's name). */
export function errorTarget(pointer: string, drawn: ReadonlySet<string>): { kind: "field"; key: string } | { kind: "summary" } {
  const key = schemaPointer(pointer).split("/")[1] ?? "";
  return key !== "" && drawn.has(key) ? { kind: "field", key } : { kind: "summary" };
}
