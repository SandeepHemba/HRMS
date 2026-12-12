import { KeyRound, LogOut, Menu } from 'lucide-react'
import type { RefObject } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth } from '@/lib/auth/AuthContext'
import { ROLE_LABEL } from '@/lib/auth/roles'
import { initials } from '@/lib/format'
import { DropdownMenu } from '@/components/ui/DropdownMenu'
import type { NavItem } from '@/routes/nav'
import { GlobalSearch } from './GlobalSearch'
import { NotificationBell } from './NotificationBell'
import { TenantBadge } from './TenantBadge'

export function Topbar({ onMenu, items, menuRef, drawerOpen }: { onMenu: () => void; items: NavItem[]; menuRef?: RefObject<HTMLButtonElement>; drawerOpen?: boolean }) {
  const { user, logout } = useAuth()
  const nav = useNavigate()
  if (!user) return null
  return (
    <header className="fixed inset-x-0 top-0 z-50 flex h-topbar items-center gap-2 bg-primary px-2 text-white shadow-[0_2px_4px_-1px_rgba(0,0,0,.2),0_4px_5px_0_rgba(0,0,0,.14),0_1px_10px_0_rgba(0,0,0,.12)]">
      <button ref={menuRef} type="button" aria-label="Toggle navigation" aria-expanded={drawerOpen} aria-controls="app-nav" onClick={onMenu} className="grid size-10 place-items-center rounded-full hover:bg-white/15"><Menu className="size-6" /></button>
      <div className="flex shrink-0 items-center gap-2 pr-1 sm:pr-2">
        <span className="grid size-9 place-items-center rounded-lg bg-white text-lg font-bold text-primary" aria-hidden>H</span>
        <span className="hidden text-lg font-semibold sm:block">HRMS</span>
      </div>
      <div className="ml-auto flex min-w-0 items-center gap-1 sm:gap-2" data-testid="topbar-actions">
        <TenantBadge />
        <GlobalSearch items={items} />
        <NotificationBell />
        <DropdownMenu
          trigger={({ toggle }) => (
            <button type="button" aria-label="Account menu" onClick={toggle} className="grid size-8 place-items-center rounded-full bg-white text-sm font-bold text-avatar">{initials(user.full_name)}</button>)}
          heading={<><span className="block text-small font-medium">{user.full_name}</span><span className="block text-caption text-ink-muted">{ROLE_LABEL[user.role]}</span></>}
          items={[
            { label: 'Change password', icon: <KeyRound className="size-4" />, onSelect: () => nav('/change-password') },
            { label: 'Sign out', icon: <LogOut className="size-4" />, onSelect: () => void logout(), danger: true },
          ]} />
      </div>
    </header>
  )
}
