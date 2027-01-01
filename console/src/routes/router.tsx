import { createRootRoute, createRoute, createRouter, Link, redirect, useParams, type AnyRoute, type RouterHistory } from "@tanstack/react-router"
import type * as React from "react"
import type { QueryClient } from "@tanstack/react-query"

import { signIn } from "~/auth/session"
import { isAuditor, useAreas, useMe, type Area } from "~/hooks/useMe"
import { useT } from "~/i18n/i18n"
import { exitFrom, Shell, tenantLabel, type NavSections } from "~/shell/Shell"
import { ApiErrorState, AuditorForbiddenState, ForbiddenState, NotFoundState } from "~/states/states"
import { MyRequests } from "~/portal/MyRequests"
import { RaiseForm, RaisePicker } from "~/portal/Raise"
import { RequestView } from "~/portal/RequestView"
import { NewTicket, type NewSearch } from "~/workspace/new/NewTicket"
import { parseQueueSearch, Queue, type QueueSearch } from "~/workspace/queue/Queue"
import { Ticket } from "~/workspace/ticket/Ticket"
import { Access } from "~/admin/Access"
import { ChangeRequestDetail } from "~/admin/ChangeRequestDetail"
import { ChangeRequests } from "~/admin/ChangeRequests"
import { TwoPerson } from "~/admin/TwoPerson"
import { ThemeSettings } from "~/admin/Theme"
import { AuditLog } from "~/admin/AuditLog"
import { EditType } from "~/admin/EditType"
import { NewType } from "~/admin/NewType"
import { TypesList } from "~/admin/TypesList"
import { TypeView } from "~/admin/TypeView"
import { WorkflowBoardRoute, WorkflowBuilderRoute, WorkflowsRoute } from "~/admin/workflows/route"
import { RunRoute } from "~/runs/route"
import { SidebarGroup, SidebarGroupLabel, SidebarMenu, SidebarMenuButton, SidebarMenuItem } from "@nava/ui"
import { GitPullRequestIcon, PaletteIcon, ScrollTextIcon, ShapesIcon, ToggleRightIcon, WorkflowIcon } from "lucide-react"
import { openCount, usePendingRequests } from "~/admin/requests"

/** The nav hides areas the caller lacks; opening one anyway is a 403 state. */
function AreaGate({ area, auditors = false, children }: { area: Area; auditors?: boolean; children: React.ReactNode }) {
  const me = useMe()
  const { areas, isPending, error } = useAreas(me.data)
  if (!me.data || isPending) return null
  // Not knowing the role is not a 403.
  if (error) return <ApiErrorState error={error} onRetry={() => window.location.reload()} onSignIn={() => void signIn("/")} />
  const auditor = isAuditor(me.data)
  if (area === "admin" && auditor) return auditors ? <>{children}</> : <AuditorForbiddenState />
  if (!areas.includes(area)) return <ForbiddenState admin={area === "admin"} tenant={tenantLabel(me.data)} {...(exitFrom(areas, area) ? { exit: exitFrom(areas, area)! } : {})} />
  return <>{children}</>
}

/** The admin area's sidebar section. */
function AdminNav() {
  const t = useT()
  const me = useMe()
  const { areas } = useAreas(me.data)
  const isAdmin = areas.includes("admin")
  const auditor = me.data ? isAuditor(me.data) : false
  // The requests waiting for a second admin, across every page of the list (it holds 50 a page).
  const pending = usePendingRequests(isAdmin)
  const n = pending.data ? openCount(pending.data.items) : 0
  // An auditor's two pages, and nothing that asks the API for more (specs-auditor.md, section 2).
  if (auditor)
    return (
      <SidebarGroup>
        <SidebarGroupLabel>{t("admin.nav.label")}</SidebarGroupLabel>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton className="h-11" render={<Link to="/admin/workflows" />}>
              <WorkflowIcon />
              <span>{t("admin.nav.workflows")}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
          <SidebarMenuItem>
            <SidebarMenuButton className="h-11" render={<Link to="/admin/audit" />}>
              <ScrollTextIcon />
              <span>{t("admin.nav.audit")}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroup>
    )
  if (!isAdmin) return null
  return (
    <>
    <SidebarGroup>
      <SidebarGroupLabel>{t("admin.nav.label")}</SidebarGroupLabel>
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/admin" />}>
            <ShapesIcon />
            <span>{t("admin.nav.types")}</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/admin/workflows" />}>
            <WorkflowIcon />
            <span>{t("admin.nav.workflows")}</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/admin/audit" />}>
            <ScrollTextIcon />
            <span>{t("admin.nav.audit")}</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/admin/access-change-requests" />}>
            <GitPullRequestIcon />
            <span>{t("approval.nav.requests")}</span>
            {n > 0 ? (
              <span className="ml-auto rounded-full border px-2 text-xs group-data-[collapsible=icon]:hidden" data-testid="pending-count">
                <span aria-hidden="true">{pending.data?.more ? `${n}+` : n}</span>
                <span className="sr-only">{pending.data?.more ? t("approval.nav.pendingMore", { n }) : t("approval.nav.pending", { n })}</span>
              </span>
            ) : null}
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarGroup>
    <SidebarGroup>
      <SidebarGroupLabel>{t("admin.nav.embedding")}</SidebarGroupLabel>
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/admin/settings/two-person" />}>
            <ToggleRightIcon />
            <span>{t("approval.nav.setting")}</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/admin/theme" />}>
            <PaletteIcon />
            <span>{t("admin.theme.title")}</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarGroup>
    </>
  )
}

