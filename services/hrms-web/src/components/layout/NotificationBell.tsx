import { useMutation, useQuery } from '@tanstack/react-query'
import { Bell } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { attendanceApi, leaveApi, notificationApi } from '@/lib/api/endpoints'
import type { Notice } from '@/lib/api/types'
import { useAuth } from '@/lib/auth/AuthContext'
import { isApprover } from '@/lib/auth/roles'
import { cn } from '@/lib/cn'
import { fmtDateTime } from '@/lib/format'

/** The bell: the signed-in user's notifications and, for approvers, the queue waiting for them. */
export function NotificationBell() {
  const { user } = useAuth()
  const nav = useNavigate()
  const approver = isApprover(user?.role)
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const regs = useQuery({ queryKey: ['regs', 'PENDING', 'count'], queryFn: () => attendanceApi.regs({ status: 'PENDING' }), enabled: approver, refetchInterval: 60_000 })
  const leave = useQuery({ queryKey: ['leave', 'PENDING', 'count'], queryFn: () => leaveApi.list({ status: 'PENDING' }), enabled: approver, refetchInterval: 60_000 })
  const inbox = useQuery({ queryKey: ['notifications', user?.id], queryFn: notificationApi.inbox, enabled: !!user, refetchInterval: 30_000, refetchOnMount: 'always' })
  const read = useMutation({ mutationFn: (ids?: string[]) => notificationApi.markRead(ids) })
  useEffect(() => {
    if (!open) return
    const down = (e: MouseEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false) }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', down)
    document.addEventListener('keydown', key)
    return () => { document.removeEventListener('mousedown', down); document.removeEventListener('keydown', key) }
  }, [open])

  const pending = (regs.data?.items.length ?? 0) + (leave.data?.items.length ?? 0)
  const unread = inbox.data?.unread ?? 0
  const badge = Math.max(pending, unread)
  const approvals = user?.role === 'COMPANY_ADMIN' ? '/admin/approvals' : '/supervisor/approvals'
  const go = (n: Notice) => {
    setOpen(false)
    if (!n.read_at) read.mutate([n.id])
    if (n.link) nav(n.link)
  }
  return (
    <div ref={root} className="relative">
      <button type="button" aria-label={`Notifications: ${unread} unread${approver ? `, ${pending} pending approvals` : ''}`} aria-expanded={open}
        onClick={() => setOpen((o) => !o)} className="relative grid size-9 place-items-center rounded-full hover:bg-white/15 min-[400px]:size-10">
        <Bell className="size-6" />
        {badge > 0 && <span data-testid="bell-count" className="absolute right-0.5 top-0.5 grid min-w-5 place-items-center rounded-full bg-danger px-1 text-[11.7px] font-medium leading-5">{badge > 99 ? '99+' : badge}</span>}
      </button>
      {open && (
        <div role="dialog" aria-label="Notifications" className="fixed inset-x-2 top-topbar z-[1200] mt-1 animate-pop-in rounded bg-surface text-ink shadow-e8 sm:absolute sm:inset-x-auto sm:right-0 sm:top-full sm:w-96">
          <div className="flex items-center justify-between gap-2 border-b border-line px-4 py-2">
            <span className="text-small font-medium">Notifications</span>
            <button type="button" className="text-caption font-medium text-primary hover:underline disabled:opacity-40" disabled={!unread} onClick={() => read.mutate(undefined)}>Mark all read</button>
          </div>
          {approver && pending > 0 && (
            <button type="button" className="block w-full border-b border-line bg-primary-50 px-4 py-2 text-left text-small font-medium hover:bg-black/5" onClick={() => { setOpen(false); nav(approvals) }}>
              {pending} pending {pending === 1 ? 'approval' : 'approvals'} waiting for you
            </button>)}
          <ul className="max-h-96 overflow-y-auto">
            {(inbox.data?.items ?? []).map((n) => (
              <li key={n.id}>
                <button type="button" onClick={() => go(n)} className={cn('block w-full border-b border-line px-4 py-2 text-left hover:bg-black/5', !n.read_at && 'bg-primary-50')}>
                  <span className={cn('block text-small', !n.read_at && 'font-semibold')}>{n.title}</span>
                  <span className="block break-words text-caption text-ink-muted">{n.body}</span>
                  <span className="block text-caption text-ink-muted">{fmtDateTime(n.created_at)}</span>
                </button>
              </li>))}
            {!inbox.data?.items.length && <li className="px-4 py-6 text-center text-small text-ink-muted">{inbox.isError ? 'Notifications could not be loaded.' : 'Nothing new.'}</li>}
          </ul>
        </div>)}
    </div>
  )
}
