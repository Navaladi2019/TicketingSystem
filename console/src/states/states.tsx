// G5 shared states: 403, the reference 404, session expired / refresh refused, 412 conflict,
// "Update available", offline / 5xx, field_not_ready. Plain text from the catalog, one layout.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { CancelledError, useQueryClient } from "@tanstack/react-query"
import { Button } from "@nava/ui"
import { NavaProblem, VersionConflict } from "@nava/sdk"
import {
  BanIcon,
  CloudOffIcon,
  FileSearchIcon,
  GitCompareIcon,
  HourglassIcon,
  Loader2Icon,
  RefreshCwIcon,
  ServerCrashIcon,
  ShieldAlertIcon,
} from "lucide-react"

import { useApi } from "~/api/context"
import { SessionEndedError } from "~/auth/session"
import { clearSuspended, isTenantSuspended, markSuspended, useSuspension } from "~/auth/suspension"
import { ME_KEY } from "~/hooks/useMe"
import { useT, type MessageId } from "~/i18n/i18n"
import { AuthCard } from "./AuthCard"

interface PanelProps {
  icon: React.ReactNode
  title: string
  body: string
  /** Announce at once (an error), or politely. */
  alert?: boolean
  children?: React.ReactNode
  testId: string
}

export function StatePanel({ icon, title, body, alert = false, children, testId }: PanelProps) {
  return (
    <section data-testid={testId} role={alert ? "alert" : "status"} className="mx-auto flex max-w-md flex-col items-center gap-3 p-8 text-center">
      <div aria-hidden="true" className="text-muted-foreground">
        {icon}
      </div>
      <h2 className="text-lg font-semibold">{title}</h2>
      <p className="text-muted-foreground">{body}</p>
      {children ? <div className="mt-2 flex flex-wrap justify-center gap-2">{children}</div> : null}
    </section>
  )
}

function useText(id: MessageId) {
  return useT()(id)
}

/** Loading indicator. Its spin is the one infinite animation the e2e `settled()` helper allows. */
export function Spinner() {
  const label = useText("app.loading")
  return (
    <span role="status" className="inline-flex items-center gap-2">
      <Loader2Icon aria-hidden="true" className="size-5 motion-safe:animate-spin" />
      <span className="sr-only">{label}</span>
    </span>
  )
}

export type AreaPath = "/portal" | "/workspace" | "/admin"

/** A way out of a dead end: the first area the caller can open. */
export interface Exit {
  to: AreaPath
  label: MessageId
}

/**
 * 403. For the Admin area it uses the design's copy and names the tenant (text only; nothing when the
 * tenant has no display name). `exit` is a button to the first area the caller can open.
 */
export function ForbiddenState({ admin = false, tenant = "", exit }: { admin?: boolean; tenant?: string; exit?: Exit }) {
  const t = useT()
  const title = admin ? t("state.forbidden.admin.title") : t("state.forbidden.title")
  const body = admin ? (tenant ? t("state.forbidden.admin.body", { tenant }) : t("state.forbidden.admin.bodyNoTenant")) : t("state.forbidden.body")
  return (
    <StatePanel testId="state-forbidden" icon={<ShieldAlertIcon className="size-10" />} title={title} body={body} alert>
      {exit ? (
        <Button variant="outline" render={<Link to={exit.to} />}>
          {t("state.forbidden.goTo", { area: t(exit.label) })}
        </Button>
      ) : null}
    </StatePanel>
  )
}

/** 403 for an auditor on an admin page other than the two they read (TICK-1970). */
export function AuditorForbiddenState() {
  const t = useT()
  return (
    <StatePanel testId="state-forbidden" icon={<ShieldAlertIcon className="size-10" />} title={t("state.forbidden.auditor.title")} body={t("state.forbidden.auditor.body")} alert>
      <Button variant="outline" className="h-11" render={<Link to={"/admin/audit" as never} />}>
        {t("state.forbidden.auditor.action")}
      </Button>
    </StatePanel>
  )
}

/** Sign-in could not finish (a failed callback, or a token bound to several tenants): not "session ended". */
export function SignInErrorState({ error, tenant, onSignIn }: { error: "callback" | "organization" | "config" | "refused"; tenant?: string | null; onSignIn: () => void }) {
  const t = useT()
  return <AuthCard testId="state-sign-in-error" tenant={tenant} banner={{ tone: "danger", text: t(`state.error.${error}`) }} action={{ label: t("state.error.action"), onClick: onSignIn }} />
}

