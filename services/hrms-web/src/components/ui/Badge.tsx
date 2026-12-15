import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export type Tone = 'neutral' | 'primary' | 'success' | 'warning' | 'danger' | 'info'
const tones: Record<Tone, string> = {
  neutral: 'bg-black/[0.08] text-ink',
  primary: 'bg-primary-100 text-primary-800',
  success: 'bg-success-soft text-success',
  warning: 'bg-warning-soft text-warning',
  danger: 'bg-danger-soft text-danger',
  info: 'bg-info-soft text-info',
}

export function Badge({ tone = 'neutral', children, className, dot }: { tone?: Tone; children: ReactNode; className?: string; dot?: boolean }) {
  return (
    <span className={cn('inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-0.5 text-caption font-medium', tones[tone], className)}>
      {dot && <span className="size-1.5 rounded-full bg-current" aria-hidden />}
      {children}
    </span>
  )
}

/** Single source of truth for how every status in the product is coloured. */
const STATUS_TONE: Record<string, Tone> = {
  ACTIVE: 'success', APPROVED: 'success', PRESENT: 'success', CHECKED_IN: 'success', PUBLIC: 'info',
  PENDING: 'warning', PENDING_APPROVAL: 'warning', ON_NOTICE: 'warning', HALF_DAY: 'warning', LEAVE: 'info', OPTIONAL: 'neutral',
  REJECTED: 'danger', ABSENT: 'danger', AUTO_ABSENT: 'danger', SUSPENDED: 'danger', EXITED: 'neutral',
  PENDING_SUPERVISOR: 'warning', PENDING_ADMIN: 'warning', DISBURSED: 'info', PARTIALLY_ADJUSTED: 'info', REIMBURSED: 'success', SETTLED: 'success', DEDUCTED: 'success', PREPAID: 'info', SKIPPED: 'neutral',
  CANCELLED: 'neutral', DRAFT: 'neutral', NOT_CHECKED_IN: 'neutral', OPEN: 'success', CLOSED: 'neutral',
  PENDING_SELF: 'warning', PENDING_MANAGER: 'warning', COMPLETED: 'success', IN_PROGRESS: 'info', RESOLVED: 'success', EXPIRED: 'neutral',
  ON_HOLD: 'warning', RELEASED: 'info', PROCESSED: 'info', LOCKED: 'warning', PAID: 'success', PREVIEW: 'neutral',
  SENT: 'success', FAILED: 'danger',
  URGENT: 'danger', HIGH: 'danger', NORMAL: 'neutral', LOW: 'neutral',
}
export function StatusBadge({ status }: { status: string }) {
  return <Badge tone={STATUS_TONE[status] ?? 'neutral'} dot>{status.replace(/_/g, ' ').toLowerCase().replace(/^./, (c) => c.toUpperCase())}</Badge>
}
