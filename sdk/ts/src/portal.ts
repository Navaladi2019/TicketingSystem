// The sign-in API of outside users (api/portal.openapi.yaml), served by nava-portal under `/portal` on a
// tenant's support address. It is a separate contract from /api/v1: no token, the address chooses the tenant.
import { problemFromResponse } from "./errors.ts";
import type { components } from "./generated/portal.js";
import { SDK_VERSION } from "./version.ts";

type Schemas = components["schemas"];

export type PortalConfig = Schemas["PortalConfig"];
export type PortalPuzzle = Schemas["PortalPuzzle"];
export type PortalSignIn = Schemas["PortalSignIn"];
export type PortalConnection = Schemas["PortalConnection"];
export type PortalLocation = Schemas["PortalLocation"];
export type PortalGuest = Schemas["PortalGuest"];

export interface PortalClient {
  config(): Promise<PortalConfig>;
  puzzle(): Promise<PortalPuzzle>;
  /** A connection when the address's domain signs in on its company's own page (200); nothing when the answer is the 202. */
  requestCode(body: Schemas["PortalCodeRequest"]): Promise<PortalConnection | undefined>;
  /** From the consent page: where to go for the company's sign-in. */
  startCompanySignIn(body: Schemas["PortalCompanyStart"]): Promise<PortalLocation>;
  /** `signed_in` sets the session cookie, which script can't read. */
  verifyCode(body: Schemas["PortalVerifyRequest"]): Promise<PortalSignIn>;
  logout(): Promise<void>;
  /** A new guest and their session. The code is answered here only: keep it in memory and show it once the ticket exists. */
  startGuest(body: Schemas["PortalGuestRequest"]): Promise<PortalGuest>;
  /** Comes back to a guest's ticket: `signed_in` sets the session cookie. A 401 says nothing about why. */
  lookUpGuest(body: Schemas["PortalGuestLookup"]): Promise<PortalSignIn>;
}

export interface PortalClientOptions {
  baseUrl: string;
  fetch?: typeof globalThis.fetch;
}

export function createPortalClient(opts: PortalClientOptions): PortalClient {
  const baseFetch = opts.fetch ?? globalThis.fetch.bind(globalThis);

  async function send(method: "GET" | "POST", path: string, body?: unknown): Promise<Response> {
    const headers: Record<string, string> = { "Nava-SDK": `ts/${SDK_VERSION}` };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const res = await baseFetch(
      new Request(new URL(path, opts.baseUrl), {
        method,
        headers,
        credentials: "same-origin",
        cache: "no-store",
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      }),
    );
    if (!res.ok) throw await problemFromResponse(res);
    return res;
  }

  return {
    config: async () => (await send("GET", "/portal/config")).json() as Promise<PortalConfig>,
    puzzle: async () => (await send("GET", "/portal/puzzle")).json() as Promise<PortalPuzzle>,
    async requestCode(body) {
      const res = await send("POST", "/portal/code", body);
      return res.status === 200 ? ((await res.json()) as PortalConnection) : undefined;
    },
    startCompanySignIn: async (body) => (await send("POST", "/portal/sso/start", body)).json() as Promise<PortalLocation>,
    verifyCode: async (body) => (await send("POST", "/portal/code/verify", body)).json() as Promise<PortalSignIn>,
    startGuest: async (body) => (await send("POST", "/portal/guest", body)).json() as Promise<PortalGuest>,
    lookUpGuest: async (body) => (await send("POST", "/portal/guest/lookup", body)).json() as Promise<PortalSignIn>,
    async logout() {
      await send("POST", "/portal/logout");
    },
  };
}
