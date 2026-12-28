// Saving the draft by itself (specs, "Saving"): once typing pauses, one save after another with If-Match, a few
// retries, and nothing more after a 412, so another administrator's draft is never overwritten.
import * as React from "react"

import { WorkflowError, type WorkflowClient, type WorkflowDraft } from "./client"
import { writeBody, type WorkflowBody } from "./model"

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
  | { state: "none" | "saving" | "retrying" | "failed" }
  | { state: "saved"; at: string }
  | { state: "conflict"; by?: string; at?: string }

export function useDraftSaving(client: WorkflowClient, key: string, draft: Draft | undefined, timing: SaveTiming = TIMING) {
  const [status, setStatus] = React.useState<SaveState>({ state: "none" })
  const ref = React.useRef<{
    latest?: Draft | undefined
    saved?: Draft | null | undefined
    etag: string | null
    conflict: boolean
    running: Promise<boolean> | null
    timer?: ReturnType<typeof setTimeout> | undefined
    wake?: (() => void) | undefined
    shown: SaveState
  }>({ etag: null, conflict: false, running: null, shown: { state: "none" } })
  const settings = React.useRef(timing)

  const api = React.useMemo(() => {
    const s = ref.current
    const show = (next: SaveState) => setStatus((s.shown = next))
    const conflict = (error: WorkflowError) => {
      s.conflict = true
      const { updated_by: by, updated_at: at } = error.detail
      show({ state: "conflict", ...(by ? { by: by.display_name } : {}), ...(at ? { at } : {}) })
    }
    const run = async () => {
      let failures = 0
      let at: string | undefined
      while (s.latest && s.latest !== s.saved) {
        if (s.conflict) return false
        const next = s.latest
        show({ state: failures ? "retrying" : "saving" })
        try {
          const answer = await client.saveDraft(key, { ...next, body: writeBody(next.body) }, s.etag)
          s.etag = answer.etag
          s.saved = next
          at = answer.saved_at
          failures = 0
        } catch (error) {
          if (error instanceof WorkflowError && error.status === 412) {
            conflict(error)
            return false
          }
          const wait = settings.current.retries[failures++]
          if (wait === undefined) {
            show({ state: "failed" })
            return false
          }
          show({ state: "retrying" })
          await new Promise<void>((resolve) => {
            s.wake = resolve
            setTimeout(resolve, wait)
          })
        }
      }
      if (at) show({ state: "saved", at })
      return !s.conflict
    }
    const save = () => (s.running ??= run().finally(() => (s.running = null)))
    return {
      conflict,
      etag: () => s.etag,
      /** Takes a draft as read from the server: it needs no save. */
      reset(loaded: Draft, etag: string | null) {
        clearTimeout(s.timer)
        Object.assign(s, { latest: loaded, saved: loaded, etag, conflict: false })
        show({ state: "none" })
      },
      /** Saves now. `create` also writes a draft that was never saved. False when the server does not hold it. */
      async flush(create = false): Promise<boolean> {
        clearTimeout(s.timer)
        s.timer = undefined
        s.wake?.()
        if (create && s.etag === null) s.saved = null
        await s.running
        return save()
      },
      changed(next: Draft) {
        if (s.latest === next) return
        s.latest = next
        if (s.conflict) return
        clearTimeout(s.timer)
        s.timer = undefined
        // Undo back to what the server holds: nothing to send.
        if (next === s.saved && !s.running) return show({ state: "none" })
        if (s.shown.state !== "retrying") show({ state: "saving" })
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

  // Leaving the builder inside the console sends what still waits for the pause.
  React.useEffect(
    () => () => {
      if (ref.current.timer) void api.flush()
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
