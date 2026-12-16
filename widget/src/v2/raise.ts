import { NavaProblem } from "@nava/sdk";
import { V2Element, defineOnce, el } from "./base.ts";
import { FORM_PARTS } from "./contract.ts";
import { FIELD_NOT_WRITABLE, FIELD_NOT_WRITABLE_BANNER, renderCreateForm, writableFields } from "../render.ts";
import type { JsonSchema } from "../render.ts";

/**
 * `<nava-raise entity>` (ADR-007-A2 A2-3): the create form for one entity type; choosing the type stays with the host.
 * Form code: `form_schema ?? schema` from `GET /entity-types/{key}` (TICK-1457), limited to `/capabilities` `writable` (ADR-010-A7).
 * Fires `nava-created {entity, record_id}`.
 */
export class NavaRaise extends V2Element {
  static observedAttributes = ["base-url", "entity"];

  protected configProblem(): string | undefined {
    return this.missing(["entity"]);
  }

  protected async load(current: () => boolean): Promise<void> {
    const entity = this.getAttribute("entity")!;
    const skeleton = el("div", "skeleton");
    skeleton.setAttribute("role", "status");
    skeleton.setAttribute("aria-label", "Loading");
    this.root.replaceChildren(skeleton);
    let type;
    let writable;
    try {
      [type, writable] = await Promise.all([this.client!.entityTypes.get(entity), writableFields(this.client!, entity)]);
    } catch (err) {
      if (!current()) return;
      const p = this.emitError(err);
      if (p instanceof NavaProblem && p.status === 404) this.show("empty", "Not found", "status");
      else this.show("error-summary", p.detail || p.title || p.code, "alert");
      return;
    }
    if (!current()) return;
    // `form_schema` is the portal's form (S59); until the API sends it, the type's own schema is the form.
    const schema = ((type as { form_schema?: unknown }).form_schema ?? type.schema) as JsonSchema;
    const rendered = renderCreateForm(schema, FORM_PARTS, writable);
    if (!rendered.ok) {
      this.fail(new NavaProblem({ status: 0, code: "client_unsupported", title: "form cannot be shown", detail: rendered.message }));
      return;
    }
    const { form } = rendered;
    const page = el("div", "error-summary");
    page.setAttribute("role", "alert");
    page.hidden = true;
    const submit = el("button", "button primary", "Submit request");
    submit.setAttribute("type", "submit");
    const wrap = el("form", "composer");
    wrap.append(form.element, submit);
    this.root.replaceChildren(page, wrap);

    let inFlight = false;
    let attempt: { key: string; body: string } | undefined;
    wrap.addEventListener("submit", (e) => {
      (e as Event).preventDefault?.();
      if (!inFlight) void send();
    });

    const send = async (): Promise<void> => {
      const data = form.value();
      const body = JSON.stringify(data);
      // The same data as a failed attempt is a retry of that submission, so the key stays (I7).
      if (!attempt || attempt.body !== body) attempt = { key: globalThis.crypto.randomUUID(), body };
      inFlight = true;
      submit.setAttribute("disabled", "");
      page.hidden = true;
      page.textContent = "";
      form.setErrors(undefined);
      try {
        const record = await this.client!.records.create(entity, data, { idempotencyKey: attempt.key });
        attempt = undefined;
        // The record exists whatever the view is doing now: the host must hear about it.
        this.emit("nava-created", { entity, record_id: record.id });
        if (!current()) return;
        const done = el("div", "banner", `Request ${record.number} created.`);
        done.setAttribute("role", "status");
        this.root.replaceChildren(done);
      } catch (err) {
        if (!current()) return;
        const problem = this.emitError(err);
        const unmatched = form.setErrors(problem.fields, problem.code);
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
    };
  }
}

defineRaise();
export function defineRaise(): void {
  defineOnce("nava-raise", NavaRaise);
}
