import type { PortalConfig } from "@nava/sdk"

import { t } from "../i18n"
import { Spinner } from "../ui"
import { Card } from "./SignedOut"

/** A company sign-in screen with nothing to do but wait. */
export function Waiting({ config, title, body, status }: { config: PortalConfig; title: string; body: string; status: string }) {
  return (
    <Card key={title} config={config} title={title}>
      <p className="mt-2 text-muted-foreground">{body}</p>
      <p role="status" className="mt-6 flex items-center gap-3">
        <Spinner className="size-5" />
        {status}
      </p>
    </Card>
  )
}

export const SendingYou = ({ config }: { config: PortalConfig }) => <Waiting config={config} title={t("company.sending.title")} body={t("company.sending.body")} status={t("company.sending.status")} />
