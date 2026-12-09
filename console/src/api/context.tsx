import * as React from "react"
import type { NavaClient } from "@nava/sdk"

const ApiContext = React.createContext<NavaClient | null>(null)

export function ApiProvider({ api, children }: { api: NavaClient; children: React.ReactNode }) {
  return <ApiContext.Provider value={api}>{children}</ApiContext.Provider>
}

export function useApi(): NavaClient {
  const api = React.useContext(ApiContext)
  if (!api) throw new Error("useApi: wrap the app in <ApiProvider>")
  return api
}
