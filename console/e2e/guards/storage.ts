// CI-C3 (ADR-013 D3, PLAN-014 P14-06): what the console may leave in the browser. After sign-in,
// refresh, tenant switch and logout: no JWT-shaped value in localStorage, sessionStorage, IndexedDB
// or the cookies the console's pages can see, and no key outside the allowlist. The allowlist has two
// entries: the build-id reload guard and the PKCE record `nava.oidc.pending` (accepted by the
// Security reviewer on TICK-1377). The PKCE record lives only in sessionStorage and holds exactly
// {state, verifier, nonce, expires}.
import type { Page } from "@playwright/test"

export const PENDING_KEY = "nava.oidc.pending"
export const RELOAD_GUARD_KEY = "nava.reloaded-build"
export const ALLOWLIST = [PENDING_KEY, RELOAD_GUARD_KEY] as const
const PENDING_FIELDS = ["expires", "nonce", "state", "verifier"]

/** A JWT (three base64url parts, or the `eyJ` of a JSON header), or the stub provider's opaque tokens. */
export const JWT_SHAPE = /eyJ[A-Za-z0-9_-]{4,}|[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{4,}|\b(acc|ref)-[0-9a-f]{8}-/

export interface StorageDump {
  local: Array<[string, string]>
  session: Array<[string, string]>
  /** document.cookie of the console's page: the cookies console code could read or write. */
  cookie: string
  /** Every IndexedDB database with each store's values, serialized. */
  idb: Array<{ db: string; store: string; values: string }>
}

export async function dumpStorage(page: Page): Promise<StorageDump> {
  return page.evaluate(async () => {
    const idb: Array<{ db: string; store: string; values: string }> = []
    const dbs = (await indexedDB.databases?.()) ?? []
    for (const { name } of dbs) {
      if (!name) continue
      const db = await new Promise<IDBDatabase>((resolve, reject) => {
        const r = indexedDB.open(name)
        r.onsuccess = () => resolve(r.result)
        r.onerror = () => reject(r.error)
      })
      for (const store of Array.from(db.objectStoreNames)) {
        const values = await new Promise<unknown[]>((resolve, reject) => {
          const r = db.transaction(store, "readonly").objectStore(store).getAll()
          r.onsuccess = () => resolve(r.result)
          r.onerror = () => reject(r.error)
        })
        idb.push({ db: name, store, values: JSON.stringify(values) })
      }
      if (db.objectStoreNames.length === 0) idb.push({ db: name, store: "", values: "" })
      db.close()
    }
    return { local: Object.entries(localStorage), session: Object.entries(sessionStorage), cookie: document.cookie, idb }
  })
}

/** Every CI-C3 breach in the dump, one line each. Empty means clean. */
export function checkStorage(dump: StorageDump): string[] {
  const problems: string[] = []
  for (const [where, entries] of [
    ["localStorage", dump.local],
    ["sessionStorage", dump.session],
  ] as const) {
    for (const [key, value] of entries) {
      if (!(ALLOWLIST as readonly string[]).includes(key)) problems.push(`${where}: key "${key}" is not on the allowlist`)
      if (JWT_SHAPE.test(key) || JWT_SHAPE.test(value)) problems.push(`${where}: "${key}" holds a JWT-shaped value`)
      if (key === PENDING_KEY && where !== "sessionStorage") problems.push(`${where}: the PKCE record may live only in sessionStorage`)
      if (key === PENDING_KEY && where === "sessionStorage") problems.push(...checkPending(value))
    }
  }
  if (dump.cookie.trim() !== "") {
    for (const c of dump.cookie.split(";")) {
      const name = c.split("=")[0]!.trim()
      problems.push(JWT_SHAPE.test(c) ? `cookie "${name}" holds a JWT-shaped value` : `cookie "${name}": the console sets no cookie`)
    }
  }
  for (const { db, store, values } of dump.idb) {
    problems.push(`IndexedDB "${db}"${store ? ` store "${store}"` : ""}: the console keeps nothing in IndexedDB`)
    if (JWT_SHAPE.test(values)) problems.push(`IndexedDB "${db}" store "${store}" holds a JWT-shaped value`)
  }
  return problems
}

/** The PKCE record: exactly {state, verifier, nonce, expires}, nothing token-shaped. */
export function checkPending(value: string): string[] {
  let parsed: unknown
  try {
    parsed = JSON.parse(value)
  } catch {
    return [`sessionStorage: ${PENDING_KEY} is not JSON`]
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) return [`sessionStorage: ${PENDING_KEY} is not an object`]
  const keys = Object.keys(parsed).sort()
  const problems: string[] = []
  if (JSON.stringify(keys) !== JSON.stringify(PENDING_FIELDS)) problems.push(`sessionStorage: ${PENDING_KEY} has fields [${keys.join(", ")}], want exactly [${PENDING_FIELDS.join(", ")}]`)
  const rec = parsed as Record<string, unknown>
  for (const f of ["state", "verifier", "nonce"]) if (typeof rec[f] !== "string") problems.push(`sessionStorage: ${PENDING_KEY}.${f} is not a string`)
  if (typeof rec.expires !== "number") problems.push(`sessionStorage: ${PENDING_KEY}.expires is not a number`)
  return problems
}

/** The PKCE record, wherever it is (for the "gone after the callback" checks). */
export function pendingIn(dump: StorageDump): string[] {
  const where: string[] = []
  if (dump.local.some(([k]) => k === PENDING_KEY)) where.push("localStorage")
  if (dump.session.some(([k]) => k === PENDING_KEY)) where.push("sessionStorage")
  if (dump.cookie.includes(PENDING_KEY)) where.push("cookie")
  if (dump.idb.some((d) => d.values.includes(PENDING_KEY) || d.store === PENDING_KEY)) where.push("IndexedDB")
  return where
}
