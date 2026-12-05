import { Skeleton } from '@/components/ui/Skeleton'
import { EmptyState } from '@/components/ui/EmptyState'
import type { LeaveBalance } from '@/lib/api/types'
import { cn } from '@/lib/cn'

/** Per-leave-type balance tiles; `compact` stacks them for sidebars. */
export function BalanceCards({ items, loading, compact }: { items?: LeaveBalance[]; loading?: boolean; compact?: boolean }) {
  if (loading) return <div className="grid gap-3 sm:grid-cols-2"><Skeleton className="h-16" /><Skeleton className="h-16" /></div>
  if (!items?.length) return <EmptyState title="No leave types" description="Leave types are created when the company is approved." className="py-6" />
  return (
    <div className={cn('grid gap-3', compact ? 'grid-cols-1' : 'sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4')}>
      {items.map((b) => (
        <div key={b.leave_type_id} className="rounded border border-line p-3">
          <div className="flex items-center justify-between"><span className="text-small font-medium">{b.name}</span><span className="text-caption text-ink-muted">{b.code}</span></div>
          {b.tracked ? (
            <p className="mt-1"><span className="text-h5 font-medium tabular-nums text-primary">{b.balance}</span> <span className="text-small text-ink-muted">days left</span></p>
          ) : <p className="mt-1 text-small text-ink-muted">Not tracked ({b.paid ? 'paid' : 'unpaid'})</p>}
          <p className="mt-1 text-caption text-ink-muted">Taken {b.taken_days} · Pending {b.pending_days}</p>
        </div>))}
    </div>
  )
}
