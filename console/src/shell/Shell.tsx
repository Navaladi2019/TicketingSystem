import * as React from "react"
import { Link, Outlet, useRouterState } from "@tanstack/react-router"
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarGroupContent,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
} from "@nava/ui"
import { BriefcaseIcon, InboxIcon, SettingsIcon, UserRoundIcon } from "lucide-react"

import { signOut, switchTenant } from "~/auth/session"
import { safeLabel } from "~/hooks/names"
import { nameOrFallback } from "~/hooks/usePrincipalNames"
import { areasFor, useMe, type Area, type ConsoleMe } from "~/hooks/useMe"
import { useTenantTimeZone } from "~/hooks/useTenantTimeZone"
import { useT, type MessageId } from "~/i18n/i18n"
import { ApiErrorState, Spinner } from "~/states/states"

const AREAS: Record<Area, { to: "/portal" | "/workspace" | "/admin"; label: MessageId; icon: React.ReactNode }> = {
  portal: { to: "/portal", label: "nav.portal", icon: <InboxIcon /> },
  workspace: { to: "/workspace", label: "nav.workspace", icon: <BriefcaseIcon /> },
  admin: { to: "/admin", label: "nav.admin", icon: <SettingsIcon /> },
}

/** The signed-in user's name as a label: the IdP name, or "User" + short id. Never an email. */
export function userLabel(t: ReturnType<typeof useT>, me: Pick<ConsoleMe, "display_name" | "user_id">): string {
  return nameOrFallback(t, me.user_id, me.display_name)
}

/** The tenant's display name as text, or nothing when it is null/absent: never the id, alias or an email. */
export function tenantLabel(me: Pick<ConsoleMe, "tenant_display_name">): string {
  return safeLabel(me.tenant_display_name)
}

function Header({ me }: { me: ConsoleMe }) {
  const t = useT()
  const zone = useTenantTimeZone(me.tenant_id)
  const tenant = tenantLabel(me)
  return (
    <header className="flex items-center gap-3 border-b bg-card px-4 py-2">
      <SidebarTrigger />
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="text-xs text-muted-foreground">{t("header.timeZone", { zone })}</span>
        {tenant ? (
          <span data-testid="tenant-name" className="truncate font-medium">
            {tenant}
          </span>
        ) : null}
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant="outline" aria-label={t("header.accountMenu", { name: userLabel(t, me) })} />}>
          <UserRoundIcon aria-hidden="true" />
          <span data-testid="user-name">{userLabel(t, me)}</span>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => void switchTenant()}>{t("header.switchTenant")}</DropdownMenuItem>
          <DropdownMenuItem onClick={() => signOut()}>{t("header.signOut")}</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </header>
  )
}

function Nav({ areas }: { areas: Area[] }) {
  const t = useT()
  const path = useRouterState({ select: (s) => s.location.pathname })
  return (
    <Sidebar collapsible="icon">
      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupContent>
            <nav aria-label={t("nav.label")}>
              <SidebarMenu>
                {areas.map((area) => {
                  const a = AREAS[area]
                  return (
                    <SidebarMenuItem key={area}>
                      <SidebarMenuButton render={<Link to={a.to} />} isActive={path.startsWith(a.to)} tooltip={t(a.label)}>
                        {a.icon}
                        <span>{t(a.label)}</span>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  )
                })}
              </SidebarMenu>
            </nav>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
    </Sidebar>
  )
}

export function Shell() {
  const me = useMe()
  if (me.isPending) {
    return (
      <div className="grid min-h-svh place-items-center">
        <Spinner />
      </div>
    )
  }
  if (me.isError) {
    return (
      <div className="grid min-h-svh place-items-center">
        <ApiErrorState error={me.error} onRetry={() => void me.refetch()} onSignIn={() => void switchTenant()} />
      </div>
    )
  }
  const areas = areasFor(me.data)
  return (
    <SidebarProvider defaultOpen={typeof window === "undefined" ? true : window.innerWidth >= 1024}>
      <Nav areas={areas} />
      <SidebarInset>
        <Header me={me.data} />
        <main className="flex-1 p-6">
          <Outlet />
        </main>
      </SidebarInset>
    </SidebarProvider>
  )
}
