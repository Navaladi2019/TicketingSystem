// The WorkflowClient over the public API, through @nava/sdk. A workflow's `body` is read from and written to the
// response text: JSON.parse rounds the long numbers that the engine compares exactly.
import { NavaProblem, RateLimited, type NavaClient, type WorkflowDefinitionSummary } from "@nava/sdk"

import { WorkflowError, type CheckResult, type Problem, type RecordField, type RecordType, type StepType, type WorkflowClient, type WorkflowDraft, type WorkflowSummary } from "./client"
import { FORMAT, readBody, writeBody } from "./model"

/** A string, matched so that brackets inside it are left alone, or one bracket, colon or comma. */
const TOKEN = /"(?:\\.|[^"\\])*"|[{}[\]:,]/g

/** The members of a JSON object, each as it is written in `text`. */
export function rawMembers(text: string): Record<string, string> {
  JSON.parse(text)
  const out: Record<string, string> = {}
  let depth = 0
  let name: string | undefined
  let from = -1
  let previous = ""
  for (const m of text.matchAll(TOKEN)) {
    const token = m[0]
    if (depth === 1 && from >= 0 && (token === "," || token === "}")) {
      out[name!] = text.slice(from, m.index).trim()
      from = -1
    }
    if (depth === 1 && token === ":") from = m.index + 1
    else if (depth === 1 && token.startsWith('"') && (previous === "{" || previous === ",")) name = JSON.parse(token) as string
    if (token === "{" || token === "[") depth++
    else if (token === "}" || token === "]") depth--
    previous = token
  }
  return out
}

/** The request body of a save, with `body` as the text the builder wrote. */
export function draftRequest(draft: WorkflowDraft): string {
  const rest = JSON.stringify({
    base_version: draft.base_version,
    name: draft.name,
    labels: draft.labels,
    result_labels: draft.result_labels ?? {},
  })
  const layout = draft.layout === undefined ? "" : `"layout":${draft.layout},`
  return `{"body":${draft.body},${layout}${rest.slice(1)}`
}

function draftFrom(key: string, text: string, base?: number): WorkflowDraft {
  const raw = rawMembers(text)
  const member = <T,>(name: string): T | undefined => (raw[name] === undefined ? undefined : ((JSON.parse(raw[name]) ?? undefined) as T | undefined))
  const layout = raw.layout === "null" ? undefined : raw.layout
  return {
    body: raw.body!,
    name: member<string>("name") ?? key,
    labels: member<Record<string, string>>("labels") ?? {},
    result_labels: member<Record<string, string>>("result_labels") ?? {},
    ...(layout === undefined ? {} : { layout }),
    base_version: base ?? member<number>("base_version") ?? 0,
  }
}

/** A problem of a refused publish, which names a step by its key and one without a usable key by its position. */
const problemOf = (e: { pointer: string; rule?: string }): Problem => {
  const step = /^\/steps\/([^/]+)/.exec(e.pointer)?.[1]
  return { step: step === undefined || /^\d+$/.test(step) ? null : step.replace(/~1/g, "/").replace(/~0/g, "~"), pointer: e.pointer, code: e.rule ?? "invalid" }
}

/** A refusal as the pages read it. Any other failure, such as a lost connection, passes through. */
function refusal(error: unknown): unknown {
  if (!(error instanceof NavaProblem)) return error
  const { updated_by, updated_at, current_version, published_by, published_at } = error.changed ?? {}
  const person = (p: { id: string; display_name: string | null }) => ({ id: p.id, display_name: p.display_name ?? "" })
  return new WorkflowError(error.status, error.code, {
    ...(updated_by?.display_name ? { updated_by: person(updated_by) } : {}),
    ...(updated_at ? { updated_at } : {}),
    ...(current_version === undefined ? {} : { current_version }),
    ...(published_by?.display_name ? { published_by: person(published_by) } : {}),
    ...(published_at ? { published_at } : {}),
    ...(error.code === "workflow_definition_invalid" ? { problems: (error.fields ?? []).map(problemOf) } : {}),
    ...(error.code === "config_secret_in_content" && error.fields?.[0] ? { pointer: error.fields[0].pointer } : {}),
  })
}

