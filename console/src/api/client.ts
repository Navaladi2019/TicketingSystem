// The only way the console reaches the API: @nava/sdk, with the session as its token provider (ADR-013 D2).
import { createClient, type NavaClient } from "@nava/sdk"

import { getToken } from "~/auth/session"

export function createApi(baseUrl: string = window.location.origin): NavaClient {
  return createClient({ baseUrl, getToken })
}