/** The caller signed out (here or in another tab). */
export function SignedOutState({ tenant, onSignIn }: { tenant?: string | null; onSignIn: () => void }) {
  const t = useT()
  return <AuthCard testId="state-signed-out" tenant={tenant} banner={{ tone: "info", text: t("auth.signedOut") }} action={{ label: t("auth.signIn"), onClick: onSignIn }} />
}

/** /me answered 403: the account signed in but has no access to this tenant's console. */
export function NoAccessState({ tenant, onOtherAccount }: { tenant?: string | null; onOtherAccount: () => void }) {
  const t = useT()
  return (
    <AuthCard
      testId="state-no-access"
      tenant={tenant}
      banner={{ tone: "danger", text: t("auth.noAccess") }}
      help={t("auth.noAccessHelp")}
      action={{ label: t("auth.otherAccount"), onClick: onOtherAccount }}
    />
  )
}

/** The reference 404: the record or page is not there, or the caller cannot see it (the API does not say which). */
export function NotFoundState({ home }: { home?: { to: AreaPath; label: string } }) {
  const t = useT()
  return (
    <StatePanel testId="state-not-found" icon={<FileSearchIcon className="size-10" />} title={t("state.notFound.title")} body={t("state.notFound.body")}>
      <Button variant="outline" render={<Link to={home?.to ?? "/"} />}>
        {home?.label ?? t("state.notFound.home")}
      </Button>
    </StatePanel>
  )
}

export function SessionExpiredState({ tenant, onSignIn }: { tenant?: string | null; onSignIn: () => void }) {
  const t = useT()
  return (
    <AuthCard
      testId="state-session-expired"
      tenant={tenant}
      banner={{ tone: "danger", text: t("auth.sessionEnded") }}
      help={t("state.sessionExpired.body")}
      action={{ label: t("auth.signIn"), onClick: onSignIn }}
    />
  )
}

/** 412: for later edit screens. `onReload` loads the newest version; the user's edits stay on screen. */
export function ConflictState({ onReload }: { onReload: () => void }) {
  const t = useT()
  return (
    <StatePanel testId="state-conflict" icon={<GitCompareIcon className="size-10" />} title={t("state.conflict.title")} body={t("state.conflict.body")} alert>
      <Button onClick={onReload}>{t("state.conflict.reload")}</Button>
    </StatePanel>
  )
}

export function UpdateAvailableState({ onReload }: { onReload: () => void }) {
  const t = useT()
  return (
    <StatePanel testId="state-update-available" icon={<RefreshCwIcon className="size-10" />} title={t("state.updateAvailable.title")} body={t("state.updateAvailable.body")}>
      <Button onClick={onReload}>{t("state.updateAvailable.action")}</Button>
    </StatePanel>
  )
}

export function OfflineState({ onRetry }: { onRetry?: () => void }) {
  const t = useT()
  return (
    <StatePanel testId="state-offline" icon={<CloudOffIcon className="size-10" />} title={t("state.offline.title")} body={t("state.offline.body")} alert>
      {onRetry ? <Button onClick={onRetry}>{t("state.retry")}</Button> : null}
    </StatePanel>
  )
}

export function ServerErrorState({ onRetry }: { onRetry?: () => void }) {
  const t = useT()
  return (
    <StatePanel testId="state-server-error" icon={<ServerCrashIcon className="size-10" />} title={t("state.server.title")} body={t("state.server.body")} alert>
      {onRetry ? <Button onClick={onRetry}>{t("state.retry")}</Button> : null}
    </StatePanel>
  )
}

export function FieldNotReadyState() {
  const t = useT()
  return <StatePanel testId="state-field-not-ready" icon={<HourglassIcon className="size-10" />} title={t("state.fieldNotReady.title")} body={t("state.fieldNotReady.body")} />
}

export const FIELD_NOT_READY_CODE = "field_not_ready"

/** Picks the shared state for an error from the SDK or the network. */
export function ApiErrorState({ error, onRetry, onSignIn }: { error: unknown; onRetry?: () => void; onSignIn: () => void }) {
  if (error instanceof VersionConflict) return <ConflictState onReload={onRetry ?? onSignIn} />
  if (error instanceof NavaProblem) {
    if (error.code === FIELD_NOT_READY_CODE) return <FieldNotReadyState />
    if (error.status === 401) return <SessionExpiredState onSignIn={onSignIn} />
    if (error.status === 403) return <ForbiddenState />
    if (error.status === 404) return <NotFoundState />
    if (error.status === 412) return <ConflictState onReload={onRetry ?? onSignIn} />
    return <ServerErrorState {...(onRetry ? { onRetry } : {})} />
  }
  // fetch() rejects with a TypeError when the network is unreachable.
  if (error instanceof TypeError) return <OfflineState {...(onRetry ? { onRetry } : {})} />
  return <ServerErrorState {...(onRetry ? { onRetry } : {})} />
}

