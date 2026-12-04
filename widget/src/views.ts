import type { NavaClient, NavaRecord, TotalView } from "@nava/sdk";
import { describeTotal } from "@nava/sdk";
import { fieldKind, optionsOf, readOnlyJson } from "./render.ts";
import type { JsonSchema } from "./render.ts";

/** What a view needs from the element. `current()` is false once a newer refresh replaced this one; `fail` shows the server's problem. */
export interface ViewContext {
  client: NavaClient;
  entity: string;
  root: HTMLElement;
  current(): boolean;
  fail(err: unknown): void;
}

type Filter = NonNullable<Parameters<NavaClient["records"]["listPage"]>[1]>["filter"];

const isRecord = (v: unknown): v is JsonSchema => typeof v === "object" && v !== null && !Array.isArray(v);

function el<K extends keyof HTMLElementTagNameMap>(tag: K, part?: string, text?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (part) e.setAttribute("part", part);
  if (text !== undefined) e.textContent = text;
  return e;
}

function properties(schema: unknown): Array<[string, JsonSchema]> {
  const props = isRecord(schema) && isRecord(schema.properties) ? schema.properties : {};
  return Object.entries(props).filter((e): e is [string, JsonSchema] => isRecord(e[1]));
}

/** Top-level properties the published schema flags `x-nava-filterable: true` (ADR-006 D8). Nothing else gets a filter input. */
export function filterableFields(schema: unknown): Array<[string, JsonSchema]> {
  return properties(schema).filter(([, s]) => s["x-nava-filterable"] === true);
}

const labelOf = (name: string, s?: JsonSchema) => (typeof s?.title === "string" ? s.title : name);

/** A cell or row value exactly as the API returned it. Scalars as text; anything else as read-only JSON. */
function valueNode(v: unknown, part: string): HTMLElement {
  if (v === null || v === undefined) return el("span", part, "");
  if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") return el("span", part, String(v));
  return readOnlyJson(v);
}

/** The filter value an input group contributes, or undefined when it is empty. */
type FilterValue = NonNullable<Filter>[string] | undefined;

function input(type: string, label: string, id: string): { wrapper: HTMLElement; control: HTMLInputElement } {
  const wrapper = el("div", "field");
  const l = el("label", "label", label);
  l.setAttribute("for", id);
  const control = el("input", "control");
  control.setAttribute("type", type);
  control.setAttribute("id", id);
  wrapper.append(l, control);
  return { wrapper, control };
}

let seq = 0;

/** One filter control group for a flagged field: equality, list (`in`), and bounds for number and date kinds. */
function buildFilter(name: string, schema: JsonSchema): { nodes: HTMLElement[]; read: () => FilterValue } {
  const kind = fieldKind(schema);
  const id = `nava-f${++seq}-${name}`;
  const label = labelOf(name, schema);
  const num = (s: string) => (kind === "number" || kind === "integer" ? Number(s) : s);
  if (kind === "number" || kind === "integer" || kind === "date" || kind === "date-time") {
    const type = kind === "date" ? "date" : kind === "date-time" ? "datetime-local" : "number";
    const from = input(type, `${label} from`, `${id}-gte`);
    const to = input(type, `${label} to`, `${id}-lte`);
    const eq = input(type, `${label} equals`, `${id}-eq`);
    // A date-time input has no offset; ADR-006 wants RFC 3339 with one, so it is sent as UTC.
    const val = (s: string) => (kind === "date-time" ? (s.length === 16 ? `${s}:00Z` : `${s}Z`) : num(s));
    return {
      nodes: [from.wrapper, to.wrapper, eq.wrapper],
      read() {
        if (eq.control.value) return val(eq.control.value);
        const r: Record<string, string | number> = {};
        if (from.control.value) r.gte = val(from.control.value);
        if (to.control.value) r.lte = val(to.control.value);
        return (Object.keys(r).length ? r : undefined);
      },
    };
  }
  const options = optionsOf(schema);
  if (options || kind === "boolean") {
    const wrapper = el("div", "field");
    const l = el("label", "label", label);
    l.setAttribute("for", id);
    const select = el("select", "control");
    select.setAttribute("id", id);
    const choices = options ?? [{ value: true, label: "true" }, { value: false, label: "false" }];
    const blank = el("option", undefined, "");
    blank.value = "";
    select.append(blank);
    choices.forEach((o, i) => {
      const opt = el("option", undefined, o.label);
      opt.value = String(i);
      select.append(opt);
    });
    wrapper.append(l, select);
    return { nodes: [wrapper], read: () => (select.value === "" ? undefined : choices[Number(select.value)]!.value) };
  }
  const eq = input("text", label, id);
  const any = input("text", `${label} is any of (comma separated)`, `${id}-in`);
  return {
    nodes: [eq.wrapper, any.wrapper],
    read() {
      const list = any.control.value.split(",").map((s) => s.trim()).filter(Boolean);
      if (list.length) return list;
      return (eq.control.value === "" ? undefined : eq.control.value);
    },
  };
}

