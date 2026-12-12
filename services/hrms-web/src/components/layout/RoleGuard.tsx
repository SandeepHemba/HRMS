import { Navigate, Outlet, useLocation } from 'react-router-dom'
import type { ReactNode } from 'react'
import { useAuth } from '@/lib/auth/AuthContext'
import { SIGNED_OUT_KEY } from '@/lib/auth/session'
import { ROLE_HOME } from '@/lib/auth/roles'
import type { Role } from '@/lib/api/types'
import { PageLoader } from '@/components/ui/Skeleton'

/** Route guard. Anonymous -> /login; wrong role -> its own home; pending password change / 2FA setup are enforced first. */
export function RoleGuard({ roles, children }: { roles?: Role[]; children?: ReactNode }) {
  const { status, user } = useAuth()
  const loc = useLocation()
  if (status === 'booting') return <PageLoader />
  if (!user) return <Navigate to="/login" replace state={sessionStorage.getItem(SIGNED_OUT_KEY) ? undefined : { from: loc.pathname + loc.search }} />
  if (user.must_change_password && loc.pathname !== '/change-password') return <Navigate to="/change-password" replace />
  if (roles && !roles.includes(user.role)) return <Navigate to={ROLE_HOME[user.role]} replace />
  return children ?? <Outlet />
}

/** Render-time gate for buttons/sections inside a page. */
export function Can({ roles, children, fallback = null }: { roles: Role[]; children: ReactNode; fallback?: ReactNode }) {
  const { user } = useAuth()
  return user && roles.includes(user.role) ? <>{children}</> : <>{fallback}</>
}