/**
 * The organization is suspended (403 `tenant_suspended`): one full-screen notice in place of the shell. `detail`
 * is the server's own text, shown as it is; there is no reason. Retry asks /me again: 200 returns to the app,
 * `tenant_suspended` again stays here, any other failure shows its usual state.
 */
export function SuspendedState({ detail, onOtherAccount }: { detail: string; onOtherAccount: () => void }) {
  const t = useT()
  const api = useApi()
  const queryClient = useQueryClient()
  const heading = React.useRef<HTMLHeadingElement>(null)
  const [running, setRunning] = React.useState(false)
  const [other, setOther] = React.useState<unknown>(null)
  // Focus the heading when the notice appears or comes back from another page; a "still suspended" answer
  // changes neither, so focus stays on Retry.
  React.useEffect(() => {
    if (!other) heading.current?.focus()
  }, [other])
  const retry = async () => {
    if (running) return
    setRunning(true)
    try {
      // Through the query client, so a 401 ends the session as it does anywhere else (the cache's onError).
      const me = await queryClient.fetchQuery({ queryKey: ME_KEY, queryFn: () => api.me.get(), retry: false, staleTime: 0 })
      // A save that was still running when the notice appeared may have written into the emptied cache.
      queryClient.clear()
      queryClient.setQueryData(ME_KEY, me)
      clearSuspended()
    } catch (e) {
      if (isTenantSuspended(e)) markSuspended(e.detail)
      // A 401 ends the session (the cache's onError); a cancelled fetch is the "still suspended" answer dropping the cache.
      else if (!(e instanceof NavaProblem && e.status === 401) && !(e instanceof SessionEndedError) && !(e instanceof CancelledError)) setOther(e)
    } finally {
      setRunning(false)
    }
  }
  if (other) {
    const forbidden = other instanceof NavaProblem && other.status === 403
    return (
      <div className="grid min-h-svh place-items-center">
        {forbidden ? (
          <NoAccessState onOtherAccount={onOtherAccount} />
        ) : (
          <ApiErrorState
            error={other}
            // One press: back to the notice and ask /me again.
            onRetry={() => {
              setOther(null)
              void retry()
            }}
            onSignIn={onOtherAccount}
          />
        )}
      </div>
    )
  }
  return (
    <main className="grid min-h-svh place-items-center p-4">
      <div className="flex w-full max-w-[440px] flex-col items-center gap-4">
        <section data-testid="state-suspended" className="flex w-full flex-col gap-4 rounded-xl border bg-card p-6 shadow-sm sm:p-8">
          <span aria-hidden="true" className="grid size-10 place-items-center rounded-lg bg-primary text-lg font-semibold text-primary-foreground">
            {t("header.mark")}
          </span>
          <h1 ref={heading} tabIndex={-1} className="mt-2 text-xl font-semibold outline-none">
            {t("suspended.title")}
          </h1>
          <p role="alert" className="flex items-start gap-3 rounded-lg border border-destructive/40 bg-destructive/10 p-3.5 text-sm text-destructive">
            <BanIcon aria-hidden="true" className="size-5 shrink-0" />
            <span>{detail}</span>
          </p>
          {/* aria-disabled, not disabled: keyboard focus stays on the button while it runs. */}
          <Button className="h-[44px] w-full aria-disabled:cursor-not-allowed aria-disabled:opacity-75" aria-disabled={running} aria-busy={running} onClick={() => void retry()}>
            {running ? (
              <>
                <Loader2Icon aria-hidden="true" className="size-4 motion-safe:animate-spin" />
                {t("suspended.checking")}
              </>
            ) : (
              t("suspended.retry")
            )}
          </Button>
          <Button variant="outline" className="h-[44px] w-full" onClick={onOtherAccount}>
            {t("auth.otherAccount")}
          </Button>
        </section>
        <p className="text-[0.8125rem] text-muted-foreground">{t("suspended.footer")}</p>
      </div>
    </main>
  )
}

/** Shows the suspended notice in place of `children` (the router) while the organization is suspended. */
export function SuspensionGate({ children, onOtherAccount }: { children: React.ReactNode; onOtherAccount: () => void }) {
  const suspension = useSuspension()
  return suspension ? <SuspendedState detail={suspension.detail} onOtherAccount={onOtherAccount} /> : children
}