/** `view="list"`: filters on `x-nava-filterable` fields only, cursor paging, rows as the API returned them. */
export async function renderList(ctx: ViewContext): Promise<void> {
  const type = await ctx.client.entityTypes.get(ctx.entity);
  if (!ctx.current()) return;
  const flagged = filterableFields(type.schema);
  const columns = properties(type.schema);

  const form = el("form", "form");
  const inputs = flagged.map(([name, s]) => {
    const f = buildFilter(name, s);
    form.append(...f.nodes);
    return { name, read: f.read };
  });
  const apply = el("button", "button", "Apply filters");
  apply.setAttribute("type", "submit");
  form.append(apply);

  const summary = el("div", "total");
  const table = el("div", "rows");
  const next = el("button", "next", "Next page");
  next.setAttribute("type", "button");
  next.hidden = true;
  ctx.root.replaceChildren(form, summary, table, next);

  let filter: Filter;
  let cursor: string | undefined;
  let listed = 0;
  let best: TotalView | undefined;
  let busy = false;

  async function load(after: string | undefined): Promise<void> {
    if (busy) return;
    busy = true;
    try {
      const page = await ctx.client.records.listPage(ctx.entity, { ...(filter ? { filter } : {}), ...(after ? { cursor: after } : {}) });
      if (!ctx.current()) return;
      listed = after ? listed + page.items.length : page.items.length;
      best = describeTotal(page, listed, after ? best : undefined);
      summary.textContent = `${best.text} records`;
      const rows = after ? Array.from(table.children) as HTMLElement[] : [];
      for (const r of page.items) rows.push(row(r, columns));
      table.replaceChildren(...rows);
      cursor = page.next_cursor ?? undefined;
      next.hidden = cursor === undefined;
    } catch (err) {
      if (ctx.current()) ctx.fail(err);
    } finally {
      busy = false;
    }
  }

  form.addEventListener("submit", (e) => {
    (e as Event).preventDefault?.();
    const f: NonNullable<Filter> = {};
    for (const i of inputs) {
      const v = i.read();
      if (v !== undefined) f[i.name] = v;
    }
    filter = Object.keys(f).length ? f : undefined;
    cursor = undefined;
    void load(undefined);
  });
  next.addEventListener("click", () => {
    if (cursor) void load(cursor);
  });
  await load(undefined);
}

function row(r: NavaRecord, columns: Array<[string, JsonSchema]>): HTMLElement {
  const e = el("div", "row");
  e.append(el("span", "cell", r.number), el("span", "cell", r.state));
  // Only keys the API sent: a masked field is absent or shown as returned, never filled in from the schema.
  for (const [name] of columns) {
    if (!Object.prototype.hasOwnProperty.call(r.data, name)) continue;
    const cell = el("span", "cell");
    cell.setAttribute("data-field", name);
    cell.append(valueNode(r.data[name], "value"));
    e.append(cell);
  }
  return e;
}

/** `view="record"`: one record, every field as the API returned it; a 404 is the server's problem (fail). */
export async function renderRecord(ctx: ViewContext, id: string): Promise<void> {
  const [{ record }, type] = await Promise.all([ctx.client.records.get(ctx.entity, id), ctx.client.entityTypes.get(ctx.entity)]);
  if (!ctx.current()) return;
  const schemas = new Map(properties(type.schema));
  const list = el("div", "record");
  const head = (label: string, value: string) => {
    const f = el("div", "field");
    f.append(el("span", "label", label), el("span", "value", value));
    return f;
  };
  list.append(head("Number", record.number), head("State", record.state));
  for (const [name, value] of Object.entries(record.data)) {
    const f = el("div", "field");
    f.setAttribute("data-field", name);
    f.append(el("span", "label", labelOf(name, schemas.get(name))), valueNode(value, "value"));
    list.append(f);
  }
  ctx.root.replaceChildren(list);
}
