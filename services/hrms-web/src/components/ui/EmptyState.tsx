import { Inbox } from 'lucide-react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/cn'

export function EmptyState({ title = 'Nothing here yet', description, action, icon, className }: {
  title?: string; description?: ReactNode; action?: ReactNode; icon?: ReactNode; className?: string
}) {
  return (
    <div className={cn('flex flex-col items-center justify-center gap-2 px-6 py-12 text-center', className)}>
      <div className="grid size-14 place-items-center rounded-full bg-primary-100 text-primary-700">{icon ?? <Inbox className="size-7" aria-hidden />}</div>
      <h3 className="text-h6">{title}</h3>
      {description && <p className="max-w-md text-small text-ink-muted">{description}</p>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  )
}
