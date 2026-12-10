import * as React from "react"

import { LayoutPage } from "./LayoutPage"
import { createMockLayoutClient } from "./mock"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
export function LayoutDraftRoute() {
  const [client] = React.useState(() => createMockLayoutClient({ delayMs: 150 }))
  return <LayoutPage client={client} />
}
