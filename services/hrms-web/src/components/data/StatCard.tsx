import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Card } from '@/components/ui/Card'
import { Skeleton } from '@/components/ui/Skeleton'

export function StatCard({ label, value, icon, hint, tone = 'primary', loading, onClick }: {
  label: string; value: ReactNode; icon?: ReactNode; hint?: ReactNode; tone?: 'primary' | 'success' | 'warning' | 'danger' | 'info'; loading?: boolean; onClick?: () => void
}) {
  const bg = { primary: 'bg-primary text-white', success: 'bg-success text-white', warning: 'bg-warning text-white', danger: 'bg-danger text-white', info: 'bg-info text-white' }[tone]
  const Tag = onClick ? 'button' : 'div'
  return (
    <Card className={cn('relative overflow-visible', onClick && 'transition-shadow hover:shadow-e3')}>
      <Tag onClick={onClick} className="flex w-full items-start justify-between gap-3 p-4 text-left">
        <div className="min-w-0">
          <p className="text-small text-ink-muted">{label}</p>
          {loading ? <Skeleton className="mt-2 h-8 w-16" /> : <p className="mt-1 text-h5 font-medium tabular-nums">{value}</p>}
          {hint && <p className="mt-1 text-caption text-ink-muted">{hint}</p>}
        </div>
        {icon && <div className={cn('-mt-7 grid size-14 shrink-0 place-items-center rounded shadow-e2', bg)}>{icon}</div>}
      </Tag>
    </Card>
  )
}
