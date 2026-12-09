// PKCE S256 helpers (RFC 7636) and the return-path rules for the OIDC `state`.

const b64url = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")

export function randomString(bytes = 32): string {
  return b64url(crypto.getRandomValues(new Uint8Array(bytes)))
}

export async function challengeS256(verifier: string): Promise<string> {
  return b64url(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier))))
}

/** A return path is a same-origin absolute path: `/x?y#z`, never `//host`, `/\host` or a URL. */
export function safeReturnPath(path: string | null | undefined, origin: string): string {
  if (!path || !path.startsWith("/") || path.startsWith("//") || path.startsWith("/\\")) return "/"
  try {
    const url = new URL(path, origin)
    return url.origin === origin ? `${url.pathname}${url.search}${url.hash}` : "/"
  } catch {
    return "/"
  }
}

export function encodeState(nonce: string, returnPath: string): string {
  return `${nonce}.${b64url(new TextEncoder().encode(returnPath))}`
}

export function returnPathFromState(state: string, origin: string): string {
  const encoded = state.split(".")[1]
  if (!encoded) return "/"
  try {
    const bin = atob(encoded.replace(/-/g, "+").replace(/_/g, "/"))
    return safeReturnPath(new TextDecoder().decode(Uint8Array.from(bin, (c) => c.charCodeAt(0))), origin)
  } catch {
    return "/"
  }
}