/** Extra routes and nav sections from a build-time module (the drafts build, S57); the release build passes none. */
export interface RouterExtras {
  navSections?: NavSections
  routes?: (root: AnyRoute) => AnyRoute[]
}

export function createAppRouter(_queryClient: QueryClient, history?: RouterHistory, navSectionsArg?: NavSections, extras: RouterExtras = {}) {
  // Build-time extras add to an area's own sections; they never replace them.
  const navSections: NavSections = { admin: <AdminNav />, ...navSectionsArg }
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
    notFoundComponent: () => <NotFoundState />,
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
          <Ticket key={id} type={type} id={id} />
        </AreaGate>
      )
    },
  })
  const admin = createRoute({ getParentRoute: () => root, path: "/admin", component: () => <AreaGate area="admin"><TypesList /></AreaGate> })
  const adminNew = createRoute({ getParentRoute: () => root, path: "/admin/types/new", component: () => <AreaGate area="admin"><NewType /></AreaGate> })
  const typeKeyOf = () => (useParams({ strict: false }) as { key: string }).key
  const adminType = createRoute({
    getParentRoute: () => root,
    path: "/admin/types/$key",
    component: function AdminType() {
      const key = typeKeyOf()
      return <AreaGate area="admin"><TypeView key={key} typeKey={key} /></AreaGate>
    },
  })
  const adminEdit = createRoute({
    getParentRoute: () => root,
    path: "/admin/types/$key/edit",
    component: function AdminEdit() {
      const key = typeKeyOf()
      return <AreaGate area="admin"><EditType key={key} typeKey={key} /></AreaGate>
    },
  })
  const adminAccess = createRoute({
    getParentRoute: () => root,
    path: "/admin/types/$key/access",
    component: function AdminAccess() {
      const key = typeKeyOf()
      return <AreaGate area="admin"><Access key={key} typeKey={key} /></AreaGate>
    },
  })
  // No AreaGate: an auditor, who is no admin, reads the list too. The API decides.
  const adminWorkflows = createRoute({ getParentRoute: () => root, path: "/admin/workflows", component: WorkflowsRoute })
  const adminWorkflow = createRoute({ getParentRoute: () => root, path: "/admin/workflows/$key", component: () => <AreaGate area="admin"><WorkflowBuilderRoute /></AreaGate> })
  // Auditors read the board: no AreaGate, and the API decides.
  const adminBoard = createRoute({ getParentRoute: () => root, path: "/admin/workflows/$key/board", component: WorkflowBoardRoute })
  // No AreaGate either: auditors open a run, and the API's 404 is Not found for everyone else.
  const adminRun = createRoute({ getParentRoute: () => root, path: "/admin/workflow-runs/$id", component: RunRoute })
  const adminRequests = createRoute({ getParentRoute: () => root, path: "/admin/access-change-requests", component: () => <AreaGate area="admin"><ChangeRequests /></AreaGate> })
  const adminRequest = createRoute({
    getParentRoute: () => root,
    path: "/admin/access-change-requests/$id",
    component: function AdminRequest() {
      const { id } = useParams({ strict: false }) as { id: string }
      return <AreaGate area="admin"><ChangeRequestDetail key={id} id={id} /></AreaGate>
    },
  })
  const adminTwoPerson = createRoute({ getParentRoute: () => root, path: "/admin/settings/two-person", component: () => <AreaGate area="admin"><TwoPerson /></AreaGate> })
  const adminAudit = createRoute({ getParentRoute: () => root, path: "/admin/audit", component: () => <AreaGate area="admin" auditors><AuditLog /></AreaGate> })
  const adminTheme = createRoute({ getParentRoute: () => root, path: "/admin/theme", component: () => <AreaGate area="admin"><ThemeSettings /></AreaGate> })
  const children = [index, portal, raise, raiseType, requestView, workspace, workspaceNew, workspaceTicket, admin, adminNew, adminType, adminEdit, adminAccess, adminWorkflows, adminWorkflow, adminBoard, adminRun, adminRequests, adminRequest, adminTwoPerson, adminAudit, adminTheme]
  if (extras.routes) children.push(...(extras.routes(root) as never[]))
  return createRouter({ routeTree: root.addChildren(children), ...(history ? { history } : {}) })
}

declare module "@tanstack/react-router" {
  interface Register {
    router: ReturnType<typeof createAppRouter>
  }
}
