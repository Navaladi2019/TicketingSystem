// The route the queue's Open action and New ticket land on. The ticket screen itself is P14-13; until it
// lands this names the ticket and links back to the queue.
import { Link } from "@tanstack/react-router"
import { InboxIcon } from "lucide-react"

import { useT } from "~/i18n/i18n"
import { StatePanel } from "~/states/states"

export function TicketStub({ type, id }: { type: string; id: string }) {
  const t = useT()
  return (
    <StatePanel testId="ticket-stub" icon={<InboxIcon className="size-10" />} title={t("workspace.ticket.title")} body={t("workspace.ticket.body")}>
      <span hidden data-testid="ticket-ref" data-type={type} data-id={id} />
      <Link to="/workspace" className="underline">
        {t("workspace.ticket.back")}
      </Link>
    </StatePanel>
  )
}
