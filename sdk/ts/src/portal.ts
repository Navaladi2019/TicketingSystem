// The sign-in API of outside users (api/portal.openapi.yaml), served by nava-portal under `/portal` on a
// tenant's support address. It is a separate contract from /api/v1: no token, the address chooses the tenant.
import { problemFromResponse } from "./errors.ts";
import type { components } from "./generated/portal.js";
import { SDK_VERSION } from "./version.ts";

type Schemas = components["schemas"];

export type PortalConfig = Schemas["PortalConfig"];
export type PortalPuzzle = Schemas["PortalPuzzle"];
export type PortalSignIn = Schemas["PortalSignIn"];

export interface PortalClient {
  config(): Promise<PortalConfig>;
  puzzle(): Promise<PortalPuzzle>;
  requestCode(body: Schemas["PortalCodeRequest"]): Promise<void>;
  /** `signed_in` sets the session cookie, which script can't read. */
  verifyCode(body: Schemas["PortalVerifyRequest"]): Promise<PortalSignIn>;
  logout(): Promise<void>;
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
      await send("POST", "/portal/code", body);
    },
    verifyCode: async (body) => (await send("POST", "/portal/code/verify", body)).json() as Promise<PortalSignIn>,
    async logout() {
      await send("POST", "/portal/logout");
    },
  };
}
