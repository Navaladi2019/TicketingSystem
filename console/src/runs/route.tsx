import * as React from "react"
import { useParams } from "@tanstack/react-router"

import { useApi } from "~/api/context"
import { createRunClient } from "./client"
import { RunPage } from "./RunPage"

export function RunRoute() {
  const { id } = useParams({ strict: false }) as { id: string }
  const api = useApi()
  const client = React.useMemo(() => createRunClient(api), [api])
  return <RunPage key={id} client={client} runId={id} />
}
