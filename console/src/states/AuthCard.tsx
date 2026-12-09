// One centred 440px card for every state that happens at the door (UX, Sign in frames): signed out,
// session ended, no access, a failed callback, a token bound to several tenants.
import { Button } from "@nava/ui"

import { safeLabel } from "~/hooks/names"
import { useT } from "~/i18n/i18n"

export interface AuthCardProps {
  /** The tenant's display name when known; otherwise the card says "Nava". Text only. */
  tenant?: string | null | undefined
  banner?: { tone: "info" | "danger"; text: string }
  /** What to do next, under the subtitle. */
  help?: string
  action: { label: string; onClick: () => void }
  testId: string
}

export function AuthCard({ tenant, banner, help, action, testId }: AuthCardProps) {
  const t = useT()
  const name = safeLabel(tenant)
  return (
    <main className="grid min-h-svh place-items-center p-4">
      <section data-testid={testId} className="flex w-full max-w-[440px] flex-col gap-4 rounded-xl border bg-card p-8 shadow-sm">
        <span aria-hidden="true" className="grid size-10 place-items-center rounded-lg bg-primary text-lg font-semibold text-primary-foreground">
          {t("header.mark")}
        </span>
        <h1 className="text-xl font-semibold">{name ? t("auth.title", { tenant: name }) : t("auth.titleNoTenant")}</h1>
        <p className="text-muted-foreground">{t("auth.subtitle")}</p>
        {banner ? (
          <p
            role={banner.tone === "danger" ? "alert" : "status"}
            className={
              banner.tone === "danger"
                ? "rounded-md border border-destructive/40 bg-destructive/10 p-3 text-destructive"
                : "rounded-md border bg-muted p-3"
            }
          >
            {banner.text}
          </p>
        ) : null}
        {help ? <p>{help}</p> : null}
        <Button onClick={action.onClick}>{action.label}</Button>
        <p className="text-[0.8125rem] text-muted-foreground">{t("auth.helper")}</p>
        <footer className="border-t pt-3 text-[0.8125rem] text-muted-foreground">{t("auth.footer", { org: name || t("app.name") })}</footer>
      </section>
    </main>
  )
}
