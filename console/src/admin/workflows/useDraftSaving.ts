// Saving the draft by itself (specs, "Saving"): once typing pauses, one save after another with If-Match, a few
// retries, and nothing more after a 412, so another administrator's draft is never overwritten, or after a 404,
// when there is no draft to save to. A save whose answer was lost may have been stored: a 412 that follows one is a
// conflict only if the server's draft is not what was sent.
import * as React from "react"

import { WorkflowError, type WorkflowClient, type WorkflowDraft } from "./client"
import { readBody, writeBody, type WorkflowBody } from "./model"

/** The draft as the builder edits it: the client's body text, read. */
export type Draft = Omit<WorkflowDraft, "body"> & { body: WorkflowBody }

export interface SaveTiming {
  /** How long typing must pause before a save, in milliseconds. */
  pause: number
  /** The waits before each retry. */
  retries: number[]
}
const TIMING: SaveTiming = { pause: 1000, retries: [1000, 3000, 8000] }

export type SaveState =
  | { state: "none" | "saving" | "retrying" | "failed" | "gone" }
  | { state: "saved"; at: string }
  | { state: "conflict"; by?: string; at?: string }
  /** The server will not take this draft as it is: sending it again would not help. */
  | { state: "refused"; code: Refusal }

export const REFUSALS = ["too_many_drafts", "draft_too_large"] as const
export type Refusal = (typeof REFUSALS)[number]
const refusalOf = (error: unknown): Refusal | undefined => (isStatus(error, 422) ? REFUSALS.find((code) => code === error.code) : undefined)

/** "Not saved" stays on screen until a save gets through. */
const sticks = (s: SaveState) => s.state === "failed" || s.state === "refused"

/** The same JSON value, whatever order an object's names are in: the server may return them in another one. */
function equal(a: unknown, b: unknown): boolean {
  if (a === b) return true
  if (!a || !b || typeof a !== "object" || typeof b !== "object" || Array.isArray(a) !== Array.isArray(b)) return false
  const names = Object.keys(a)
  return names.length === Object.keys(b).length && names.every((n) => Object.hasOwn(b, n) && equal((a as Record<string, unknown>)[n], (b as Record<string, unknown>)[n]))
}

const sameDraft = (held: WorkflowDraft, sent: WorkflowDraft) =>
  writeBody(readBody(held.body)) === sent.body &&
  equal(
    [held.name, held.labels, held.result_labels ?? {}, held.layout, held.base_version],
    [sent.name, sent.labels, sent.result_labels ?? {}, sent.layout, sent.base_version],
  )

const isStatus = (error: unknown, status: number): error is WorkflowError => error instanceof WorkflowError && error.status === status

