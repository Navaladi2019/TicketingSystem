// The only way the console reaches the API: @nava/sdk, with the session as its token provider (ADR-013 D2).
import { createClient, type NavaClient } from "@nava/sdk"

import { clearQueryCache, getToken } from "~/auth/session"
import { suspensionAware } from "~/auth/suspension"

export function createApi(baseUrl: string = window.location.origin): NavaClient {
  // Every request passes through suspensionAware: a 403 `tenant_suspended` shows the notice, from any caller.
  // eslint-disable-next-line no-restricted-properties -- the SDK's own default transport, wrapped: still no call bypasses @nava/sdk
  const transport: typeof globalThis.fetch = (...args) => globalThis.fetch(...args)
  return createClient({ baseUrl, getToken, fetch: suspensionAware(transport, clearQueryCache) })
}
