// The few pieces every screen of the support page is built from.
import * as React from "react"
import { Button, Skeleton } from "@nava/ui"
import { Loader2Icon } from "lucide-react"

import { SessionContext } from "./context"
import { t } from "./i18n"
import { Link, paths } from "./router"

/** `getMe` carries `guest_ticket` for a guest only, null until they have raised it (ADR-017-E4 E4-2). */
export const isGuest = (me: object) => "guest_ticket" in me

/** The name the tab carries after the screen's H1. Without one (no portal here) the tab says only "Support". */
export const TabName = React.createContext<string | undefined>(undefined)

/** Names the tab for a screen: `name`, then the tenant. */
export function useTabName(name: () => string) {
  const tenant = React.useContext(TabName)
  React.useEffect(() => {
    document.title = tenant === undefined ? t("tenant.fallback") : `${name()} - ${tenant}`
  })
}

/** A screen's one H1. Focus moves to it when the screen appears, and the tab is named after it, or `tab`. */
export function Title({ children, className = "", tab, describedBy }: { children: React.ReactNode; className?: string; tab?: string; describedBy?: string }) {
  const ref = React.useRef<HTMLHeadingElement>(null)
  React.useEffect(() => ref.current?.focus(), [])
  useTabName(() => tab ?? ref.current!.textContent!)
  return (
    <h1 ref={ref} tabIndex={-1} aria-describedby={describedBy} className={`text-2xl font-semibold break-words outline-none ${className}`}>
      {children}
    </h1>
  )
}

export const Spinner = ({ className = "size-4" }: { className?: string }) => <Loader2Icon aria-hidden="true" className={`${className} motion-safe:animate-spin`} />

/** Runs `restore` when the browser shows this page again from its back-forward cache, frozen as it was left. */
export function useShownAgain(restore: () => void) {
  React.useEffect(() => {
    const shown = (e: PageTransitionEvent) => e.persisted && restore()
    window.addEventListener("pageshow", shown)
    return () => window.removeEventListener("pageshow", shown)
  })
}

/** True once the screen is gone: what it was still waiting to do, it no longer does. */
export function useLeft() {
  const left = React.useRef(false)
  React.useEffect(() => {
    left.current = false
    return () => void (left.current = true)
  }, [])
  return left
}

/** A button that keeps focus while busy: `aria-disabled`, and the form ignores repeat presses. */
export function BusyButton({ busy, busyText, children, className = "", ...props }: Omit<React.ComponentProps<typeof Button>, "children" | "className"> & { busy: boolean; busyText: string; className?: string; children: React.ReactNode }) {
  return (
    <Button {...props} aria-disabled={busy || undefined} className={className}>
      {busy ? <Spinner /> : null}
      {busy ? busyText : children}
    </Button>
  )
}

export function ErrorText({ id, children }: { id?: string; children: React.ReactNode }) {
  return (
    <p id={id} role="alert" className="text-sm text-destructive">
      {children}
    </p>
  )
}

export function ErrorBox({ children, className = "" }: { children: React.ReactNode; className?: string }) {
  return (
    <p role="alert" className={`rounded-lg border border-destructive bg-nava-danger-subtle p-4 text-sm text-destructive ${className}`}>
      {children}
    </p>
  )
}

export const CARD = "rounded-xl border bg-card"

/** A link drawn as a button. A long label wraps and is never cut off. */
const LINK_BUTTON = "inline-flex min-h-11 w-full items-center justify-center rounded-lg border px-4 py-2 text-center text-base font-medium wrap-anywhere outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
export const PRIMARY_LINK = `${LINK_BUTTON} border-transparent bg-primary text-primary-foreground hover:bg-nava-accent-hover`
export const OUTLINE_LINK = `${LINK_BUTTON} border-input bg-card hover:bg-muted`

/** A state that replaces a screen's content: nothing found, or it couldn't be loaded. */
export function StateCard({ title, body, page = false, alert = false, children }: { title: string; body?: React.ReactNode; page?: boolean; alert?: boolean; children?: React.ReactNode }) {
  return (
    <section {...(alert ? { role: "alert" } : {})} className={`${CARD} p-6 md:p-8`}>
      {page ? <Title>{title}</Title> : <h2 className="text-lg font-semibold">{title}</h2>}
      {body ? <p className="mt-1 text-muted-foreground">{body}</p> : null}
      {children ? <div className="mt-6">{children}</div> : null}
    </section>
  )
}

export function LoadError({ title = t("load.title"), onRetry, page = true }: { title?: string; onRetry: () => void; page?: boolean }) {
  return (
    <StateCard title={title} body={t("load.body")} page={page} alert>
      <Button variant="outline" className="bg-card px-5" onClick={onRetry}>
        {t("retry")}
      </Button>
    </StateCard>
  )
}

/** A guest has no list to go back to. */
export function BackLink() {
  const session = React.useContext(SessionContext)
  if (session && isGuest(session.me)) return null
  return (
    <Link to={paths.tickets()} className="inline-flex min-h-11 items-center text-sm text-nava-accent-text underline">
      {t("back")}
    </Link>
  )
}

/** A skeleton block that shows against the page's own colour. */
export const Bone = ({ className }: { className: string }) => <Skeleton className={`bg-border/40 motion-reduce:animate-none ${className}`} />

/** Skeleton blocks and, for a screen reader, what is loading. */
export function Loading({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <>
      <p role="status" className="sr-only">
        {label}
      </p>
      <div aria-hidden="true" className="flex flex-col gap-4">
        {children}
      </div>
    </>
  )
}