/** `onSaved` runs each time the server is known to hold a change of this page. */
export function useDraftSaving(client: WorkflowClient, key: string, draft: Draft | undefined, timing: SaveTiming = TIMING, onSaved?: () => void) {
  const [status, setStatus] = React.useState<SaveState>({ state: "none" })
  const ref = React.useRef<{
    latest?: Draft | undefined
    saved?: Draft | null | undefined
    etag: string | null
    /** A 412 or a 404: nothing more is sent. */
    stopped: boolean
    /** The saves since the last answer that got none, any of which the server may have stored. */
    unanswered: Array<{ draft: Draft; sent: WorkflowDraft }>
    /** "Keep as a new draft" is on its way. */
    keeping?: boolean
    /** Calls of flush under way: they don't wait for the pause. */
    flushing: number
    running: Promise<boolean> | null
    timer?: ReturnType<typeof setTimeout> | undefined
    wake?: (() => void) | undefined
    shown: SaveState
  }>({ etag: null, stopped: false, unanswered: [], flushing: 0, running: null, shown: { state: "none" } })
  const settings = React.useRef(timing)
  const stored = React.useRef(onSaved)
  stored.current = onSaved

  const api = React.useMemo(() => {
    const s = ref.current
    const show = (next: SaveState) => setStatus((s.shown = next))
    const stop = (next: SaveState) => {
      s.stopped = true
      clearTimeout(s.timer)
      s.timer = undefined
      show(next)
    }
    const conflict = (error: WorkflowError) => {
      const { updated_by: by, updated_at: at } = error.detail
      stop({ state: "conflict", ...(by ? { by: by.display_name } : {}), ...(at ? { at } : {}) })
    }
    const gone = () => stop({ state: "gone" })
    const run = async () => {
      let failures = 0
      let at: string | undefined
      const took = (held: Draft, etag: string, savedAt: string) => {
        Object.assign(s, { saved: held, etag, unanswered: [] })
        at = savedAt
        failures = 0
        stored.current?.()
      }
      /** After a 412 that follows an unanswered save: was it that save which changed the draft? */
      const resolve = async (refusal: WorkflowError) => {
        const held = await client.draft(key)
        const match = held.etag === null ? undefined : s.unanswered.find((x) => sameDraft(held.draft, x.sent))
        if (match) took(match.draft, held.etag!, new Date().toISOString())
        else conflict(refusal)
      }
      while (s.latest && s.latest !== s.saved) {
        if (s.stopped) return false
        const next = s.latest
        const sent: WorkflowDraft = { ...next, body: writeBody(next.body) }
        // Once the retries have run out, "not saved" stays until a save gets through.
        if (failures || !sticks(s.shown)) show({ state: failures ? "retrying" : "saving" })
        try {
          try {
            const answer = await client.saveDraft(key, sent, s.etag)
            took(next, answer.etag, answer.saved_at)
          } catch (error) {
            if (!isStatus(error, 412) || s.unanswered.length === 0) throw error
            await resolve(error)
          }
        } catch (error) {
          if (isStatus(error, 412)) conflict(error)
          else if (isStatus(error, 404)) gone()
          if (s.stopped) return false
          const refused = refusalOf(error)
          if (refused) {
            // An answer, not a lost one. The next change is sent as usual: it may be small enough.
            show({ state: "refused", code: refused })
            return false
          }
          s.unanswered.push({ draft: next, sent })
          // The server may hold it, so even an undo back to the last answered save has to be sent.
          s.saved = null
          const wait = settings.current.retries[failures++]
          if (wait === undefined) {
            show({ state: "failed" })
            return false
          }
          show({ state: "retrying" })
          await new Promise<void>((done) => {
            s.wake = done
            setTimeout(done, wait)
          })
          continue
        }
        // What was typed meanwhile waits for its pause, as any change does.
        if (s.timer && !s.flushing && s.latest !== s.saved) return false
      }
      if (at && !s.stopped) show({ state: "saved", at })
      return !s.stopped
    }
    const save = () => (s.running ??= run().finally(() => (s.running = null)))
    /** Saves now. `create` also writes a draft that was never saved. False when the server does not hold it. */
    const flush = async (create = false): Promise<boolean> => {
      s.flushing++
      try {
        clearTimeout(s.timer)
        s.timer = undefined
        s.wake?.()
        if (create && s.etag === null) s.saved = null
        await s.running
        return await save()
      } finally {
        s.flushing--
      }
    }
    return {
      conflict,
      gone,
      flush,
      etag: () => s.etag,
      /** Takes a draft as read from the server: it needs no save. */
      reset(loaded: Draft, etag: string | null) {
        clearTimeout(s.timer)
        Object.assign(s, { latest: loaded, saved: loaded, etag, stopped: false, unanswered: [], timer: undefined })
        show({ state: "none" })
      },
      /** After a 404: what is on screen becomes a new draft, unless someone has started one (412). */
      keepAsNew() {
        Object.assign(s, { etag: null, saved: null, stopped: false, unanswered: [] })
        s.keeping = true
        return flush().finally(() => (s.keeping = false))
      },
      changed(next: Draft) {
        if (s.latest === next) return
        s.latest = next
        if (s.stopped) return
        clearTimeout(s.timer)
        s.timer = undefined
        // Undo back to what the server holds: nothing to send.
        if (next === s.saved && !s.running) return show({ state: "none" })
        if (s.shown.state !== "retrying" && !sticks(s.shown)) show({ state: "saving" })
        s.timer = setTimeout(() => {
          s.timer = undefined
          void save()
        }, settings.current.pause)
      },
    }
  }, [client, key])

  React.useEffect(() => {
    if (draft) api.changed(draft)
  }, [draft, api])

  // Leaving the builder inside the console sends what still waits for the pause. After a failed save, and while "Keep
  // as a new draft" is on its way, the person was told the change is lost if they leave, so nothing more is sent.
  React.useEffect(
    () => () => {
      const s = ref.current
      if (s.keeping || s.shown.state === "retrying" || sticks(s.shown)) {
        s.stopped = true
        clearTimeout(s.timer)
        s.wake?.()
      } else if (s.timer) void api.flush()
    },
    [api],
  )

  const unsaved = status.state !== "none" && status.state !== "saved"
  React.useEffect(() => {
    if (!unsaved) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [unsaved])

  return { status, ...api }
}
