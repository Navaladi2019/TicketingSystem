import * as React from "react"
import { Link, Outlet } from "@tanstack/react-router"
import { Button } from "@nava/ui"
import { BuildingIcon, LogOutIcon, StoreIcon } from "lucide-react"

import { useT } from "~/i18n/i18n"

/** Up to two initials of a name, for the avatar (decoration; the name is written beside it). */
export function initials(name: string): string {
  return name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => [...w][0]!.toUpperCase()).join("") || "?"
}

/** Stitch's top bar, left navigation and operator footer. The skip link is the first tab stop. */
export function Shell({ name, onSignOut }: { name: string; onSignOut: () => void }) {
  const t = useT()
  const nav = "flex items-center gap-3 rounded-lg px-3 py-2 text-[var(--nava-color-text)] hover:bg-[var(--nava-color-surface-sunken)] [&.active]:bg-[var(--nava-color-accent-subtle)] [&.active]:font-medium [&.active]:text-[var(--nava-color-accent-text)]"
  return (
    <div className="flex min-h-screen flex-col">
      <a href="#main" className="sr-only focus:not-sr-only focus:absolute focus:z-50 focus:bg-[var(--nava-color-surface)] focus:p-3">{t("nav.skip")}</a>
      <header className="flex items-center justify-between bg-[var(--nava-color-text)] px-6 py-4 text-[var(--nava-color-bg)]">
        <span className="flex items-center gap-2 text-lg font-semibold">
          <span aria-hidden="true" className="flex size-7 items-center justify-center rounded-md bg-[var(--nava-color-accent)] text-sm text-[var(--nava-color-on-accent)]">{t("app.mark")}</span>
          {t("app.name")}
        </span>
        <span className="flex items-center gap-3">
          <span className="rounded-full bg-white/15 px-3 py-1 text-sm">{t("app.badge")}</span>
          <span aria-hidden="true" className="flex size-8 items-center justify-center rounded-full bg-[var(--nava-color-accent)] text-sm font-semibold text-[var(--nava-color-on-accent)]">{initials(name)}</span>
        </span>
      </header>
      <div className="flex flex-1">
        <aside className="hidden w-64 shrink-0 flex-col justify-between border-r border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] p-4 md:flex">
          <nav aria-label={t("nav.main")}>
            <p className="mb-2 px-3 text-xs font-semibold uppercase tracking-wide text-[var(--nava-color-text-2)]">{t("app.platform")}</p>
            <ul className="flex flex-col gap-1">
              <li><Link to="/tenants" activeOptions={{ exact: false }} activeProps={{ className: "active", "aria-current": "page" }} className={nav}><BuildingIcon className="size-5" aria-hidden="true" />{t("nav.tenants")}</Link></li>
              <li><Link to="/onboard" activeProps={{ className: "active", "aria-current": "page" }} className={nav}><StoreIcon className="size-5" aria-hidden="true" />{t("nav.onboard")}</Link></li>
            </ul>
          </nav>
          <div className="border-t border-[var(--nava-color-border)] pt-4">
            <p className="px-3 font-medium">{name}</p>
            <p className="px-3 text-sm text-[var(--nava-color-text-2)]">{t("nav.operator")}</p>
            <Button type="button" variant="ghost" className="mt-2 w-full justify-start" onClick={onSignOut}>
              <LogOutIcon aria-hidden="true" />
              {t("nav.signOut")}
            </Button>
          </div>
        </aside>
        <main id="main" tabIndex={-1} className="min-w-0 flex-1 p-8">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
