import * as React from "react"
import { Link, Outlet, useRouterState } from "@tanstack/react-router"
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarTrigger,
} from "@nava/ui"
import { BriefcaseIcon, InboxIcon, SettingsIcon } from "lucide-react"

import { signOut, switchTenant } from "~/auth/session"
import { safeLabel } from "~/hooks/names"
import { nameOrFallback } from "~/hooks/usePrincipalNames"
import { areasFor, useMe, type Area, type ConsoleMe } from "~/hooks/useMe"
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

/** Up to two initials of a label, for the avatar (decoration; the button's name is the full label). */
export function initials(label: string): string {
  const letters = label
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => Array.from(w)[0] ?? "")
  return letters.join("").toUpperCase()
}

/** The role shown next to the tenant: from the areas the caller can open (display only). */
function roleLabel(areas: Area[]): MessageId {
  return areas.includes("admin") ? "role.admin" : areas.includes("workspace") ? "role.fulfiller" : "role.requester"
}

/** The first area the caller can open other than `current`: the way out of a 403. */
export function exitFrom(areas: Area[], current: Area): { to: (typeof AREAS)[Area]["to"]; label: MessageId } | undefined {
  const target = areas.find((a) => a !== current)
  return target ? { to: AREAS[target].to, label: AREAS[target].label } : undefined
}

function Header({ me }: { me: ConsoleMe }) {
  const t = useT()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const current = (Object.keys(AREAS) as Area[]).find((a) => path.startsWith(AREAS[a].to))
  const name = userLabel(t, me)
  return (
    <header className="flex h-14 items-center gap-3 border-b bg-card px-4">
      <SidebarTrigger />
      <span aria-hidden="true" className="grid size-7 place-items-center rounded-md bg-primary text-sm font-semibold text-primary-foreground">
        {t("header.mark")}
      </span>
      <span className="font-semibold">{t("header.brand")}</span>
      {current ? <span className="text-muted-foreground">{t(AREAS[current].label)}</span> : null}
      <div className="flex-1" />
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant="ghost" className="shrink-0 rounded-full p-0" style={{ width: "44px", height: "44px" }} data-testid="account-menu" />}>
          <span className="sr-only">{t("header.accountMenu", { name })}</span>
          <span aria-hidden="true" className="grid size-8 place-items-center rounded-full bg-accent text-sm font-semibold text-accent-foreground">
            {initials(name)}
          </span>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuGroup>
            <DropdownMenuLabel data-testid="user-name">{name}</DropdownMenuLabel>
          </DropdownMenuGroup>
          <DropdownMenuItem onClick={() => void switchTenant()}>{t("header.switchTenant")}</DropdownMenuItem>
          <DropdownMenuItem onClick={() => signOut()}>{t("header.signOut")}</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </header>
  )
}

function Nav({ areas, me }: { areas: Area[]; me: ConsoleMe }) {
  const t = useT()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const tenant = tenantLabel(me)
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
      {/* No tenant display name (null or absent): no label at all, never the id, alias or an email. */}
      {tenant ? (
        <SidebarFooter>
          <p data-testid="tenant-name" className="truncate text-[0.8125rem] text-muted-foreground group-data-[collapsible=icon]:hidden">
            {t("nav.tenantRole", { tenant, role: t(roleLabel(areas)) })}
          </p>
        </SidebarFooter>
      ) : null}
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
      <Nav areas={areas} me={me.data} />
      <SidebarInset>
        <Header me={me.data} />
        <main className="flex-1 p-6">
          <Outlet />
        </main>
      </SidebarInset>
    </SidebarProvider>
  )
}
