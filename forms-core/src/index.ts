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
