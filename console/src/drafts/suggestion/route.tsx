import * as React from "react"

import { createMockSuggestionClient } from "./mock"
import { SuggestionPage } from "./SuggestionPage"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
export function SuggestionDraftRoute() {
  const [client] = React.useState(() => createMockSuggestionClient({ delayMs: 150 }))
  return <SuggestionPage client={client} />
}
