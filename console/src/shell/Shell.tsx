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
import { isAuditor, useAreas, useMe, type Area } from "~/hooks/useMe"
import { useT, type MessageId } from "~/i18n/i18n"
import { PortalTheme } from "~/portal/PortalTheme"
import { TimeZoneDialog } from "~/profile/TimeZoneDialog"
import { NavaProblem, type Me } from "@nava/sdk"
import { isTenantSuspended } from "~/auth/suspension"
import { ApiErrorState, NoAccessState, Spinner } from "~/states/states"

const AREAS: Record<Area, { to: "/portal" | "/workspace" | "/admin"; label: MessageId; icon: React.ReactNode }> = {
  portal: { to: "/portal", label: "nav.portal", icon: <InboxIcon /> },
  workspace: { to: "/workspace", label: "nav.workspace", icon: <BriefcaseIcon /> },
  admin: { to: "/admin", label: "nav.admin", icon: <SettingsIcon /> },
}

/** The signed-in user's name as a label: the IdP name, or "User" + short id. Never an email. */
export function userLabel(t: ReturnType<typeof useT>, me: Pick<Me, "display_name" | "user_id">): string {
  return nameOrFallback(t, me.user_id, me.display_name)
}

/** The tenant's display name as text, or nothing when it is null/absent: never the id, alias or an email. */
export function tenantLabel(me: Pick<Me, "tenant_display_name">): string {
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

/** The role shown next to the tenant: from what the caller can open (display only). */
function roleLabel(areas: Area[], auditor: boolean): MessageId {
  return areas.includes("admin") ? "role.admin" : auditor ? "role.auditor" : areas.includes("workspace") ? "role.fulfiller" : "role.requester"
}

/** The first area the caller can open other than `current`: the way out of a 403. */
export function exitFrom(areas: Area[], current: Area): { to: (typeof AREAS)[Area]["to"]; label: MessageId } | undefined {
  const target = areas.find((a) => a !== current)
  return target ? { to: AREAS[target].to, label: AREAS[target].label } : undefined
}

function Header({ me, areas }: { me: Me; areas: Area[] }) {
  const t = useT()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const current = (Object.keys(AREAS) as Area[]).find((a) => path.startsWith(AREAS[a].to))
  const name = userLabel(t, me)
  const [zoneOpen, setZoneOpen] = React.useState(false)
  // An auditor's "Admin" opens the audit log: `/admin` itself is closed to them.
  const links: { to: (typeof AREAS)[Area]["to"] | "/admin/audit"; label: MessageId }[] = [
    ...areas.map((area) => AREAS[area]),
    ...(isAuditor(me) ? [{ to: "/admin/audit" as const, label: AREAS.admin.label }] : []),
  ]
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
          {links.length > 1 ? (
            <DropdownMenuGroup>
              <DropdownMenuLabel>{t("nav.areas")}</DropdownMenuLabel>
              {links.map((link) => (
                <DropdownMenuItem key={link.to} render={<Link to={link.to} />}>
                  {t(link.label)}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          ) : null}
          <DropdownMenuItem onSelect={() => setZoneOpen(true)}>{t("profile.timeZone.menu")}</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => void switchTenant()}>{t("header.switchTenant")}</DropdownMenuItem>
          <DropdownMenuItem onSelect={() => signOut()}>{t("header.signOut")}</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <TimeZoneDialog open={zoneOpen} onOpenChange={setZoneOpen} />
    </header>
  )
}

/** Area-specific sidebar content (Queues, Entity types...). Each later area supplies its own sections. */
export type NavSections = Partial<Record<Area | "drafts", React.ReactNode>>

function Nav({ areas, me, sections }: { areas: Area[]; me: Me; sections: React.ReactNode }) {
  const t = useT()
  const tenant = tenantLabel(me)
  // A requester has no area-specific sections: the sidebar still offers the way back to their requests.
  const content =
    sections ??
    (areas.includes("portal") ? (
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton render={<Link to="/portal" />}>
            <InboxIcon />
            <span>{t("portal.myRequests.title")}</span>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    ) : null)
  return (
    <Sidebar collapsible="icon">
      <SidebarContent>
        <nav aria-label={t("nav.label")}>{content}</nav>
      </SidebarContent>
      {/* The role always shows. The tenant name only when there is one: never the id, alias or an email. */}
      <SidebarFooter>
        {tenant ? (
          <p data-testid="tenant-name" className="truncate text-[0.8125rem] text-muted-foreground group-data-[collapsible=icon]:hidden">
            {t("nav.tenantRole", { tenant, role: t(roleLabel(areas, isAuditor(me))) })}
          </p>
        ) : (
          <p data-testid="role-name" className="truncate text-[0.8125rem] text-muted-foreground group-data-[collapsible=icon]:hidden">
            {t(roleLabel(areas, isAuditor(me)))}
          </p>
        )}
      </SidebarFooter>
    </Sidebar>
  )
}

export function Shell({ navSections = {} }: { navSections?: NavSections }) {
  const me = useMe()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const currentArea: Area | "drafts" | undefined = (Object.keys(AREAS) as Area[]).find((a) => path.startsWith(AREAS[a].to)) ?? (path.startsWith("/drafts") ? "drafts" : undefined)
  if (me.isPending) {
    return (
      <div className="grid min-h-svh place-items-center">
        <Spinner />
      </div>
    )
  }
  if (me.isError) {
    // The suspended notice is shown by the app gate; draw nothing meanwhile, never "no access".
    if (isTenantSuspended(me.error)) return null
    // 403 on /me: signed in, but no access here. It gets the sign-in card, not a dead-end panel.
    if (me.error instanceof NavaProblem && me.error.status === 403) return <NoAccessState onOtherAccount={() => void switchTenant()} />
    return (
      <div className="grid min-h-svh place-items-center">
        <ApiErrorState error={me.error} onRetry={() => void me.refetch()} onSignIn={() => void switchTenant()} />
      </div>
    )
  }
  return <ShellBody me={me.data} navSections={navSections} currentArea={currentArea} />
}

function ShellBody({ me, navSections, currentArea }: { me: Me; navSections: NavSections; currentArea: Area | "drafts" | undefined }) {
  const { areas } = useAreas(me)
  return (
    <SidebarProvider defaultOpen={typeof window === "undefined" ? true : window.innerWidth >= 1024}>
      {currentArea === "portal" ? <PortalTheme key={me.tenant_id} tenantId={me.tenant_id} /> : null}
      <Nav areas={areas} me={me} sections={currentArea ? navSections[currentArea] : null} />
      <SidebarInset className="min-w-0">
        <Header me={me} areas={areas} />
        <main className="flex-1 p-6">
          <Outlet />
        </main>
      </SidebarInset>
    </SidebarProvider>
  )
}
