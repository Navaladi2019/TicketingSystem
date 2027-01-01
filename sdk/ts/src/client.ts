import createOpenApiClient from "openapi-fetch";
import type { components, operations, paths } from "./generated/schema.js";
import { NavaProblem, problemFromResponse } from "./errors.ts";
import { SDK_VERSION } from "./version.ts";

export type NavaRecord = components["schemas"]["Record"];

interface BaseOptions {
  baseUrl: string;
  fetch?: typeof globalThis.fetch;
}

/** A bearer token on every request (staff), or the outside user's session cookie (ADR-017 D6). */
export type ClientOptions = BaseOptions &
  (
    | {
        /**
         * Called before each request, and once more after a 401, then with `{ rejected }`: the token the
         * server refused, so a provider can refresh instead of returning it again. The token is never kept
         * beyond the call.
         */
        getToken: (ctx?: { rejected: string }) => Promise<string>;
        cookie?: never;
      }
    | {
        /** Cookie mode: same-origin credentials and no `Authorization` header. A 401 is not retried. */
        cookie: true;
        getToken?: never;
      }
  );

type Scalar = string | number | boolean;
/** Range bounds for a number or date field (ADR-006 D6): `{ gte: 1, lt: 10 }` becomes `filter[f][gte]=1&filter[f][lt]=10`. */
export type RangeFilter = Partial<Record<"lt" | "lte" | "gt" | "gte", Scalar>>;
/** `{ empty: true }` becomes `filter[<property>][empty]=true`: the records whose person or group property is blank. */
export type EmptyFilter = { empty: true };

export interface ListOptions {
  /** `filter[<property>]=value`; an array becomes `filter[<property>][in]=a,b`; an object of bounds becomes `filter[<property>][gte]=...`. */
  filter?: Record<string, Scalar | Scalar[] | RangeFilter | EmptyFilter>;
  pageSize?: number;
  /** `sort=<property>` or `sort=-<property>` (descending); the default is `-updated_at`. */
  sort?: string;
  /** Start after this cursor (`listPage` only; `list` follows cursors itself). */
  cursor?: string;
}

export type RecordPage = components["schemas"]["RecordList"];
export type EntityTypeVersion = components["schemas"]["EntityTypeVersion"];

export type RecordHistory = components["schemas"]["RecordHistory"];
export type AuditEntryList = components["schemas"]["AuditEntryList"];
export type AuditListOptions = NonNullable<operations["listAuditEntries"]["parameters"]["query"]>;
export type AuditExportOptions = NonNullable<operations["exportAuditEntries"]["parameters"]["query"]>;
/** A finished audit export: the whole body, held in memory, and the media type the API sent. */
export interface AuditExport {
  blob: Blob;
  contentType: string;
}

export type EntityTypeSummary = components["schemas"]["EntityTypeSummary"];
export type EntityTypeList = components["schemas"]["EntityTypeList"];
export type Capabilities = components["schemas"]["Capabilities"];
export type Comment = components["schemas"]["Comment"];
export type CommentList = components["schemas"]["CommentList"];
export type RecordChange = components["schemas"]["RecordChange"];
export type RecordTransition = components["schemas"]["RecordTransition"];
export type RecordTransitioned = components["schemas"]["RecordTransitioned"];

export type BackfillFailureList = components["schemas"]["BackfillFailureList"];
export type BackfillStatus = components["schemas"]["BackfillStatus"];
export type AccessPolicy = components["schemas"]["AccessPolicy"];
export type AccessExplanation = components["schemas"]["AccessExplanation"];
export type AccessEvaluation = components["schemas"]["AccessEvaluation"];
export type AccessImpact = components["schemas"]["AccessImpact"];
export type AccessChangeRequest = components["schemas"]["AccessChangeRequest"];
export type AccessChangeRequestList = components["schemas"]["AccessChangeRequestList"];
export type AccessChangeReason = components["schemas"]["AccessChangeReason"];
export type TenantAccessTwoPerson = components["schemas"]["TenantAccessTwoPerson"] & { etag: string };
/** What a create sends (the generated request body; the server checks every member). */
export type CreateEntityTypeBody = components["schemas"]["CreateEntityTypeRequest"];

