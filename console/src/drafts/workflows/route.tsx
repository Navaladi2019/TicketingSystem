import { useCallback, useMemo, useRef, useState } from "react"
import { useBlocker, useNavigate, useParams } from "@tanstack/react-router"

import { BuilderPage } from "./BuilderPage"
import { createMockWorkflowClient } from "./mock"
import { WorkflowsPage } from "./WorkflowsPage"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
let client: ReturnType<typeof createMockWorkflowClient> | undefined
// One client for both pages, so a draft edited in the builder is the one the list shows. Exported for the tests.
export const workflows = () => (client ??= createMockWorkflowClient({ delayMs: 150 }))
/** The version just published, for the list to say once. */
let published: number | undefined

export function WorkflowsDraftRoute() {
  const navigate = useNavigate()
  const [version] = useState(() => published)
  published = undefined
  return <WorkflowsPage client={workflows()} published={version} onOpen={(key) => void navigate({ to: `/drafts/workflows/${encodeURIComponent(key)}` as never })} />
}

export function WorkflowBuilderDraftRoute() {
  const navigate = useNavigate()
  const { key } = useParams({ strict: false }) as { key: string }
  const list = () => void navigate({ to: "/drafts/workflows" as never })
  const unsaved = useRef(false)
  // Every link in the console, and the browser's Back button. Reload and close keep the browser's own warning.
  const blocker = useBlocker({ shouldBlockFn: () => unsaved.current, enableBeforeUnload: false, withResolver: true })
  const { status, proceed, reset } = blocker
  const leaving = useMemo(() => (status === "blocked" ? { stay: () => reset?.(), leave: () => proceed?.() } : undefined), [status, proceed, reset])
  const onUnsaved = useCallback((now: boolean) => void (unsaved.current = now), [])
  return (
    <BuilderPage
      key={key}
      workflowKey={key}
      client={workflows()}
      onBack={list}
      onUnsaved={onUnsaved}
      leaving={leaving}
      onPublished={(version) => {
        published = version
        list()
      }}
    />
  )
}
