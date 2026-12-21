import * as React from "react"
import { Button } from "@nava/ui"
import { CircleAlertIcon, InfoIcon } from "lucide-react"

import { useT } from "~/i18n/i18n"

function Card({ children }: { children: React.ReactNode }) {
  const t = useT()
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-6 p-6">
      <div className="w-full max-w-md rounded-2xl border border-[var(--nava-color-border)] bg-[var(--nava-color-surface)] p-8 shadow-sm">
        <div aria-hidden="true" className="mb-6 flex size-12 items-center justify-center rounded-xl bg-[var(--nava-color-accent)] text-xl font-bold text-[var(--nava-color-on-accent)]">{t("app.mark")}</div>
        {children}
      </div>
      <p className="text-sm text-[var(--nava-color-text-3)]">{t("session.footer")}</p>
    </main>
  )
}

function Notice({ icon, children }: { icon: React.ReactNode; children: React.ReactNode }) {
  return (
    <p role="alert" className="my-6 flex items-start gap-2 rounded-lg border border-[var(--nava-color-danger)]/40 bg-[var(--nava-color-danger-subtle)] p-3 font-medium text-[var(--nava-color-danger)]">
      {icon}
      <span>{children}</span>
    </p>
  )
}

/** Stitch "Operator / Tenants / Session expired (401)". */
export function SessionEndedCard({ onSignIn, message }: { onSignIn: () => void; message?: string }) {
  const t = useT()
  return (
    <Card>
      <h1 className="text-2xl font-semibold">{t("session.ended.title")}</h1>
      <p className="text-[var(--nava-color-text-2)]">{t("session.ended.subtitle")}</p>
      <Notice icon={<CircleAlertIcon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />}>{message ?? t("session.ended.alert")}</Notice>
      <p className="mb-6 text-[var(--nava-color-text-2)]">{t("session.ended.body")}</p>
      <Button type="button" className="w-full" onClick={onSignIn}>
        {t("session.signIn")}
      </Button>
    </Card>
  )
}

/** Stitch "Operator / Not allowed / Default": a 403 on any operator route. */
export function NotAllowedCard({ onSignOut }: { onSignOut: () => void }) {
  const t = useT()
  return (
    <Card>
      <h1 className="text-2xl font-semibold">{t("denied.title")}</h1>
      <p className="mt-2 text-[var(--nava-color-text-2)]">{t("denied.body")}</p>
      <Notice icon={<InfoIcon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />}>{t("denied.alert")}</Notice>
      <p className="mb-6 text-[var(--nava-color-text-2)]">{t("denied.hint")}</p>
      <Button type="button" className="w-full" onClick={onSignOut}>
        {t("denied.signOut")}
      </Button>
    </Card>
  )
}