export type Me = components["schemas"]["Me"];
export type ClaimedTicket = components["schemas"]["ClaimedTicket"];
export type GuestCode = components["schemas"]["GuestCode"];
export type PrincipalName = components["schemas"]["PrincipalName"];
export type GroupList = components["schemas"]["GroupList"];
export type TenantTimeZone = components["schemas"]["TenantTimeZone"];
/** The tenant's brand theme (ADR-007-A2 § Theme); `dark` is absent when the tenant set none. */
export type TenantTheme = components["schemas"]["TenantTheme"];
export type RecordRun = components["schemas"]["RecordRun"];
export type RecordRunList = components["schemas"]["RecordRunList"];
export type WorkflowRun = components["schemas"]["WorkflowRun"];
export type WorkflowRunStep = components["schemas"]["WorkflowRunStep"];
export type WorkflowRunState = components["schemas"]["WorkflowRunState"];
/** The caller's own display time zone (`null`: none set) with the `ETag` a change must send. */
export type MyTimeZone = components["schemas"]["MyTimeZone"] & { etag: string };

export type WorkflowDefinitionList = components["schemas"]["WorkflowDefinitionList"];
export type WorkflowDefinitionSummary = components["schemas"]["WorkflowDefinitionSummary"];
export type WorkflowBoard = components["schemas"]["WorkflowBoard"];
export type WorkflowBoardCard = components["schemas"]["WorkflowBoardCard"];
export type WorkflowBoardCardList = components["schemas"]["WorkflowBoardCardList"];
export type WorkflowRunCount = components["schemas"]["WorkflowRunCount"];
export type WorkflowDefinitionVersionList = components["schemas"]["WorkflowDefinitionVersionList"];
export type WorkflowStepType = components["schemas"]["WorkflowStepType"];
export type WorkflowDraftCheck = components["schemas"]["WorkflowDraftCheck"];

/** A response as the text the server sent. A workflow's `body` holds numbers that `JSON.parse` would round. */
export interface RawJson {
  text: string;
}

/** The most ids `GET /principals` takes in one call. */
export const PRINCIPALS_MAX_IDS = 100;

