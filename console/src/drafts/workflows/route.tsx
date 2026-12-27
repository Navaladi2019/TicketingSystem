import { useNavigate, useParams } from "@tanstack/react-router"

import { BuilderPage } from "./BuilderPage"
import { createMockWorkflowClient } from "./mock"
import { WorkflowsPage } from "./WorkflowsPage"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
let client: ReturnType<typeof createMockWorkflowClient> | undefined
// One client for both pages, so a draft edited in the builder is the one the list shows.
const workflows = () => (client ??= createMockWorkflowClient({ delayMs: 150 }))

export function WorkflowsDraftRoute() {
  const navigate = useNavigate()
  return <WorkflowsPage client={workflows()} onOpen={(key) => void navigate({ to: `/drafts/workflows/${encodeURIComponent(key)}` as never })} />
}

export function WorkflowBuilderDraftRoute() {
  const navigate = useNavigate()
  const { key } = useParams({ strict: false }) as { key: string }
  return <BuilderPage key={key} workflowKey={key} client={workflows()} onBack={() => void navigate({ to: "/drafts/workflows" as never })} />
}
