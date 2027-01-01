import * as React from "react"
import { useBlocker, useNavigate, useParams, useSearch } from "@tanstack/react-router"

import { useApi } from "~/api/context"
import { areasFor, useAreas, useMe } from "~/hooks/useMe"
import { useT } from "~/i18n/i18n"
import { tenantLabel } from "~/shell/Shell"
import { ForbiddenState } from "~/states/states"
import { createWorkflowClient } from "./api"
import { createBoardClient } from "./board"
import { BoardPage, type BoardSelection } from "./BoardPage"
import { BuilderPage } from "./BuilderPage"
import type { WorkflowClient } from "./client"
import { useNarrow } from "./parts"
import { WorkflowsPage } from "./WorkflowsPage"

/** The version just published, for the list to say once. */
let published: number | undefined

/** For tests: another client than the API's. */
export const WorkflowClientContext = React.createContext<WorkflowClient | undefined>(undefined)

function useWorkflows() {
  const given = React.useContext(WorkflowClientContext)
  const api = useApi()
  const t = useT()
  const yes = t("admin.wf.form.yes")
  const no = t("admin.wf.form.no")
  const assignee = t("admin.wf.person.assignee")
  const requester = t("admin.wf.person.requester")
  return React.useMemo(() => given ?? createWorkflowClient(api, { yes, no, assignee, requester }), [given, api, yes, no, assignee, requester])
}

export function WorkflowsRoute() {
  const navigate = useNavigate()
  const client = useWorkflows()
  const me = useMe()
  const [version] = React.useState(() => published)
  published = undefined
  return (
    <WorkflowsPage
      client={client}
      published={version}
      onOpen={(key) => void navigate({ to: "/admin/workflows/$key" as never, params: { key } as never })}
      onRuns={(key) => void navigate({ to: "/admin/workflows/$key/board" as never, params: { key } as never })}
      denied={me.data ? <ForbiddenState admin tenant={tenantLabel(me.data)} /> : null}
    />
  )
}

export function WorkflowBoardRoute() {
  const { key } = useParams({ strict: false }) as { key: string }
  const search = useSearch({ strict: false }) as { runs?: unknown; version?: unknown }
  const navigate = useNavigate()
  const api = useApi()
  const client = React.useMemo(() => createBoardClient(api), [api])
  const me = useMe()
  const narrow = useNarrow()
  const areas = useAreas(me.data)
  const runs = typeof search.runs === "string" ? search.runs : undefined
  const version = typeof search.version === "number" && Number.isInteger(search.version) && search.version > 0 ? search.version : undefined
  const selection = React.useMemo(() => ({ runs, version }), [runs, version])
  // The choice is in the address, so a link opens the same list.
  const select = React.useCallback((next: BoardSelection) => void navigate({ to: ".", search: next as never, replace: true }), [navigate])
  return (
    <BoardPage
      key={key}
      workflowKey={key}
      client={client}
      selection={selection}
      onSelect={select}
      builder={!narrow && me.data !== undefined && areasFor(me.data, false).includes("admin")}
      workspace={!areas.isPending && !areas.error && areas.areas.includes("workspace")}
      denied={me.data ? <ForbiddenState admin tenant={tenantLabel(me.data)} /> : null}
    />
  )
}

export function WorkflowBuilderRoute() {
  const navigate = useNavigate()
  const client = useWorkflows()
  const { key } = useParams({ strict: false }) as { key: string }
  const list = () => void navigate({ to: "/admin/workflows" as never })
  const unsaved = React.useRef(false)
  // Every link in the console, and the browser's Back button. Reload and close keep the browser's own warning.
  const blocker = useBlocker({ shouldBlockFn: () => unsaved.current, enableBeforeUnload: false, withResolver: true })
  const { status, proceed, reset } = blocker
  const leaving = React.useMemo(() => (status === "blocked" ? { stay: () => reset?.(), leave: () => proceed?.() } : undefined), [status, proceed, reset])
  const onUnsaved = React.useCallback((now: boolean) => void (unsaved.current = now), [])
  return (
    <BuilderPage
      key={key}
      workflowKey={key}
      client={client}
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
