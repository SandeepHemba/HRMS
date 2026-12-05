import { createContext, useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { refreshSession } from '@/lib/api/client'
import { authApi } from '@/lib/api/endpoints'
import type { LoginInput, Session, UserView } from '@/lib/api/types'
import { authEvents, SIGNED_OUT_KEY, sessionStore } from './session'

type Status = 'booting' | 'anonymous' | 'authenticated'
interface AuthCtx {
  status: Status
  user: UserView | null
  /** Company code typed at sign-in; shown in the top bar. */
  companyCode: string | null
  login: (i: LoginInput) => Promise<Session>
  logout: () => Promise<void>
  /** Re-reads /auth/me, e.g. after enabling 2FA. */
  refreshUser: () => Promise<void>
}

const Ctx = createContext<AuthCtx | null>(null)
const COMPANY_KEY = 'hrms.company'

export function AuthProvider({ children }: { children: ReactNode }) {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const rawUser = useSyncExternalStore(sessionStore.subscribe, sessionStore.rawUser)
  const user = useMemo<UserView | null>(() => (rawUser ? (JSON.parse(rawUser) as UserView) : null), [rawUser])
  const [booting, setBooting] = useState(() => !!sessionStore.refresh && !sessionStore.access)

  // A page reload loses the in-memory access token; restore it from the refresh token once.
  useEffect(() => {
    if (!booting) return
    void refreshSession().then((ok) => { if (!ok) sessionStore.clear() }).finally(() => setBooting(false))
  }, [booting])

  useEffect(() => authEvents.on((e) => {
    if (e === 'logout') { qc.clear(); navigate('/login', { replace: true }) }
    // A late 403 from a request sent before the password was changed must not bounce a fresh session back.
    if (e === 'password-change-required' && sessionStore.user?.must_change_password) navigate('/change-password', { replace: true })
  }), [navigate, qc])

  const login = useCallback(async (i: LoginInput) => {
    const s = await authApi.login(i)
    sessionStore.set(s)
    sessionStorage.removeItem(SIGNED_OUT_KEY)
    if (i.company_code) sessionStorage.setItem(COMPANY_KEY, i.company_code.toUpperCase())
    else sessionStorage.removeItem(COMPANY_KEY)
    return s
  }, [])

  const logout = useCallback(async () => {
    try { await authApi.logout() } catch { /* the session is dropped locally either way */ }
    // Explicit sign-out: the next sign-in should land on the role home, not on the page we are leaving.
    sessionStorage.setItem(SIGNED_OUT_KEY, '1')
    navigate('/login', { replace: true })
    sessionStore.clear()
    sessionStorage.removeItem(COMPANY_KEY)
    qc.clear()
  }, [navigate, qc])

  const refreshUser = useCallback(async () => { sessionStore.setUser(await authApi.me()) }, [])

  const value = useMemo<AuthCtx>(() => ({
    status: booting ? 'booting' : user ? 'authenticated' : 'anonymous',
    user: user || null,
    companyCode: sessionStorage.getItem(COMPANY_KEY),
    login, logout, refreshUser,
  }), [booting, user, login, logout, refreshUser])

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export function useAuth(): AuthCtx {
  const v = useContext(Ctx)
  if (!v) throw new Error('useAuth must be used inside <AuthProvider>')
  return v
}
