import * as React from "react"

import { createMockQueueClient } from "./mock"
import { QueuePage } from "./QueuePage"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
export function QueueDraftRoute() {
  const [client] = React.useState(() => createMockQueueClient({ delayMs: 150 }))
  return <QueuePage client={client} />
}
