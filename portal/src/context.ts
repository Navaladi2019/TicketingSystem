import * as React from "react"
import type { Me, NavaClient, PortalClient, PortalConfig } from "@nava/sdk"

import type { Solve } from "./solver"
import type { Starts } from "./starts"

export interface Services {
  api: NavaClient
  portal: PortalClient
  solve: Solve
  starts: Starts
  /** Sends the browser to an address that is not a screen of this page. `replace` leaves nothing to go back to. */
  leave: (url: string, replace: boolean) => void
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