type Obj = Record<string, unknown>
const obj = (v: unknown): Obj => (typeof v === "object" && v !== null && !Array.isArray(v) ? (v as Obj) : {})

export interface Words {
  yes: string
  no: string
  assignee: string
  requester: string
}

/**
 * The fields a step can set or test, from the record type's published schema and its categories. One that no form
 * can edit is still named, so a value the draft already holds is shown as what it is and kept.
 */
export function recordFields(type: { schema: unknown; fixed_columns: Record<string, string>; states: unknown; categories?: unknown }, teams: NonNullable<RecordField["options"]>, words: Words): Pick<RecordType, "fields" | "date_fields"> {
  const fields: RecordField[] = []
  const dates: NonNullable<RecordType["date_fields"]> = []
  const states = obj(type.states).states
  const add = (key: string, value: unknown, ofCategory: boolean) => {
    if (fields.some((f) => f.key === key)) return
    const p = obj(value)
    const column = type.fixed_columns[key]
    const person = column === "assignee_id" ? words.assignee : column === "requester_id" ? words.requester : undefined
    const label = typeof p.title === "string" && p.title !== "" ? p.title : (person ?? key)
    const as = (kind: RecordField["kind"]) => void fields.push({ key, label, kind })
    const choice = (options: NonNullable<RecordField["options"]>) => fields.push({ key, label, kind: "choice", options })
    if (p["x-nava-secret"] === true || p.writeOnly === true) as("hidden")
    else if (person !== undefined) as("person")
    else if (column === "state" && Array.isArray(states)) choice((states as string[]).map((s) => ({ value: s, label: s.replaceAll("_", " ") })))
    else if (column === "assignment_group_id") choice(teams)
    // A category's field depends on the record's category, so no form offers it.
    else if (ofCategory) as("value")
    else if (Array.isArray(p.enum)) choice((p.enum as Array<string | number>).map((v) => ({ value: v, label: String(v) })))
    else if (p.type === "boolean") choice([{ value: true, label: words.yes }, { value: false, label: words.no }])
    else if (p.type === "integer" || p.type === "number") as("number")
    else if (p.type === "string" && p.format !== "uuid") {
      // As the API's check (TICK-1903 PR 4): a format, a minimum length, a pattern or one fixed value refuses "".
      fields.push({ key, label, kind: "text", ...(p.format === undefined && !(Number(p.minLength) > 0) && p.pattern === undefined && p.const === undefined ? { clears: true } : {}) })
      if (p.format === "date" && p["x-nava-filterable"] === true) dates.push({ key, label })
    } else as("value")
  }
  for (const [key, value] of Object.entries(obj(obj(type.schema).properties))) add(key, value, false)
  for (const item of Object.values(obj(obj(type.categories).items))) for (const [key, value] of Object.entries(obj(obj(item).properties))) add(key, value, true)
  return { fields, ...(dates.length > 0 ? { date_fields: dates } : {}) }
}

/** `^[a-z][a-z0-9_]{1,40}$`, from the name. */
function keyFrom(name: string): string {
  const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^[^a-z]+|_+$/g, "").slice(0, 32)
  return slug.length < 2 ? "workflow" : slug
}

/**
 * The API allows a tenant 50 requests a second with a burst of 100 (TICK-1970, Build 9), and the record types are one
 * request each: they are read a few at a time, and a refused request is repeated alone.
 */
const TYPES_AT_ONCE = 5
const REPEATS = 3
/** How long the types the list has read are still good enough for the builder that opens from it. */
const JUST_READ_MS = 30_000

/** The types last read over one API client, for one builder to take. The list and the builder each make their own client. */
const justRead = new WeakMap<NavaClient, { at: number; words: string; types: RecordType[] }>()

