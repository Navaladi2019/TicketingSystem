import * as React from "react"
import { useQuery } from "@tanstack/react-query"
import { NavaProblem, type Me, type PortalConfig } from "@nava/sdk"
import { applyTheme, isValidZone, themeSheet } from "@nava/ui/forms"
import { Button } from "@nava/ui"

import { SessionContext, useServices } from "../context"
import { t } from "../i18n"
import { Link, navigate, paths, routeOf, usePathname } from "../router"
import { ErrorBox, isGuest, TabName } from "../ui"
import { RaisePage } from "./Raise"
import { ClaimPage } from "./TicketCode"
import { TicketPage } from "./Ticket"
import { TicketsPage } from "./Tickets"

/** The tenant's theme still applies after sign-in (ADR-017-E1 E1-9). A failed read leaves the defaults. */
export function useTenantTheme(tenantId: string) {
  const { api } = useServices()
  const theme = useQuery({ queryKey: ["theme", tenantId], queryFn: () => api.tenantSettings.getTheme() }).data
  React.useLayoutEffect(() => {
    if (!theme) return
    const sheet = themeSheet([":root"])
    applyTheme(sheet.styles[0]!, theme.light)
    return sheet.remove
  }, [theme])
}

export function SignedIn({ me, config, onSignedOut, onRefused }: { me: Me; config: PortalConfig; onSignedOut: () => void; onRefused: (ended: boolean) => void }) {
  const { portal } = useServices()
  const path = usePathname()
  const route = routeOf(path)
  useTenantTheme(me.tenant_id)
  const leaving = React.useRef(false)
  const zone = [me.time_zone, me.tenant_time_zone].find((z): z is string => !!z && isValidZone(z)) ?? "UTC"
  const name = config.tenant_name || me.tenant_display_name || t("tenant.fallback")
  const guest = isGuest(me)
  // A guest has one screen, their ticket. A customer has no claim screen while guests are off.
  const own = me.guest_ticket ? paths.ticket(me.guest_ticket.entity_type, me.guest_ticket.id) : undefined
  const away = own !== undefined ? (path !== own ? own : undefined) : route.name === "claim" && !config.guest ? paths.tickets() : undefined
  React.useEffect(() => {
    if (away) navigate(away, true)
  }, [away])

  const [stayed, setStayed] = React.useState(false)
  // The message belongs to the screen it happened on.
  React.useEffect(() => setStayed(false), [path])

  async function signOut() {
    if (leaving.current) return
    leaving.current = true
    setStayed(false)
    try {
      await portal.logout()
      onSignedOut()
    } catch (failure) {
      if (failure instanceof NavaProblem && failure.status === 401) return onSignedOut()
      // The session still stands: the page says so, and the button works again.
      leaving.current = false
      setStayed(true)
    }
  }

  return (
    <SessionContext.Provider value={{ me, config, zone }}>
      <TabName.Provider value={name}>
      <a href="#content" className="sr-only focus:not-sr-only focus:absolute focus:m-2 focus:rounded-lg focus:bg-card focus:p-3" onClick={(e) => (e.preventDefault(), document.getElementById("content")?.focus())}>
        {t("skip")}
      </a>
      <header className="border-b bg-card">
        <div className="mx-auto flex min-h-14 max-w-[960px] items-center justify-between gap-4 px-4 md:px-6">
          {guest ? (
            <span title={name} className="flex min-h-11 min-w-0 items-center font-semibold">
              <span className="line-clamp-2 break-words">{name}</span>
            </span>
          ) : (
            <Link to={paths.tickets()} title={name} className="flex min-h-11 min-w-0 items-center font-semibold">
              <span className="line-clamp-2 break-words">{name}</span>
            </Link>
          )}
          <Button variant="ghost" className="shrink-0" onClick={() => void signOut()}>
            {t("signOut")}
          </Button>
        </div>
      </header>
      <main id="content" tabIndex={-1} className="mx-auto w-full max-w-[960px] px-4 pt-8 pb-12 outline-none md:px-6">
        {stayed ? <ErrorBox className="mb-6">{t("signOut.failed")}</ErrorBox> : null}
        {/* Keyed by address, so no state or error carries from one screen or ticket to the next. */}
        <React.Fragment key={path}>
          {away ? null : route.name === "ticket" ? (
            <TicketPage type={route.type} id={route.id} />
          ) : route.name === "raise" ? (
            <RaisePage type={route.type} />
          ) : route.name === "claim" ? (
            <ClaimPage onRefused={onRefused} />
          ) : (
            <TicketsPage />
          )}
        </React.Fragment>
      </main>
      </TabName.Provider>
    </SessionContext.Provider>
  )
}
