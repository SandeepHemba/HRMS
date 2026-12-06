import { Building2 } from 'lucide-react'
import { useAuth } from '@/lib/auth/AuthContext'
import { ROLE_LABEL } from '@/lib/auth/roles'

export function TenantBadge() {
  const { user, companyCode } = useAuth()
  if (!user) return null
  const text = user.role === 'PLATFORM_ADMIN' ? 'Platform' : companyCode ?? 'Company'
  return (
    <div className="flex max-w-[5rem] items-center gap-1.5 rounded-lg bg-white/15 px-1.5 py-1.5 text-xs font-semibold uppercase tracking-wide min-[400px]:max-w-[7.5rem] min-[400px]:px-2 sm:max-w-none sm:px-3" title={`${ROLE_LABEL[user.role]} · ${text}`}>
      <Building2 className="size-4 shrink-0 max-[399px]:hidden" aria-hidden />
      <span className="truncate">{text}</span>
    </div>
  )
}
