import * as React from "react"
import type { Me, NavaClient, PortalClient, PortalConfig } from "@nava/sdk"

import type { Solve } from "./solver"

export interface Services {
  api: NavaClient
  portal: PortalClient
  solve: Solve
}

export const ServicesContext = React.createContext<Services | null>(null)
export const useServices = () => React.useContext(ServicesContext)!

export interface Session {
  me: Me
  config: PortalConfig
  /** The customer's zone, else the tenant's. */
  zone: string
}

export const SessionContext = React.createContext<Session | null>(null)
export const useSession = () => React.useContext(SessionContext)!
