import { createRootRoute, createRoute, createRouter, redirect, type AnyRoute, type RouterHistory } from "@tanstack/react-router"
import type * as React from "react"
import type { QueryClient } from "@tanstack/react-query"

import { signIn } from "~/auth/session"
import { canaryRoute } from "~/canary/route"
import { areasFor, useMe, type Area } from "~/hooks/useMe"
import { useT, type MessageId } from "~/i18n/i18n"
import { exitFrom, Shell, tenantLabel, type NavSections } from "~/shell/Shell"
import { ApiErrorState, ForbiddenState, NotFoundState, StatePanel } from "~/states/states"
import { InboxIcon } from "lucide-react"

const TITLES: Record<Area, MessageId> = { portal: "area.portal.title", workspace: "area.workspace.title", admin: "area.admin.title" }

/** An empty area (screens come later). The nav hides areas the caller lacks; opening one anyway is a 403 state. */
function AreaPage({ area }: { area: Area }) {
  const t = useT()
  const me = useMe()
  if (!me.data) return null
  const areas = areasFor(me.data)
  if (!areas.includes(area)) return <ForbiddenState admin={area === "admin"} tenant={tenantLabel(me.data)} {...(exitFrom(areas, area) ? { exit: exitFrom(areas, area)! } : {})} />
  return (
    <StatePanel testId={`area-${area}`} icon={<InboxIcon className="size-10" />} title={t(TITLES[area])} body={t("area.empty")} />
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
  const portal = createRoute({ getParentRoute: () => root, path: "/portal", component: () => <AreaPage area="portal" /> })
  const workspace = createRoute({ getParentRoute: () => root, path: "/workspace", component: () => <AreaPage area="workspace" /> })
  const admin = createRoute({ getParentRoute: () => root, path: "/admin", component: () => <AreaPage area="admin" /> })
  const children = [index, portal, workspace, admin]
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
