import { useQuery } from '@tanstack/react-query'
import { Bell, KeyRound, LogOut, Menu, Search } from 'lucide-react'
import { useMemo, useState, type RefObject } from 'react'
import { useNavigate } from 'react-router-dom'
import { attendanceApi, leaveApi } from '@/lib/api/endpoints'
import { useAuth } from '@/lib/auth/AuthContext'
import { isApprover, ROLE_LABEL } from '@/lib/auth/roles'
import { initials } from '@/lib/format'
import { DropdownMenu } from '@/components/ui/DropdownMenu'
import { flatten, type NavItem } from '@/routes/nav'
import { TenantBadge } from './TenantBadge'

function useApprovalCount() {
  const { user } = useAuth()
  const on = isApprover(user?.role)
  const regs = useQuery({ queryKey: ['regs', 'PENDING', 'count'], queryFn: () => attendanceApi.regs({ status: 'PENDING' }), enabled: on, refetchInterval: 60_000 })
  const leave = useQuery({ queryKey: ['leave', 'PENDING', 'count'], queryFn: () => leaveApi.list({ status: 'PENDING' }), enabled: on, refetchInterval: 60_000 })
  return (regs.data?.items.length ?? 0) + (leave.data?.items.length ?? 0)
}

/** Search pill: jumps to any page the current role can open. */
function QuickNav({ items }: { items: NavItem[] }) {
  const [q, setQ] = useState('')
  const nav = useNavigate()
  const hits = useMemo(() => (q.trim() ? flatten(items).filter((i) => i.label.toLowerCase().includes(q.trim().toLowerCase())).slice(0, 6) : []), [q, items])
  return (
    <div className="relative hidden md:block">
      <div className="flex h-9 w-48 items-center gap-2 rounded-full bg-white px-3 text-ink shadow-e1 focus-within:w-64 transition-[width]">
        <Search className="size-5 text-ink-icon" aria-hidden />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search pages…" aria-label="Search pages" className="w-full bg-transparent text-small outline-none placeholder:text-ink-muted"
          onKeyDown={(e) => { if (e.key === 'Enter' && hits[0]) { nav(hits[0].to!); setQ('') } if (e.key === 'Escape') setQ('') }} />
      </div>
      {hits.length > 0 && (
        <ul className="absolute left-0 right-0 top-11 z-50 rounded bg-surface py-1 text-ink shadow-e8">
          {hits.map((h) => <li key={h.to}><button type="button" className="w-full px-4 py-2 text-left text-small hover:bg-black/5" onClick={() => { nav(h.to!); setQ('') }}>{h.label}</button></li>)}
        </ul>)}
    </div>
  )
}

export function Topbar({ onMenu, items, menuRef, drawerOpen }: { onMenu: () => void; items: NavItem[]; menuRef?: RefObject<HTMLButtonElement>; drawerOpen?: boolean }) {
  const { user, logout } = useAuth()
  const nav = useNavigate()
  const pending = useApprovalCount()
  if (!user) return null
  return (
    <header className="fixed inset-x-0 top-0 z-50 flex h-topbar items-center gap-2 bg-primary px-2 text-white shadow-[0_2px_4px_-1px_rgba(0,0,0,.2),0_4px_5px_0_rgba(0,0,0,.14),0_1px_10px_0_rgba(0,0,0,.12)]">
      <button ref={menuRef} type="button" aria-label="Toggle navigation" aria-expanded={drawerOpen} aria-controls="app-nav" onClick={onMenu} className="grid size-10 place-items-center rounded-full hover:bg-white/15"><Menu className="size-6" /></button>
      <div className="flex items-center gap-2 pr-1 max-[359px]:hidden sm:pr-2">
        <span className="grid size-9 place-items-center rounded-lg bg-white text-lg font-bold text-primary" aria-hidden>H</span>
        <span className="hidden text-lg font-semibold sm:block">HRMS</span>
      </div>
      <div className="ml-auto flex min-w-0 items-center gap-1 sm:gap-2">
        <TenantBadge />
        <QuickNav items={items} />
        {isApprover(user.role) && (
          <button type="button" aria-label={`${pending} pending approvals`} onClick={() => nav(user.role === 'COMPANY_ADMIN' ? '/admin/approvals' : '/supervisor/approvals')} className="relative grid size-10 place-items-center rounded-full hover:bg-white/15">
            <Bell className="size-6" />
            {pending > 0 && <span className="absolute right-0.5 top-0.5 grid min-w-5 place-items-center rounded-full bg-danger px-1 text-[11.7px] font-medium leading-5">{pending > 99 ? '99+' : pending}</span>}
          </button>)}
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
