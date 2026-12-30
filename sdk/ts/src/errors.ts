/** Field-level detail of an RFC 9457 problem (`errors[]`). */
export interface FieldError {
  pointer: string;
  rule?: string;
  /** `theme_invalid`: the refused token and why. */
  token?: string;
  reason?: string;
  /** `theme_invalid` and `theme_contrast`: the mode refused. */
  mode?: "light" | "dark";
  /** `theme_contrast`: the failing pair, its ratio and the ratio it needs. */
  pair?: string;
  ratio?: number;
  required?: number;
}

/** Why a change widens access (`second_approval_required` and a change request). `pointer` points into the body of `PUT .../access`. */
export interface ChangeReason {
  code: string;
  pointer: string;
  op?: string;
  field?: string;
}

export interface ProblemInit {
  status: number;
  code: string;
  title: string;
  detail: string;
  fields?: FieldError[];
  /** `second_approval_required`: why the change widens access. */
  reasons?: ChangeReason[];
  indexProgress?: number;
  /** Members a problem adds about what changed meanwhile (412 and 409 of a workflow draft). */
  changed?: ProblemChange;
  /** The problem's `instance`, the reference to quote to support; absent on the 404 of a resource that may be another tenant's. */
  instance?: string;
}

/** Who changed what the caller tried to change, and when: a workflow draft's 412 (`updated_*`) and 409 `version_changed`. */
export interface ProblemChange {
  updated_by?: { id: string; display_name: string | null };
  updated_at?: string;
  current_version?: number;
  published_by?: { id: string; display_name: string | null } | null;
  published_at?: string | null;
}

/** An RFC 9457 problem answered by the API. `code` is registered in api/errors.yaml. */
export class NavaProblem extends Error {
  readonly status: number;
  readonly code: string;
  readonly title: string;
  readonly detail: string;
  readonly fields?: FieldError[];
  /** `second_approval_required` (409): why the change widens access. */
  readonly reasons?: ChangeReason[];
  /** `field_not_ready` (422): how far the filtered field's index is, a whole percentage 0 to 100. */
  readonly indexProgress?: number;
  readonly changed?: ProblemChange;
  /** The problem's `instance`, a reference to quote to support. */
  readonly instance?: string;

  constructor(init: ProblemInit) {
    super(init.detail || init.title || init.code);
    this.name = new.target.name;
    this.status = init.status;
    this.code = init.code;
    this.title = init.title;
    this.detail = init.detail;
    if (init.fields) this.fields = init.fields;
    if (init.reasons) this.reasons = init.reasons;
    if (init.indexProgress !== undefined) this.indexProgress = init.indexProgress;
    if (init.instance !== undefined) this.instance = init.instance;
    if (init.changed) this.changed = init.changed;
  }
}

/** 412: the `If-Match` version is not the newest. */
export class VersionConflict extends NavaProblem {}

/** 429: `retryAfter` is the advised wait in seconds (undefined when the header is absent). */
export class RateLimited extends NavaProblem {
  readonly retryAfter: number | undefined;

  constructor(init: ProblemInit, retryAfter?: number) {
    super(init);
    this.retryAfter = retryAfter;
  }
}

function parseRetryAfter(value: string | null): number | undefined {
  if (value === null) return undefined;
  const seconds = Number(value);
  if (Number.isFinite(seconds) && seconds >= 0) return seconds;
  const at = Date.parse(value);
  return Number.isNaN(at) ? undefined : Math.max(0, Math.ceil((at - Date.now()) / 1000));
}

/** Builds the typed error for a non-2xx response. Never throws; a non-JSON body still yields a NavaProblem. */
export async function problemFromResponse(res: Response): Promise<NavaProblem> {
  let body: Record<string, unknown> = {};
  try {
    const parsed: unknown = JSON.parse(await res.text());
    if (parsed && typeof parsed === "object") body = parsed as Record<string, unknown>;
  } catch {
    // keep the empty body
  }
  const str = (v: unknown, d: string) => (typeof v === "string" ? v : d);
  const init: ProblemInit = {
    status: res.status,
    code: str(body.code, "unknown"),
    title: str(body.title, res.statusText),
    detail: str(body.detail, ""),
  };
  if (typeof body.index_progress === "number" && Number.isFinite(body.index_progress)) init.indexProgress = Math.min(100, Math.max(0, Math.round(body.index_progress)));
  if (typeof body.instance === "string" && body.instance !== "") init.instance = body.instance;
  if (Array.isArray(body.errors)) init.fields = body.errors as FieldError[];
  if (Array.isArray(body.reasons)) init.reasons = body.reasons as ChangeReason[];
  const changed = Object.fromEntries(["updated_by", "updated_at", "current_version", "published_by", "published_at"].filter((k) => k in body).map((k) => [k, body[k]]));
  if (Object.keys(changed).length > 0) init.changed = changed as ProblemChange;
  if (res.status === 412) return new VersionConflict(init);
  if (res.status === 429) return new RateLimited(init, parseRetryAfter(res.headers.get("Retry-After")));
  return new NavaProblem(init);
}
