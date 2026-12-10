import "~/styles.css"
import * as React from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { UiLabelsProvider } from "@nava/ui"
import type { components, NavaClient } from "@nava/sdk"
import axe from "axe-core"
import { render } from "vitest-browser-react"

import { ApiProvider } from "~/api/context"
import { I18nProvider, createTranslator, uiLabels } from "~/i18n/i18n"
import { createAppRouter, type RouterExtras } from "~/routes/router"

type Me = components["schemas"]["Me"]

export const ME: Me = {
  user_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff",
  tenant_id: "7d1e8c40-1111-2222-3333-444455556666",
  groups: [],
  display_name: "Ada Lovelace",
  idp_alias: "acme",
  group_paths: [{ id: "g1", path: "service-desk" }],
  tenant_display_name: "Acme Corp",
  tenant_time_zone: "Europe/Berlin",
  time_zone: null,
}

/** An SDK stand-in typed from the generated schema: every method exists, calls are recorded. */
export function fakeApi(over: { me?: Partial<Me> | Error; timeZone?: string | Error; myTimeZone?: string | null | Error; principals?: components["schemas"]["PrincipalName"][]; setError?: Error } = {}) {
  const calls = { principals: [] as string[][], timeZone: 0, put: [] as Array<{ zone: string | null; etag: string; key?: string }> }
  let etagN = 0
  const api: NavaClient = {
    me: {
      get: async () => {
        if (over.me instanceof Error) throw over.me
        return { ...ME, ...over.me }
      },
      getTimeZone: async () => {
        if (over.myTimeZone instanceof Error) throw over.myTimeZone
        const own = over.myTimeZone !== undefined ? over.myTimeZone : over.me instanceof Error ? null : (over.me?.time_zone ?? null)
        return { time_zone: own, etag: `"e${etagN}"` }
      },
      setTimeZone: async (zone, o) => {
        calls.put.push({ zone, etag: o.etag, key: o.idempotencyKey })
        if (over.setError) throw over.setError
        etagN++
        return { time_zone: zone, etag: `"e${etagN}"` }
      },
    },
    principals: {
      list: async (ids) => {
        calls.principals.push([...ids])
        return (over.principals ?? []).filter((p) => ids.includes(p.id))
      },
    },
    tenantSettings: {
      getTimeZone: async () => {
        calls.timeZone++
        if (over.timeZone instanceof Error) throw over.timeZone
        return { time_zone: over.timeZone ?? "Europe/Berlin" }
      },
    },
    records: {
      list: async function* () {},
      listPage: async () => ({ items: [], next_cursor: null, total: 0, total_state: "exact" }),
      get: async () => {
        throw new Error("not used")
      },
      create: async () => {
        throw new Error("not used")
      },
      update: async () => {
        throw new Error("not used")
      },
      history: async () => {
        throw new Error("not used")
      },
    },
    audit: {
      listPage: async () => {
        throw new Error("not used")
      },
    },
    entityTypes: {
      get: async () => {
        throw new Error("not used")
      },
    },
  }
  return { api, calls }
}

export function Providers({ api, children }: { api: NavaClient; children: React.ReactNode }) {
  const [client] = React.useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <I18nProvider locale="en">
      <UiLabelsProvider labels={uiLabels(createTranslator("en"))}>
        <QueryClientProvider client={client}>
          <ApiProvider api={api}>{children}</ApiProvider>
        </QueryClientProvider>
      </UiLabelsProvider>
    </I18nProvider>
  )
}

export function renderApp(api: NavaClient, path = "/portal", extras?: RouterExtras) {
  const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: [path] }), undefined, extras)
  return render(
    <Providers api={api}>
      <RouterProvider router={router} />
    </Providers>,
  )
}

export function renderState(api: NavaClient, ui: React.ReactNode) {
  return render(<Providers api={api}>{ui}</Providers>)
}

/** Serious and critical axe violations in the document, as readable strings. */
export async function axeViolations(root: Element = document.body): Promise<string[]> {
  const result = await axe.run(root, { resultTypes: ["violations"] })
  return result.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)
}
