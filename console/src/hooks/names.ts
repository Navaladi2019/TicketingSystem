// How the console shows people (UX G1 interim; TICK-1375 review finding 4).
//
// A display name comes from the identity provider and any user in the tenant can set it to anything.
// It is a label, never an identity: it is not a key, an id, a link target or an attribute value, it is
// rendered as text only (React escapes it), and it is stripped of control and bidi-override characters.

export const SHORT_ID_LENGTH = 8

// C0/C1 controls, line and paragraph separators, and the bidi embedding/override/isolate characters.
const UNSAFE = /[\u0000-\u001F\u007F-\u009F\u2028\u2029\u202A-\u202E\u2066-\u2069]/g
const MAX_LENGTH = 100

/** Text safe to show as a label; "" when nothing printable is left. */
export function safeLabel(name: string | null | undefined): string {
  if (!name) return ""
  const cleaned = name.replace(UNSAFE, "").trim()
  return cleaned.length > MAX_LENGTH ? `${cleaned.slice(0, MAX_LENGTH)}\u2026` : cleaned
}

export const shortId = (id: string): string => id.replace(/-/g, "").slice(0, SHORT_ID_LENGTH)