export interface NavaClient {
  /** The workflow builder's operations (ADR-024). Tenant admins; the reads also tenant auditors. */
  workflows: {
    /** One page, ordered by key. */
    list(o?: { cursor?: string; limit?: number }): Promise<WorkflowDefinitionList>;
    /** How many runs are at each step (tenant admin or auditor). `version` counts the runs of that version alone. */
    board(key: string, o?: { version?: number }): Promise<WorkflowBoard>;
    /** One page of the runs of a board's entry, oldest first: `runs` is `failed`, `hidden` or the id of a step. */
    boardRuns(key: string, runs: string, o?: { version?: number; cursor?: string; limit?: number }): Promise<WorkflowBoardCardList>;
    /** Published versions, newest first. */
    versions(key: string, o?: { limit?: number }): Promise<WorkflowDefinitionVersionList>;
    /** One published version, as text. */
    version(key: string, n: number): Promise<RawJson>;
    stepTypes(): Promise<WorkflowStepType[]>;
    /** The saved draft, as text, with its ETag. */
    draft(key: string): Promise<RawJson & { etag: string }>;
    /** `json` is the request body, sent as it is. `etag: null` creates (`If-None-Match: *`). */
    saveDraft(key: string, json: string, o: { etag: string | null; idempotencyKey?: string }): Promise<{ etag: string }>;
    discardDraft(key: string, o: { etag: string; idempotencyKey?: string }): Promise<void>;
    check(key: string): Promise<WorkflowDraftCheck>;
    publishDraft(key: string, o: { etag: string; includeAlreadyDue: boolean; idempotencyKey?: string }): Promise<{ version: number }>;
    setEnabled(key: string, enabled: boolean, o?: { idempotencyKey?: string }): Promise<void>;
  };
  /** The caller as the access token resolved it (`GET /me`). */
  me: {
    get(): Promise<Me>;
    /** The caller's own time zone and its ETag (`GET /me/time-zone`). */
    getTimeZone(): Promise<MyTimeZone>;
    /**
     * Sets (an IANA name) or clears (`null`) the caller's own time zone. `etag` is the one from
     * `getTimeZone` or the last `setTimeZone`. One `Idempotency-Key` per submit: pass the same one
     * on a retry. A stale ETag is a 412 NavaProblem, a bad zone a 422.
     */
    setTimeZone(zone: string | null, o: { etag: string; idempotencyKey?: string }): Promise<MyTimeZone>;
  };
  guestTickets: {
    /** A signed-in customer moves a guest's ticket into their account. One `Idempotency-Key` per code: pass the same one on a retry. */
    claim(code: string, opts?: { idempotencyKey?: string }): Promise<ClaimedTicket>;
    /**
     * Staff give a guest's ticket a new code; the old one stops at once. The code is in this answer only, so a retry
     * with the same key is 409 `code_already_issued`. Pass the same `Idempotency-Key` when retrying one attempt.
     */
    reissueCode(type: string, id: string, opts?: { idempotencyKey?: string }): Promise<GuestCode>;
  };
  principals: {
    /** Display names for up to 100 ids; ids that do not resolve in the caller's tenant are absent. */
    list(ids: readonly string[]): Promise<PrincipalName[]>;
  };
  tenantSettings: {
    /** The tenant's time zone (tenant admins only: others get a 403 NavaProblem). */
    getTimeZone(): Promise<TenantTimeZone>;
    /** The tenant's theme with the `ETag` a change must send (any signed-in user; `{light: {}}` when unset). */
    getTheme(): Promise<TenantTheme & { etag: string }>;
    /** Whether a widening access change needs a second admin, with the `ETag` a change must send (tenant admin). */
    getAccessTwoPerson(): Promise<TenantAccessTwoPerson>;
    /**
     * Turns the two-person rule on (tenant admin). Turning it off is `accessChangeRequests.fileSetting`: a `false` here is
     * a 409 `second_approval_required` and writes nothing. `etag` is from the last read.
     */
    setAccessTwoPerson(enabled: boolean, o: { etag: string; idempotencyKey?: string }): Promise<TenantAccessTwoPerson>;
    /**
     * Replaces the theme (tenant admin). `etag` is from `getTheme` or the last `setTheme`; a stale one is a
     * VersionConflict, a refused value or contrast pair a 422. One `Idempotency-Key` per submit.
     */
    setTheme(theme: TenantTheme, o: { etag: string; idempotencyKey?: string }): Promise<TenantTheme & { etag: string }>;
  };
  groups: {
    /** Every live group of the tenant, as `{id, path}` (tenant admins only: others get a 403 NavaProblem). */
    list(o?: { q?: string; cursor?: string }): Promise<GroupList>;
  };
  accessChangeRequests: {
    /** One page (50, newest first). No `kind` filter: follow `next_cursor` to see them all. */
    list(o?: { state?: "pending" | "approved" | "rejected" | "withdrawn"; entityType?: string; cursor?: string }): Promise<AccessChangeRequestList>;
    get(id: string): Promise<AccessChangeRequest>;
    /** Files a widening change of one entity type for approval (tenant admin). */
    fileAcl(key: string, body: { document: unknown; masks: unknown; base_acl_version: number }, o?: { idempotencyKey?: string }): Promise<AccessChangeRequest>;
    /** Files the request to turn the two-person rule off: `{kind: "setting", setting_value: false}`. */
    fileSetting(o?: { idempotencyKey?: string }): Promise<AccessChangeRequest>;
    /** Another admin approves and applies it. Answers the published policy (`acl`) or `{enabled}` (`setting`). */
    approve(id: string, o?: { idempotencyKey?: string }): Promise<Record<string, unknown>>;
    reject(id: string, o?: { idempotencyKey?: string }): Promise<AccessChangeRequest>;
    /** The requester takes it back. */
    withdraw(id: string, o?: { idempotencyKey?: string }): Promise<AccessChangeRequest>;
  };
  records: {
    list(type: string, opts?: ListOptions): AsyncIterable<NavaRecord>;
    /** One page, with `next_cursor` and the total: for a UI that pages on demand. */
    listPage(type: string, opts?: ListOptions): Promise<RecordPage>;
    get(type: string, id: string): Promise<{ record: NavaRecord; version: number }>;
    create(type: string, data: Record<string, unknown>, opts?: { idempotencyKey?: string }): Promise<NavaRecord>;
    /** A merge patch on `data` and/or the new `state` (a state change alone sends no `data`). `version` goes in `If-Match`. */
    update(type: string, id: string, patch: Record<string, unknown>, opts: { version: number; state?: string }): Promise<NavaRecord>;
    /** One page of a record's change history, newest first, shaped by the caller's field masks. */
    history(type: string, id: string, opts?: { cursor?: string; limit?: number }): Promise<RecordHistory>;
    /** One page of the workflow runs of a record, newest first; runs hidden from the caller are left out. 403 for the person who raised it. */
    runs(type: string, id: string, opts?: { cursor?: string; limit?: number }): Promise<RecordRunList>;
    /** A record's comments, oldest first. A caller without the ACL op `internal` gets public comments only. */
    comments: {
      list(type: string, id: string, opts?: { cursor?: string; limit?: number }): Promise<CommentList>;
      /** One `Idempotency-Key` per submission: pass the same key when retrying it. */
      add(type: string, id: string, body: string, opts?: { visibility?: "public" | "internal"; idempotencyKey?: string }): Promise<Comment>;
    };
    transitions: {
      /** The moves the caller may make now, labels in the locale of `acceptLanguage` (text, never markup). Possibly empty. */
      list(type: string, id: string, opts?: { acceptLanguage?: string }): Promise<RecordTransition[]>;
      /** Moves the record to `to`. `version` is the one last read; one `Idempotency-Key` per submission (pass the same on a retry). The answer is `{record_id, state, version}` only. */
      take(type: string, id: string, to: string, opts: { version: number; comment?: string; idempotencyKey?: string }): Promise<RecordTransitioned>;
    };
  };
  workflowRuns: {
    /** One run and the steps the caller may see (tenant admin or auditor). */
    get(id: string): Promise<WorkflowRun>;
    /** Stops an open run (tenant admin, a person). One `Idempotency-Key` per submission: pass the same one on a retry. */
    stop(id: string, opts?: { idempotencyKey?: string }): Promise<WorkflowRun>;
    /** Starts a new run from the step where a failed one failed, and returns the new run (tenant admin, a person). `Idempotency-Key` as for `stop`. */
    retry(id: string, opts?: { idempotencyKey?: string }): Promise<WorkflowRun>;
  };
  audit: {
    /** One page of the tenant's audit timeline (`audit.read`); diffs are masked for the caller. */
    listPage(opts?: AuditListOptions): Promise<AuditEntryList>;
    /**
     * Download the audit export (`audit.export`) into a Blob. The token goes in the Authorization header, never in a URL.
     * `onProgress` gets the bytes received so far. A second export while one runs rejects with a 409 `NavaProblem`.
     */
    export(opts?: AuditExportOptions, ctl?: { onProgress?: (bytes: number) => void; signal?: AbortSignal }): Promise<AuditExport>;
  };
  entityTypes: {
    /** The current published version, including its JSON Schema. */
    get(key: string): Promise<EntityTypeVersion>;
    /** One page of the tenant's entity types, ordered by key. */
    list(opts?: { cursor?: string; limit?: number }): Promise<EntityTypeList>;
    /** What the caller can do with records of the type (a hint for a screen; every request is still authorized). */
    capabilities(key: string): Promise<Capabilities>;
    /** Creates the type and its version 1 (tenant admin). One `Idempotency-Key` per submit: pass the same one on a retry. */
    create(body: CreateEntityTypeBody, opts?: { idempotencyKey?: string }): Promise<EntityTypeVersion>;
    /** Publishes the next version (tenant admin). `version` is the current one and goes in `If-Match`; a stale one is a 412 VersionConflict. */
    publish(key: string, body: components["schemas"]["PublishEntityTypeVersionRequest"], opts: { version: number; idempotencyKey?: string }): Promise<EntityTypeVersion>;
    /** One published version, read as stored. */
    version(key: string, n: number): Promise<EntityTypeVersion>;
    /** The records the newest backfill job could not rewrite (entity-type admin). */
    backfillFailures(key: string, opts?: { cursor?: string; limit?: number }): Promise<BackfillFailureList>;
  };
  access: {
    /** The published access policy (tenant admin). Never published is a 404 NavaProblem. */
    get(key: string): Promise<AccessPolicy>;
    /**
     * Publishes the next policy. `masks` is sent as given: omitting it removes every mask, so callers
     * pass the full list. `version` is the one read (`0` when `get` was a 404) and goes in `If-Match`.
     */
    put(key: string, body: components["schemas"]["PutAccessPolicyRequest"], opts: { version: number; idempotencyKey?: string }): Promise<AccessPolicy>;
    /**
     * Dry run of a draft (tenant admin): its problems, or its classification and impact (counts and keys, never values).
     * `version` is the one read (`0` when never published) and goes in `If-Match`.
     */
    evaluate(key: string, body: { document: unknown; masks?: unknown }, o: { version: number }): Promise<AccessEvaluation>;
    /** Why a user can or cannot read a record, by the published policy (tenant admin). */
    explain(q: { entity: string; record: string; user: string }): Promise<AccessExplanation>;
  };
}

