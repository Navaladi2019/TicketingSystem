import * as React from "react"
import { createRoot } from "react-dom/client"
import { createClient, createPortalClient } from "@nava/sdk"

import "./styles.css"
import { App } from "./App"
import { solveInWorker } from "./solver"

// The page calls only its own address, with the session cookie: no token is ever held by script (ADR-017 D6).
const baseUrl = window.location.origin

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <App api={createClient({ baseUrl, cookie: true })} portal={createPortalClient({ baseUrl })} solve={solveInWorker} />
  </React.StrictMode>,
)
