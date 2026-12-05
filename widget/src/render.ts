import type { FieldError } from "@nava/sdk";

/**
 * Form renderer for the v1 field kinds of ADR-007 D8, built straight from the entity type's published JSON Schema.
 * Hand-written on purpose (the D8 fallback): no schema compiler, no eval, no `new Function`, no dependency.
 * No client-side validation beyond the HTML input type; the server's RFC 9457 field errors are shown against fields (setErrors).
 * Every control is a native element inside the shadow root, so there is no popover to portal to `document.body`.
 */

export type JsonSchema = Record<string, unknown>;
type Scalar = string | number | boolean;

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

export type RenderResult = { ok: true; form: RenderedForm } | { ok: false; message: string; fields: string[] };

export interface RenderedForm {
  element: HTMLElement;
  /** The values to send: visible, non-empty fields only. */
  value(): Record<string, unknown>;
  /** Shows server field errors against their fields; returns those whose pointer matches no field. */
  setErrors(fields: readonly FieldError[] | undefined): FieldError[];
}

const isRecord = (v: unknown): v is JsonSchema => typeof v === "object" && v !== null && !Array.isArray(v);
const isScalar = (v: unknown): v is Scalar => ["string", "number", "boolean"].includes(typeof v);

/** The single non-null JSON type of a schema, or undefined when it has none or several. */
function typeOf(s: JsonSchema): string | undefined {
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

function parseRule(s: JsonSchema): Rule | undefined {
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
function unsupportedRequired(schema: JsonSchema, depth: 0 | 1, base: string): string[] {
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
}

interface Group {
  fields: Field[];
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, part?: string, text?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (part) e.setAttribute("part", part);
  if (text !== undefined) e.textContent = text;
  return e;
}

function buildGroup(schema: JsonSchema, depth: 0 | 1, base: string, onChange: () => void): { group: Group; nodes: HTMLElement[] } {
  const props = isRecord(schema.properties) ? schema.properties : {};
  const required = new Set(Array.isArray(schema.required) ? schema.required.filter((x): x is string => typeof x === "string") : []);
  const group: Group = { fields: [] };
  const nodes: HTMLElement[] = [];
  for (const [name, raw] of Object.entries(props)) {
    if (!isRecord(raw)) continue;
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
    const own = f.rule && src ? ruleVisible(f.rule, src.raw()) : true;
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

/** nava-core reports record field errors under /data (api/paths/records.yaml); fields are keyed by schema pointer. Also accepts #/... and bare /... */
function schemaPointer(pointer: string): string {
  const p = pointer.replace(/^#/, "");
  return p === "/data" ? "" : p.startsWith("/data/") ? p.slice("/data".length) : p;
}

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
  return { name, pointer, wrapper, errorEl, control, rule: parseRule(schema), required, kind, read, raw, ...(group ? { children: group } : {}) };
}

/** Renders the create form for a published entity-type schema, or refuses with a message when a required field is of a kind v1 cannot show. */
export function renderCreateForm(schema: JsonSchema): RenderResult {
  if (!isRecord(schema) || typeOf(schema) !== "object" || !isRecord(schema.properties)) {
    return { ok: false, message: "This form cannot be shown: the entity type schema is not an object with properties.", fields: [] };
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
  const { group: top, nodes } = buildGroup(schema, 0, "", refresh);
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
      setErrors(fields) {
        const byPointer = new Map(visible().map((f) => [f.pointer, f]));
        for (const f of all()) {
          f.errorEl.textContent = "";
          f.errorEl.hidden = true;
          f.control.removeAttribute("aria-invalid");
        }
        const unmatched: FieldError[] = [];
        for (const fe of fields ?? []) {
          const f = byPointer.get(schemaPointer(fe.pointer));
          if (!f) {
            unmatched.push(fe);
            continue;
          }
          f.errorEl.textContent = fe.rule ?? "Invalid value";
          f.errorEl.hidden = false;
          f.control.setAttribute("aria-invalid", "true");
        }
        return unmatched;
      },
    },
  };
}

function refreshAll(g: Group): void {
  applyRules(g);
}

/** Read-only, formatted JSON for a value the widget cannot edit (arrays and other kinds in the view screen). Text only. */
export function readOnlyJson(value: unknown): HTMLElement {
  const pre = el("pre", "json", JSON.stringify(value, null, 2) ?? "");
  return pre;
}
