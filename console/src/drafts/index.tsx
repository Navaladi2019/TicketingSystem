// The drafts module (S57, TICK-1443). src/main.tsx loads it only through
// `if (import.meta.env.VITE_NAVA_DRAFTS) await import("./drafts")`, so a release build never contains it.
import { Link } from "@tanstack/react-router"
import { createRoute, type AnyRoute } from "@tanstack/react-router"

import type { Area } from "~/hooks/useMe"
import type { RouterExtras } from "~/routes/router"
import { useDraftT } from "./i18n"
import { CatalogDraftRoute } from "./catalog/route"
import { AccessDraftRoute } from "./access/route"
import { LayoutDraftRoute } from "./layout/route"
import { QueueDraftRoute } from "./queue/route"
import { RunDraftRoute, RunsSampleDraftRoute } from "./runs/route"
import { SuggestionDraftRoute } from "./suggestion/route"
import { WorkflowBuilderDraftRoute, WorkflowsDraftRoute } from "./workflows/route"

function DraftsNav() {
  const t = useDraftT()
  return (
    <div className="p-2">
      <p className="px-2 pb-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t("drafts.nav.label")}</p>
      <ul>
        <li>
          <Link to={"/drafts/queue" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.nav.queue")}
          </Link>
        </li>
        <li>
          <Link to={"/drafts/suggestion" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.nav.suggestion")}
          </Link>
        </li>
        <li>
          <Link to={"/drafts/catalog" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.nav.catalog")}
          </Link>
        </li>
        <li>
          <Link to={"/drafts/access" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.nav.access")}
          </Link>
        </li>
        <li>
          <Link to={"/drafts/layout" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.nav.layout")}
          </Link>
        </li>
        <li>
          <Link to={"/drafts/workflows" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.nav.workflows")}
          </Link>
        </li>
        <li>
          <Link to={"/drafts/runs" as never} className="block rounded-md px-2 py-1.5 text-sm hover:bg-accent [&.active]:font-semibold" activeProps={{ "aria-current": "page" }}>
            {t("drafts.runs.nav")}
          </Link>
        </li>
      </ul>
    </div>
  )
}

const AREAS: Array<Area | "drafts"> = ["portal", "workspace", "admin", "drafts"]

export const draftExtras: RouterExtras = {
  // The Drafts section sits in every area's side nav, and in its own.
  navSections: Object.fromEntries(AREAS.map((a) => [a, <DraftsNav key={a} />])),
  routes: (root: AnyRoute) => [
    createRoute({ getParentRoute: () => root, path: "/drafts/queue", component: QueueDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/suggestion", component: SuggestionDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/catalog", component: CatalogDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/access", component: AccessDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/layout", component: LayoutDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/workflows", component: WorkflowsDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/workflows/$key", component: WorkflowBuilderDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/runs", component: RunsSampleDraftRoute }),
    createRoute({ getParentRoute: () => root, path: "/drafts/runs/$id", component: RunDraftRoute }),
  ],
}
