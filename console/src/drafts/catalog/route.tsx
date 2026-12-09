import * as React from "react"

import { createMockCatalogClient } from "./mock"
import { CatalogPage } from "./CatalogPage"

/** The only place that names the mock. Connecting the draft means returning the real client here. */
export function CatalogDraftRoute() {
  const [client] = React.useState(() => createMockCatalogClient({ delayMs: 150 }))
  return <CatalogPage client={client} />
}
