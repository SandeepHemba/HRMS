import type { Session, UserView } from '@/lib/api/types'

// Both tokens are kept in sessionStorage: a reload keeps the user signed in and closing the tab ends
// the session. The access token is kept too so that a reload does not have to rotate the refresh token;
// two quick reloads would otherwise replay a rotated one, which the server treats as theft.
const ACCESS_KEY = 'hrms.access'
const REFRESH_KEY = 'hrms.refresh'
const USER_KEY = 'hrms.user'

let accessToken: string | null = sessionStorage.getItem(ACCESS_KEY)
function keepAccess(token: string | null) {
  accessToken = token
  if (token) sessionStorage.setItem(ACCESS_KEY, token)
  else sessionStorage.removeItem(ACCESS_KEY)
}
const listeners = new Set<() => void>()
const emit = () => listeners.forEach((l) => l())

export const sessionStore = {
  get access() { return accessToken },
  get refresh() { return sessionStorage.getItem(REFRESH_KEY) },
  rawUser: () => sessionStorage.getItem(USER_KEY),
  get user(): UserView | null {
    try { return JSON.parse(sessionStorage.getItem(USER_KEY) ?? 'null') } catch { return null }
  },
  set(s: Pick<Session, 'access_token' | 'refresh_token' | 'user'>) {
    keepAccess(s.access_token)
    sessionStorage.setItem(REFRESH_KEY, s.refresh_token)
    sessionStorage.setItem(USER_KEY, JSON.stringify(s.user))
    emit()
  },
  setAccess(token: string) { keepAccess(token); emit() },
  setUser(u: UserView) { sessionStorage.setItem(USER_KEY, JSON.stringify(u)); emit() },
  setTokens(access: string, refresh: string) { keepAccess(access); sessionStorage.setItem(REFRESH_KEY, refresh); emit() },
  clear() {
    keepAccess(null)
    sessionStorage.removeItem(REFRESH_KEY)
    sessionStorage.removeItem(USER_KEY)
    emit()
  },
  subscribe(l: () => void) { listeners.add(l); return () => { listeners.delete(l) } },
}

/** Cross-cutting events raised by the HTTP layer and handled by the auth provider. */
type AuthEvent = 'logout' | 'password-change-required'
const handlers = new Set<(e: AuthEvent) => void>()
export const authEvents = {
  on(h: (e: AuthEvent) => void) { handlers.add(h); return () => { handlers.delete(h) } },
  emit(e: AuthEvent) { handlers.forEach((h) => h(e)) },
}

/** Set on explicit sign-out so the next sign-in lands on the role home instead of the page that was left. */
export const SIGNED_OUT_KEY = 'hrms.signedOut'
