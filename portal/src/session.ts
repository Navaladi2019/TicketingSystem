// The session is an HttpOnly cookie, which script can't read. This remembers only that this browser was signed
// in at this address, so that a 401 says "Your session has ended" and a first visit doesn't. It is not a token.
const KEY = "nava.portal.signed-in"

export const wasSignedIn = (): boolean => read() !== null
/** A guest's ended session asks for the ticket code again, not for a sign-in. */
export const wasGuest = (): boolean => read() === "guest"
export const rememberSignIn = (guest = false) => write(() => window.localStorage.setItem(KEY, guest ? "guest" : "1"))
export const forgetSignIn = () => write(() => window.localStorage.removeItem(KEY))

function read(): string | null {
  try {
    return window.localStorage.getItem(KEY)
  } catch {
    return null
  }
}

function write(f: () => void) {
  try {
    f()
  } catch {
    // Storage blocked: only the notice is lost.
  }
}
