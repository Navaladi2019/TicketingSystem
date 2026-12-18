import type { NavaClient, NavaRecord, TotalView } from "@nava/sdk";
import { describeTotal, NavaProblem } from "@nava/sdk";
import { FIELD_NOT_WRITABLE, FIELD_NOT_WRITABLE_BANNER, fieldKind, optionsOf, readOnlyJson, renderCreateForm, writableFields } from "./render.ts";
import type { JsonSchema } from "./render.ts";

/** What a view needs from the element. `current()` is false once a newer refresh replaced this one; `fail` shows the server's problem. */
export interface ViewContext {
  client: NavaClient;
  entity: string;
  root: HTMLElement;
  current(): boolean;
  fail(err: unknown): void;
  /** Reports a problem to the host (`nava-error`) and returns it, without replacing the view: the create form keeps what the user typed. */
  report(err: unknown): NavaProblem;
  /** Fires `nava-created`. */
  created(detail: { id: string; number: string }): void;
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

/** The controls of one flagged field: bounds for number and date kinds, a choice for selects and booleans, equality and "any of" for the rest. */
function buildFilter(name: string, schema: JsonSchema): { nodes: HTMLElement[]; read: () => FilterValue } {
  const kind = fieldKind(schema);
  const id = `nava-f${++seq}-${name}`;
  const num = (s: string) => (kind === "number" || kind === "integer" ? Number(s) : s);
  if (kind === "number" || kind === "integer" || kind === "date" || kind === "date-time") {
    const type = kind === "date" ? "date" : kind === "date-time" ? "datetime-local" : "number";
    const from = input(type, "From", `${id}-gte`);
    const to = input(type, "To", `${id}-lte`);
    // A date-time input has no offset; ADR-006 wants RFC 3339 with one, so it is sent as UTC.
    const val = (s: string) => (kind === "date-time" ? (s.length === 16 ? `${s}:00Z` : `${s}Z`) : num(s));
    return {
      nodes: [from.wrapper, to.wrapper],
      read() {
        const r: Record<string, string | number> = {};
        if (from.control.value) r.gte = val(from.control.value);
        if (to.control.value) r.lte = val(to.control.value);
        return Object.keys(r).length ? r : undefined;
      },
    };
  }
  const options = optionsOf(schema);
  if (options || kind === "boolean") {
    const wrapper = el("div", "field");
    const l = el("label", "label", "Value");
    l.setAttribute("for", id);
    const select = el("select", "control");
    select.setAttribute("id", id);
    // Yes/No are only the labels; the values sent stay true and false.
    const choices = options ?? [{ value: true, label: "Yes" }, { value: false, label: "No" }];
    const blank = el("option", undefined, "Any");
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
  const eq = input("text", "Equals", id);
  const any = input("text", "Any of (comma separated)", `${id}-in`);
  return {
    nodes: [eq.wrapper, any.wrapper],
    read() {
      const list = any.control.value.split(",").map((s) => s.trim()).filter(Boolean);
      if (list.length) return list;
      return eq.control.value === "" ? undefined : eq.control.value;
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
    const set = el("fieldset", "fieldset");
    set.append(el("legend", "legend", labelOf(name, s)), ...f.nodes);
    form.append(set);
    return { name, read: f.read };
  });
  const apply = el("button", "button", "Apply filters");
  apply.setAttribute("type", "submit");
  form.append(apply);

  const summary = el("div", "total");
  summary.setAttribute("role", "status");
  summary.setAttribute("tabindex", "-1");
  const results = el("div", "results");
  const next = el("button", "next", "Next page");
  next.setAttribute("type", "button");
  next.hidden = true;
  ctx.root.replaceChildren(form, summary, results, next);

  const head = el("tr", "row");
  for (const t of ["Number", "State", ...columns.map(([n, s]) => labelOf(n, s))]) {
    const th = el("th", "header", t);
    th.setAttribute("scope", "col");
    head.append(th);
  }
  const thead = el("thead", "head");
  thead.append(head);
  const tbody = el("tbody", "rows");
  const table = el("table", "table");
  table.append(thead, tbody);

  let filter: Filter;
  let cursor: string | undefined;
  let listed = 0;
  let best: TotalView | undefined;
  // Each load takes a number; only the newest may draw or touch the cursor, so Apply replaces a load in flight.
  let latest = 0;

  async function load(after: string | undefined): Promise<void> {
    const mine = ++latest;
    if (!after) {
      cursor = undefined;
      next.hidden = true;
    }
    try {
      const page = await ctx.client.records.listPage(ctx.entity, { ...(filter ? { filter } : {}), ...(after ? { cursor: after } : {}) });
      if (mine !== latest || !ctx.current()) return;
      const active = after !== undefined;
      listed = active ? listed + page.items.length : page.items.length;
      best = describeTotal(page, listed, active ? best : undefined);
      summary.textContent = `${best.text} records`;
      const fresh = page.items.map((r) => row(r, columns));
      tbody.replaceChildren(...(active ? (Array.from(tbody.children) as HTMLElement[]) : []), ...fresh);
      if (tbody.children.length === 0) {
        results.replaceChildren(el("div", "empty", filter ? "No records match these filters." : "No records yet."));
      } else {
        results.replaceChildren(table);
      }
      cursor = page.next_cursor ?? undefined;
      const hadFocus = (document as unknown as { activeElement?: unknown }).activeElement === next;
      next.hidden = cursor === undefined;
      // A hidden button drops focus to <body>: move it to the first row this click added (or the total).
      if (next.hidden && (hadFocus || active)) (fresh[0] ?? summary).focus();
    } catch (err) {
      if (mine === latest && ctx.current()) ctx.fail(err);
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
    void load(undefined);
  });
  next.addEventListener("click", () => {
    if (cursor) void load(cursor);
  });
  await load(undefined);
}

/** One table row. A key the API omitted gets an empty cell: the columns stay aligned and nothing is shown or filled in. */
function row(r: NavaRecord, columns: Array<[string, JsonSchema]>): HTMLElement {
  const e = el("tr", "row");
  e.setAttribute("tabindex", "-1");
  e.append(el("td", "cell", r.number), el("td", "cell", r.state));
  for (const [name] of columns) {
    const cell = el("td", "cell");
    cell.setAttribute("data-field", name);
    if (Object.prototype.hasOwnProperty.call(r.data, name)) cell.append(valueNode(r.data[name], "value"));
    e.append(cell);
  }
  return e;
}

/** `view="record"`: one record, every field as the API returned it; a 404 is the server's problem (fail). */
export async function renderRecord(ctx: ViewContext, id: string): Promise<void> {
  const [{ record }, type] = await Promise.all([ctx.client.records.get(ctx.entity, id), ctx.client.entityTypes.get(ctx.entity)]);
  if (!ctx.current()) return;
  const schemas = new Map(properties((type as { form_schema?: unknown }).form_schema ?? type.schema));
  const list = el("dl", "record");
  const item = (label: string, value: HTMLElement, field?: string) => {
    const f = el("div", "field");
    if (field) f.setAttribute("data-field", field);
    const dd = el("dd", "definition");
    dd.append(value);
    f.append(el("dt", "label", label), dd);
    list.append(f);
  };
  item("Number", el("span", "value", record.number));
  item("State", el("span", "value", record.state));
  for (const [name, value] of Object.entries(record.data)) item(labelOf(name, schemas.get(name)), valueNode(value, "value"), name);
  ctx.root.replaceChildren(list);
}

/**
 * `view="create"` (ADR-007 D8, D9, I7). The schema comes from the SDK (`entityTypes.get`), limited to the `writable` fields of
 * `/capabilities` (ADR-010-A7); the form posts through `records.create`.
 * One Idempotency-Key per submission: kept while the same data is retried after a failure, new once the record is created or the data changed.
 * Submit is disabled while a request is in flight, so a double-click sends one request.
 */
export async function renderCreate(ctx: ViewContext): Promise<void> {
  const [type, writable] = await Promise.all([ctx.client.entityTypes.get(ctx.entity), writableFields(ctx.client, ctx.entity)]);
  if (!ctx.current()) return;
  const rendered = renderCreateForm(((type as { form_schema?: unknown }).form_schema ?? type.schema) as JsonSchema, {}, writable);
  if (!rendered.ok) {
    ctx.fail(new NavaProblem({ status: 0, code: "client_unsupported", title: "form cannot be shown", detail: rendered.message }));
    return;
  }
  const { form } = rendered;
  const page = el("div", "error");
  page.setAttribute("role", "alert");
  page.hidden = true;
  const submit = el("button", "button", "Create");
  submit.setAttribute("type", "submit");
  const wrap = el("form", "form");
  wrap.append(form.element, submit);
  ctx.root.replaceChildren(page, wrap);

  let inFlight = false;
  let attempt: { key: string; body: string } | undefined;

  wrap.addEventListener("submit", (e) => {
    (e as Event).preventDefault?.();
    if (inFlight) return;
    void send();
  });

  async function send(): Promise<void> {
    const data = form.value();
    const body = JSON.stringify(data);
    // Same data as a failed attempt: it is a retry of that submission, so the key stays. Anything else is a new submission.
    if (!attempt || attempt.body !== body) attempt = { key: globalThis.crypto.randomUUID(), body };
    inFlight = true;
    submit.setAttribute("disabled", "");
    page.hidden = true;
    page.textContent = "";
    form.setErrors(undefined);
    try {
      const record = await ctx.client.records.create(ctx.entity, data, { idempotencyKey: attempt.key });
      attempt = undefined;
      if (!ctx.current()) return;
      ctx.root.replaceChildren(statusNode(`Created ${record.number}`));
      ctx.created({ id: record.id, number: record.number });
    } catch (err) {
      if (!ctx.current()) return;
      const problem = ctx.report(err);
      const unmatched = form.setErrors(problem.fields, problem.code);
      // A 422 whose every error sits on a field needs no banner; anything else is page-level. The form and its data stay.
      const fieldOnly = problem.status === 422 && problem.fields !== undefined && problem.fields.length > 0 && unmatched.length === 0;
      const notWritable = problem.status === 422 && problem.code === FIELD_NOT_WRITABLE;
      if (!fieldOnly) {
        page.textContent = notWritable ? FIELD_NOT_WRITABLE_BANNER : problem.detail || problem.title || problem.code;
        page.hidden = false;
      }
    } finally {
      inFlight = false;
      submit.removeAttribute("disabled");
    }
  }
}

function statusNode(text: string): HTMLElement {
  const s = el("div", "status", text);
  s.setAttribute("role", "status");
  return s;
}
