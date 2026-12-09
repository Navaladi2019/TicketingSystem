import * as React from "react"

import { AccessDraftPage } from "./AccessDraftPage"
import { createMockAccessClient } from "./mock"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
export function AccessDraftRoute() {
  const [client] = React.useState(() => createMockAccessClient({ delayMs: 150 }))
  return <AccessDraftPage client={client} />
}
