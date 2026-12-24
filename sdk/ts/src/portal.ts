// The sign-in API of outside users (api/portal.openapi.yaml), served by nava-portal under `/portal` on a
// tenant's support address. It is a separate contract from /api/v1: no token, the address chooses the tenant.
import { problemFromResponse } from "./errors.ts";
import { SDK_VERSION } from "./version.ts";

export interface PortalConfig {
  tenant_name: string;
  support_contact: string;
  terms_url: string;
  privacy_url: string;
  consent: { version: string; text: string };
  banner: string;
  emailed_code: boolean;
  guest: boolean;
  sign_in_buttons: { id: string; label: string }[];
}

export interface PortalPuzzle {
  puzzle: string;
  bits: number;
}

export interface PortalSignIn {
  status: "signed_in" | "pending";
}

export interface PortalClient {
  config(): Promise<PortalConfig>;
  puzzle(): Promise<PortalPuzzle>;
  requestCode(body: { email: string; puzzle: string; solution: string }): Promise<void>;
  /** `signed_in` sets the session cookie, which script can't read. */
  verifyCode(body: { email: string; code: string; consent_version?: string }): Promise<PortalSignIn>;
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
