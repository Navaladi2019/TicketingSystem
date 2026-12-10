import { createRootRoute, createRoute, createRouter, redirect, useParams, type AnyRoute, type RouterHistory } from "@tanstack/react-router"
import type * as React from "react"
import type { QueryClient } from "@tanstack/react-query"

import { signIn } from "~/auth/session"
import { canaryRoute } from "~/canary/route"
import { useAreas, useMe, type Area } from "~/hooks/useMe"
import { useT, type MessageId } from "~/i18n/i18n"
import { exitFrom, Shell, tenantLabel, type NavSections } from "~/shell/Shell"
import { ApiErrorState, ForbiddenState, NotFoundState, StatePanel } from "~/states/states"
import { InboxIcon } from "lucide-react"
import { MyRequests } from "~/portal/MyRequests"
import { RaiseForm, RaisePicker } from "~/portal/Raise"
import { RequestView } from "~/portal/RequestView"
import { NewTicket, type NewSearch } from "~/workspace/new/NewTicket"
import { parseQueueSearch, Queue, type QueueSearch } from "~/workspace/queue/Queue"
import { TicketStub } from "~/workspace/tickets/TicketStub"

const TITLES: Record<Area, MessageId> = { portal: "area.portal.title", workspace: "area.workspace.title", admin: "area.admin.title" }

/** The nav hides areas the caller lacks; opening one anyway is a 403 state. */
function AreaGate({ area, children }: { area: Area; children: React.ReactNode }) {
  const me = useMe()
  const { areas, isPending, error } = useAreas(me.data)
  if (!me.data || isPending) return null
  // Not knowing the role is not a 403.
  if (error) return <ApiErrorState error={error} onRetry={() => window.location.reload()} onSignIn={() => void signIn("/")} />
  if (!areas.includes(area)) return <ForbiddenState admin={area === "admin"} tenant={tenantLabel(me.data)} {...(exitFrom(areas, area) ? { exit: exitFrom(areas, area)! } : {})} />
  return <>{children}</>
}

/** An empty area (screens come later). */
function AreaPage({ area }: { area: Area }) {
  const t = useT()
  return (
    <AreaGate area={area}>
      <StatePanel testId={`area-${area}`} icon={<InboxIcon className="size-10" />} title={t(TITLES[area])} body={t("area.empty")} />
    </AreaGate>
  )
}

/** Extra routes and nav sections from a build-time module (the drafts build, S57); the release build passes none. */
export interface RouterExtras {
  navSections?: NavSections
  routes?: (root: AnyRoute) => AnyRoute[]
}

export function createAppRouter(_queryClient: QueryClient, history?: RouterHistory, navSectionsArg?: NavSections, extras: RouterExtras = {}) {
  // Build-time extras add to an area's own sections; they never replace them.
  const navSections: NavSections = { ...navSectionsArg }
  for (const [key, node] of Object.entries(extras.navSections ?? {}) as [keyof NavSections, React.ReactNode][]) {
    navSections[key] = navSections[key] ? (
      <>
        {navSections[key]}
        {node}
      </>
    ) : (
      node
    )
  }
  const root = createRootRoute({
    component: () => <Shell navSections={navSections} />,
    notFoundComponent: NotFoundState,
    errorComponent: ({ error, reset }) => <ApiErrorState error={error} onRetry={reset} onSignIn={() => void signIn("/")} />,
  })
  const index = createRoute({ getParentRoute: () => root, path: "/", beforeLoad: () => redirect({ to: "/portal" }) })
  const portal = createRoute({ getParentRoute: () => root, path: "/portal", component: MyRequests })
  const raise = createRoute({ getParentRoute: () => root, path: "/portal/raise", component: RaisePicker })
  const raiseType = createRoute({
    getParentRoute: () => root,
    path: "/portal/raise/$type",
    component: function RaiseType() {
      const { type } = useParams({ strict: false }) as { type: string }
      return <RaiseForm type={type} />
    },
  })
  const requestView = createRoute({
    getParentRoute: () => root,
    path: "/portal/requests/$type/$id",
    component: function Request() {
      const { type, id } = useParams({ strict: false }) as { type: string; id: string }
      return <RequestView key={id} type={type} id={id} />
    },
  })
  const workspace = createRoute({
    getParentRoute: () => root,
    path: "/workspace",
    validateSearch: (raw: Record<string, unknown>): QueueSearch => parseQueueSearch(raw),
    component: function WorkspaceQueue() {
      const search = workspace.useSearch()
      const navigate = workspace.useNavigate()
      return (
        <AreaGate area="workspace">
          <Queue search={search} onSearch={(next) => void navigate({ search: next })} />
        </AreaGate>
      )
    },
  })
  const workspaceNew = createRoute({
    getParentRoute: () => root,
    path: "/workspace/new",
    validateSearch: (raw: Record<string, unknown>): NewSearch => {
      const out: NewSearch = parseQueueSearch(raw)
      if (typeof raw.create === "string" && raw.create !== "") out.create = raw.create
      return out
    },
    component: function WorkspaceNew() {
      return (
        <AreaGate area="workspace">
          <NewTicket search={workspaceNew.useSearch()} />
        </AreaGate>
      )
    },
  })
  const workspaceTicket = createRoute({
    getParentRoute: () => root,
    path: "/workspace/tickets/$type/$id",
    component: function WorkspaceTicket() {
      const { type, id } = useParams({ strict: false }) as { type: string; id: string }
      return (
        <AreaGate area="workspace">
          <TicketStub key={id} type={type} id={id} />
        </AreaGate>
      )
    },
  })
  const admin = createRoute({ getParentRoute: () => root, path: "/admin", component: () => <AreaPage area="admin" /> })
  const children = [index, portal, raise, raiseType, requestView, workspace, workspaceNew, workspaceTicket, admin]
  // The e2e canary build only (ADR-013 D5): every other build compiles this to `if (false)` and drops the route.
  if (__NAVA_CANARY__) (children as unknown[]).push(canaryRoute(root))
  if (extras.routes) children.push(...(extras.routes(root) as never[]))
  return createRouter({ routeTree: root.addChildren(children), ...(history ? { history } : {}) })
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>
  }
}
