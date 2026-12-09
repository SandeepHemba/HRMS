import type { HTMLAttributes, ReactNode } from 'react'
import { cn } from '@/lib/cn'

export function Card({ className, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cn('rounded bg-surface shadow-e1', className)} {...rest} />
}

export function CardHeader({ title, action, subtitle, className }: { title: ReactNode; subtitle?: ReactNode; action?: ReactNode; className?: string }) {
  return (
    <div className={cn('flex flex-wrap items-center justify-between gap-x-3 gap-y-2 border-b border-line-soft px-4 py-3', className)}>
      <div className="min-w-0 flex-1 basis-40">
        <h2 className="break-words text-h6">{title}</h2>
        {subtitle && <p className="text-small text-ink-muted">{subtitle}</p>}
      </div>
      {action}
    </div>
  )
}

export const CardBody = ({ className, ...rest }: HTMLAttributes<HTMLDivElement>) => <div className={cn('p-4', className)} {...rest} />
