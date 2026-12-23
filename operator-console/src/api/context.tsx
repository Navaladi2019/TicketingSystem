import * as React from "react"

import type { OperatorApi } from "./operator"

const ApiContext = React.createContext<OperatorApi | null>(null)

export function ApiProvider({ api, children }: { api: OperatorApi; children: React.ReactNode }) {
  return <ApiContext.Provider value={api}>{children}</ApiContext.Provider>
}

export function useApi(): OperatorApi {
  const api = React.useContext(ApiContext)
  if (!api) throw new Error("useApi: wrap the app in <ApiProvider>")
  return api
}