function pause(seconds: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const stop = () => {
      clearTimeout(timer)
      reject(signal!.reason as Error)
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", stop)
      resolve()
    }, seconds * 1000)
    signal?.addEventListener("abort", stop, { once: true })
  })
}

/** One request, repeated after `Retry-After` while the answer is 429. Nothing is sent once `signal` is aborted. */
async function patient<T>(send: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  for (let repeats = 0; ; repeats++) {
    signal?.throwIfAborted()
    try {
      return await send()
    } catch (error) {
      if (!(error instanceof RateLimited) || repeats >= REPEATS) throw error
      await pause(error.retryAfter ?? 1, signal)
    }
  }
}

/** `work` over every item, in order, at most `limit` at a time. After one fails, no other is started. */
async function atMost<T, R>(limit: number, items: T[], work: (item: T) => Promise<R>): Promise<R[]> {
  const out: R[] = []
  let next = 0
  let failed = false
  const worker = async () => {
    while (!failed && next < items.length) {
      const i = next++
      try {
        out[i] = await work(items[i]!)
      } catch (error) {
        failed = true
        throw error
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker))
  return out
}

async function pages<T>(read: (cursor?: string) => Promise<{ items: T[]; next_cursor?: string | null }>): Promise<T[]> {
  const out: T[] = []
  let cursor: string | undefined
  do {
    const page = await read(cursor)
    out.push(...page.items)
    cursor = page.next_cursor ?? undefined
  } while (cursor)
  return out
}

export function createWorkflowClient(api: NavaClient, words: Words): WorkflowClient {
  /** A create that may or may not have reached the server. */
  let unanswered: { wanted: string; key: string; request: string; idempotencyKey: string } | undefined
  const definitionsPage = (cursor?: string) => api.workflows.list({ ...(cursor ? { cursor } : {}), limit: 100 })
  const definitions = () => pages<WorkflowDefinitionSummary>(definitionsPage)
  const refused = async <T,>(work: Promise<T>): Promise<T> => {
    try {
      return await work
    } catch (error) {
      throw refusal(error)
    }
  }

  async function draft(key: string, signal?: AbortSignal): Promise<{ draft: WorkflowDraft; etag: string | null }> {
    try {
      const { text, etag } = await patient(() => api.workflows.draft(key), signal)
      return { draft: draftFrom(key, text), etag }
    } catch (error) {
      if (!(error instanceof NavaProblem && error.status === 404)) throw error
    }
    // No draft: the live version is the start of one.
    const live = (await patient(() => api.workflows.versions(key, { limit: 1 }), signal)).items[0]!
    const { text } = await patient(() => api.workflows.version(key, live.version), signal)
    return { draft: draftFrom(key, text, live.version), etag: null }
  }

  return {
    async whoami({ signal } = {}) {
      const me = await patient(() => api.me.get(), signal)
      return { admin: me.group_paths.some((g) => g.path.replace(/^\/+/, "") === "admins"), time_zone: me.time_zone ?? me.tenant_time_zone ?? "UTC" }
    },
    list: ({ signal } = {}) =>
      refused(
        pages<WorkflowDefinitionSummary>((cursor) => patient(() => definitionsPage(cursor), signal)).then((rows) =>
          rows.map(
            (r): WorkflowSummary => ({
              key: r.key,
              name: r.name ?? r.key,
              trigger: r.trigger && r.entity ? { on: r.trigger.on, entity: r.entity, ...(r.trigger.field ? { field: r.trigger.field } : {}), ...(r.trigger.offset ? { offset: r.trigger.offset } : {}) } : null,
              enabled: r.enabled,
              has_draft: r.draft !== null,
              published: r.current_version > 0 ? { version: r.current_version, at: r.published_at! } : null,
              // The list does not count failed runs yet (S88).
              failed_runs: null,
            }),
          ),
        ),
      ),
    recordTypes: ({ signal, recent } = {}) =>
      refused(
        (async () => {
          const wording = JSON.stringify(words)
          const kept = recent ? justRead.get(api) : undefined
          if (kept) {
            justRead.delete(api)
            if (kept.words === wording && Date.now() - kept.at < JUST_READ_MS) return kept.types
          }
          const types = await pages((cursor) => patient(() => api.entityTypes.list({ ...(cursor ? { cursor } : {}), limit: 200 }), signal))
          // Only a tenant admin may list teams; an auditor edits nothing.
          const teams = await pages((cursor) => patient(() => api.groups.list(cursor ? { cursor } : {}), signal)).catch((error: unknown) => {
            if (error instanceof NavaProblem && error.status === 403) return []
            throw error
          })
          const options = teams.map((g) => ({ value: g.id, label: g.path.replace(/^\/+/, "") }))
          const out = await atMost(TYPES_AT_ONCE, types, async (t): Promise<RecordType> => ({ key: t.key, label: t.name, ...recordFields(await patient(() => api.entityTypes.get(t.key), signal), options, words) }))
          // The builder's own read is not kept: only one that another page can use.
          if (!recent) justRead.set(api, { at: Date.now(), words: wording, types: out })
          return out
        })(),
      ),
    stepTypes: ({ signal } = {}) => refused(patient(() => api.workflows.stepTypes() as Promise<unknown> as Promise<StepType[]>, signal)),
    draft: (key, { signal } = {}) => refused(draft(key, signal)),
    saveDraft: (key, content, etag) => refused(api.workflows.saveDraft(key, draftRequest(content), { etag }).then((r) => ({ etag: r.etag, saved_at: new Date().toISOString() }))),
    createDraft: ({ name, entity, on, field }) =>
      refused(
        (async () => {
          const wanted = JSON.stringify([name, entity, on, field ?? null])
          // After a lost answer the same request goes again, so it can't make a second draft.
          let attempt = unanswered?.wanted === wanted ? unanswered : undefined
          let used: Set<string> | undefined
          const slug = keyFrom(name)
          const body = writeBody({ format: FORMAT, trigger: { on, entity, ...(field ? { field, offset: "P0D" } : {}) }, start: "", steps: [] })
          for (let n = 1, tries = 0; ; ) {
            if (!attempt) {
              // A key in use must not be taken: a create on a published workflow without a draft would succeed.
              used ??= new Set((await definitions()).map((d) => d.key))
              const key = n === 1 ? slug : `${slug}_${n}`
              n++
              if (used.has(key)) continue
              attempt = { wanted, key, request: draftRequest({ name, base_version: 0, body, labels: {} }), idempotencyKey: globalThis.crypto.randomUUID() }
            }
            try {
              await api.workflows.saveDraft(attempt.key, attempt.request, { etag: null, idempotencyKey: attempt.idempotencyKey })
              unanswered = undefined
              return { key: attempt.key }
            } catch (error) {
              const answered = error instanceof NavaProblem && error.status < 500 && error.status !== 429 && !error.code.startsWith("idempotency_")
              unanswered = answered ? undefined : attempt
              // Someone else created this key meanwhile.
              if (!(error instanceof NavaProblem && error.status === 412) || ++tries > 3) throw error
              attempt = undefined
            }
          }
        })(),
      ),
    discardDraft: (key) => refused(api.workflows.draft(key).then(({ etag }) => api.workflows.discardDraft(key, { etag }))),
    checkDraft: (key) => refused(api.workflows.check(key) as Promise<unknown> as Promise<CheckResult>),
    publishDraft: (key, req) => refused(api.workflows.publishDraft(key, { etag: req.etag, idempotencyKey: req.idempotencyKey, includeAlreadyDue: req.include_already_due })),
    setEnabled: (key, enabled) => refused(api.workflows.setEnabled(key, enabled)),
  }
}