function serializeQuery(q: { limit?: number; cursor?: string; sort?: string; filter?: ListOptions["filter"] }): string {
  const p = new URLSearchParams();
  if (q.limit !== undefined) p.append("limit", String(q.limit));
  if (q.cursor !== undefined) p.append("cursor", q.cursor);
  if (q.sort !== undefined) p.append("sort", q.sort);
  for (const [prop, val] of Object.entries(q.filter ?? {})) {
    if (Array.isArray(val)) p.append(`filter[${prop}][in]`, val.join(","));
    else if (val === null || val === undefined) continue;
    else if (typeof val === "object") {
      for (const [op, v] of Object.entries(val)) if (v !== undefined) p.append(`filter[${prop}][${op}]`, String(v));
    } else p.append(`filter[${prop}]`, String(val));
  }
  return p.toString();
}

export function createClient(opts: ClientOptions): NavaClient {
  const baseFetch = opts.fetch ?? globalThis.fetch.bind(globalThis);

  // Wraps every request: token before it, one retry after a 401 with a fresh token, SDK header always.
  // The retry is a clone of the original, so it carries the same Idempotency-Key.
  const authedFetch = async (input: Request): Promise<Response> => {
    if (opts.cookie) {
      input.headers.set("Nava-SDK", `ts/${SDK_VERSION}`);
      const res = await baseFetch(new Request(input, { credentials: "same-origin" }));
      if (!res.ok) throw await problemFromResponse(res);
      return res;
    }
    const { getToken } = opts;
    const retry = input.clone();
    let used = "";
    const send = async (req: Request, rejected?: string) => {
      used = await (rejected === undefined ? getToken() : getToken({ rejected }));
      req.headers.set("Authorization", `Bearer ${used}`);
      req.headers.set("Nava-SDK", `ts/${SDK_VERSION}`);
      return baseFetch(req);
    };
    let res = await send(input);
    if (res.status === 401) res = await send(retry, used);
    // Throwing here, before openapi-fetch reads the body, keeps the problem body readable.
    if (!res.ok) throw await problemFromResponse(res);
    return res;
  };

  const api = createOpenApiClient<paths>({ baseUrl: opts.baseUrl, fetch: authedFetch });

  function check<T>(r: { data?: T; response: Response }): { data: T } {
    if (r.data === undefined) throw new NavaProblem({ status: r.response.status, code: "unknown", title: "empty response", detail: "" });
    return { data: r.data };
  }

  async function listPage(type: string, o: ListOptions = {}): Promise<RecordPage> {
    const q = { limit: o.pageSize, cursor: o.cursor, sort: o.sort, filter: o.filter };
    const r = await api.GET("/api/v1/records/{entity}", {
      params: { path: { entity: type } },
      querySerializer: () => serializeQuery(q),
    });
    return check(r).data;
  }

  return {
    me: {
      async get() {
        return check(await api.GET("/api/v1/me")).data;
      },
      async getTimeZone() {
        const r = await api.GET("/api/v1/me/time-zone");
        return { ...check(r).data, etag: r.response.headers.get("ETag") ?? "" };
      },
      async setTimeZone(zone, o) {
        const r = await api.PUT("/api/v1/me/time-zone", {
          params: { header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID(), "If-Match": o.etag } },
          body: { time_zone: zone },
        });
        return { ...check(r).data, etag: r.response.headers.get("ETag") ?? "" };
      },
    },
    guestTickets: {
      async claim(code, o = {}) {
        const r = await api.POST("/api/v1/guest-tickets:claim", {
          params: { header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body: { code },
        });
        return check(r).data;
      },
      async reissueCode(type, id, o = {}) {
        const r = await api.POST("/api/v1/records/{entity}/{id}/guest-code", {
          params: { path: { entity: type, id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
        });
        return check(r).data;
      },
    },
    principals: {
      async list(ids) {
        if (ids.length === 0) return [];
        if (ids.length > PRINCIPALS_MAX_IDS) throw new RangeError(`principals.list takes at most ${PRINCIPALS_MAX_IDS} ids`);
        const r = await api.GET("/api/v1/principals", {
          // The contract is `style: form, explode: false`: one comma-separated id parameter.
          querySerializer: () => new URLSearchParams({ id: ids.join(",") }).toString(),
        });
        return check(r).data.items;
      },
    },
    tenantSettings: {
      async getTimeZone() {
        return check(await api.GET("/api/v1/tenant/settings/time-zone")).data;
      },
      async getTheme() {
        const r = await api.GET("/api/v1/tenant/settings/theme");
        return { ...check(r).data, etag: r.response.headers.get("ETag") ?? "" };
      },
      async getAccessTwoPerson() {
        const r = await api.GET("/api/v1/tenant/settings/access-two-person");
        return { ...check(r).data, etag: r.response.headers.get("ETag") ?? "" };
      },
      async setAccessTwoPerson(enabled, o) {
        const r = await api.PUT("/api/v1/tenant/settings/access-two-person", {
          params: { header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID(), "If-Match": o.etag } },
          body: { enabled },
        });
        return { ...check(r).data, etag: r.response.headers.get("ETag") ?? "" };
      },
      async setTheme(theme, o) {
        const r = await api.PUT("/api/v1/tenant/settings/theme", {
          params: { header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID(), "If-Match": o.etag } },
          body: theme,
        });
        return { ...check(r).data, etag: r.response.headers.get("ETag") ?? "" };
      },
    },
    groups: {
      async list(o = {}) {
        return check(await api.GET("/api/v1/groups", { params: { query: { q: o.q, cursor: o.cursor } } })).data;
      },
    },
    accessChangeRequests: {
      async list(o = {}) {
        return check(await api.GET("/api/v1/access-change-requests", { params: { query: { state: o.state, entity_type: o.entityType, cursor: o.cursor } } })).data;
      },
      async get(id) {
        return check(await api.GET("/api/v1/access-change-requests/{id}", { params: { path: { id } } })).data;
      },
      async fileAcl(key, body, o = {}) {
        const r = await api.POST("/api/v1/entity-types/{key}/access-change-requests", {
          params: { path: { key }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body,
        });
        return check(r).data;
      },
      async fileSetting(o = {}) {
        const r = await api.POST("/api/v1/access-change-requests", {
          params: { header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body: { kind: "setting", setting_value: false },
        });
        return check(r).data;
      },
      async approve(id, o = {}) {
        const r = await api.POST("/api/v1/access-change-requests/{id}:approve", { params: { path: { id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } } });
        return check(r).data;
      },
      async reject(id, o = {}) {
        const r = await api.POST("/api/v1/access-change-requests/{id}:reject", { params: { path: { id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } } });
        return check(r).data;
      },
      async withdraw(id, o = {}) {
        const r = await api.POST("/api/v1/access-change-requests/{id}:withdraw", { params: { path: { id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } } });
        return check(r).data;
      },
    },
    records: {
      listPage,

      async *list(type, o = {}) {
        let cursor: string | undefined = o.cursor;
        do {
          const data = await listPage(type, { ...o, cursor });
          yield* data.items;
          cursor = data.next_cursor ?? undefined;
        } while (cursor);
      },

      async get(type, id) {
        const { data } = check(await api.GET("/api/v1/records/{entity}/{id}", { params: { path: { entity: type, id } } }));
        return { record: data, version: data.version };
      },

      async create(type, data, o = {}) {
        const key = o.idempotencyKey ?? globalThis.crypto.randomUUID();
        const r = await api.POST("/api/v1/records/{entity}", {
          params: { path: { entity: type }, header: { "Idempotency-Key": key } },
          body: { data },
        });
        return check(r).data;
      },

      async update(type, id, patch, o) {
        const r = await api.PATCH("/api/v1/records/{entity}/{id}", {
          params: {
            path: { entity: type, id },
            header: { "If-Match": `W/"${o.version}"`, "Idempotency-Key": globalThis.crypto.randomUUID() },
          },
          body: { ...(o.state !== undefined && Object.keys(patch).length === 0 ? {} : { data: patch }), ...(o.state !== undefined ? { state: o.state } : {}) },
          headers: { "Content-Type": "application/merge-patch+json" },
        });
        return check(r).data;
      },

      async history(type, id, o = {}) {
        const r = await api.GET("/api/v1/records/{entity}/{id}/history", {
          params: { path: { entity: type, id }, query: { cursor: o.cursor, limit: o.limit } },
        });
        return check(r).data;
      },

      async runs(type, id, o = {}) {
        const r = await api.GET("/api/v1/records/{entity}/{id}/runs", {
          params: { path: { entity: type, id }, query: { cursor: o.cursor, limit: o.limit } },
        });
        return check(r).data;
      },

      comments: {
        async list(type, id, o = {}) {
          const r = await api.GET("/api/v1/records/{entity}/{id}/comments", {
            params: { path: { entity: type, id }, query: { cursor: o.cursor, limit: o.limit } },
          });
          return check(r).data;
        },
        async add(type, id, body, o = {}) {
          const r = await api.POST("/api/v1/records/{entity}/{id}/comments", {
            params: { path: { entity: type, id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
            body: { visibility: o.visibility ?? "public", body },
          });
          return check(r).data;
        },
      },
      transitions: {
        async list(type, id, o = {}) {
          const r = await api.GET("/api/v1/records/{entity}/{id}/transitions", {
            params: { path: { entity: type, id }, header: o.acceptLanguage ? { "Accept-Language": o.acceptLanguage } : {} },
          });
          return check(r).data;
        },
        async take(type, id, to, o) {
          const r = await api.POST("/api/v1/records/{entity}/{id}/transitions", {
            params: { path: { entity: type, id }, header: { "If-Match": `W/"${o.version}"`, "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
            body: o.comment === undefined ? { to } : { to, comment: o.comment },
          });
          return check(r).data;
        },
      },
    },
    workflowRuns: {
      async get(id) {
        return check(await api.GET("/api/v1/workflow-runs/{id}", { params: { path: { id } } })).data;
      },
      async stop(id, o = {}) {
        const r = await api.POST("/api/v1/workflow-runs/{id}:stop", {
          params: { path: { id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
        });
        return check(r).data;
      },
      async retry(id, o = {}) {
        const r = await api.POST("/api/v1/workflow-runs/{id}:retry", {
          params: { path: { id }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
        });
        return check(r).data;
      },
    },
    audit: {
      async listPage(o = {}) {
        return check(await api.GET("/api/v1/audit/entries", { params: { query: o } })).data;
      },
      async export(o = {}, ctl = {}) {
        const r = await api.GET("/api/v1/audit/entries:export", { params: { query: o }, parseAs: "stream", ...(ctl.signal ? { signal: ctl.signal } : {}) });
        const body = r.response.body;
        const contentType = r.response.headers.get("content-type") ?? "application/octet-stream";
        if (!body) return { blob: new Blob([], { type: contentType }), contentType };
        const reader = body.getReader();
        const parts: Uint8Array<ArrayBuffer>[] = [];
        let bytes = 0;
        for (;;) {
          const { done, value } = await reader.read();
          if (done) break;
          parts.push(value as Uint8Array<ArrayBuffer>);
          bytes += value.byteLength;
          ctl.onProgress?.(bytes);
        }
        return { blob: new Blob(parts, { type: contentType }), contentType };
      },
    },
    entityTypes: {
      async get(key) {
        return check(await api.GET("/api/v1/entity-types/{key}", { params: { path: { key } } })).data;
      },
      async list(o = {}) {
        return check(await api.GET("/api/v1/entity-types", { params: { query: { cursor: o.cursor, limit: o.limit } } })).data;
      },
      async capabilities(key) {
        return check(await api.GET("/api/v1/entity-types/{key}/capabilities", { params: { path: { key } } })).data;
      },
      async create(body, o = {}) {
        const r = await api.POST("/api/v1/entity-types", {
          params: { header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body,
        });
        return check(r).data;
      },
      async publish(key, body, o) {
        const r = await api.POST("/api/v1/entity-types/{key}/versions", {
          params: { path: { key }, header: { "If-Match": `W/"${o.version}"`, "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body,
        });
        return check(r).data;
      },
      async version(key, n) {
        return check(await api.GET("/api/v1/entity-types/{key}/versions/{n}", { params: { path: { key, n } } })).data;
      },
      async backfillFailures(key, o = {}) {
        return check(await api.GET("/api/v1/entity-types/{key}/backfill/failures", { params: { path: { key }, query: { cursor: o.cursor, limit: o.limit } } })).data;
      },
    },
    workflows: {
      async list(o = {}) {
        return check(await api.GET("/api/v1/workflow-definitions", { params: { query: { cursor: o.cursor, limit: o.limit } } })).data;
      },
      async board(key, o = {}) {
        const r = await api.GET("/api/v1/workflow-definitions/{key}/board", { params: { path: { key }, query: { version: o.version } } });
        return check(r).data as WorkflowBoard; // the cards only come with `runs`
      },
      async boardRuns(key, runs, o = {}) {
        const r = await api.GET("/api/v1/workflow-definitions/{key}/board", {
          params: { path: { key }, query: { runs, version: o.version, cursor: o.cursor, limit: o.limit } },
        });
        return check(r).data as WorkflowBoardCardList;
      },
      async versions(key, o = {}) {
        return check(await api.GET("/api/v1/workflow-definitions/{key}/versions", { params: { path: { key }, query: { limit: o.limit } } })).data;
      },
      async version(key, n) {
        const r = await api.GET("/api/v1/workflow-definitions/{key}/versions/{n}", { params: { path: { key, n } }, parseAs: "text" });
        return { text: check(r).data as unknown as string };
      },
      async stepTypes() {
        return check(await api.GET("/api/v1/workflow-step-types")).data.step_types;
      },
      async draft(key) {
        const r = await api.GET("/api/v1/workflow-definitions/{key}/draft", { params: { path: { key } }, parseAs: "text" });
        return { text: check(r).data as unknown as string, etag: r.response.headers.get("ETag") ?? "" };
      },
      async saveDraft(key, json, o) {
        const r = await api.PUT("/api/v1/workflow-definitions/{key}/draft", {
          params: {
            path: { key },
            header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID(), ...(o.etag === null ? { "If-None-Match": "*" } : { "If-Match": o.etag }) },
          },
          body: json as never,
          bodySerializer: (b) => b as unknown as string,
          parseAs: "text",
        });
        return { etag: r.response.headers.get("ETag") ?? "" };
      },
      async discardDraft(key, o) {
        await api.DELETE("/api/v1/workflow-definitions/{key}/draft", {
          params: { path: { key }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID(), "If-Match": o.etag } },
        });
      },
      async check(key) {
        return check(await api.POST("/api/v1/workflow-definitions/{key}/draft:check", { params: { path: { key } } })).data;
      },
      async publishDraft(key, o) {
        const r = await api.POST("/api/v1/workflow-definitions/{key}/draft:publish", {
          params: { path: { key }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID(), "If-Match": o.etag } },
          body: { include_already_due: o.includeAlreadyDue } as never,
          // The answer echoes the body, which this caller does not read.
          parseAs: "text",
        });
        return { version: (JSON.parse(check(r).data as unknown as string) as { version: number }).version };
      },
      async setEnabled(key, enabled, o = {}) {
        await api.PUT("/api/v1/workflow-definitions/{key}/state", {
          params: { path: { key }, header: { "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body: { enabled } as never,
        });
      },
    },
    access: {
      async get(key) {
        return check(await api.GET("/api/v1/entity-types/{key}/access", { params: { path: { key } } })).data;
      },
      async put(key, body, o) {
        const r = await api.PUT("/api/v1/entity-types/{key}/access", {
          params: { path: { key }, header: { "If-Match": `W/"${o.version}"`, "Idempotency-Key": o.idempotencyKey ?? globalThis.crypto.randomUUID() } },
          body,
        });
        return check(r).data;
      },
      async evaluate(key, body, o) {
        const r = await api.POST("/api/v1/entity-types/{key}/access:evaluate", {
          params: { path: { key }, header: { "If-Match": `W/"${o.version}"` } },
          body,
        });
        return check(r).data;
      },
      async explain(q) {
        return check(await api.GET("/api/v1/access/explain", { params: { query: q } })).data;
      },
    },
  };
}
