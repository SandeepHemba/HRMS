import { ArrowRight, History } from 'lucide-react'
import { fmtDateTime, fmtValue } from '@/lib/format'
import { Drawer } from '@/components/ui/Drawer'
import { EmptyState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'

export interface AuditEntry {
  id: string
  action: string
  actor_name?: string
  actor_role?: string
  actor_type?: string
  created_at: string
  reason?: string
  previous?: Record<string, unknown> | null
  new?: Record<string, unknown> | null
}

const show = (v: unknown) => (v === null || v === undefined || v === '' ? '—' : typeof v === 'object' ? JSON.stringify(v, (_, x: unknown) => fmtValue(x)) : String(fmtValue(v)))

/** Slide-over for the immutable audit trail of one record: who, when, and a before/after diff. */
export function AuditDrawer({ open, onClose, title = 'Audit trail', entries, loading }: {
  open: boolean; onClose: () => void; title?: string; entries?: AuditEntry[]; loading?: boolean
}) {
  return (
    <Drawer open={open} onClose={onClose} title={title} subtitle="Entries are append-only and cannot be edited">
      {loading ? <div className="space-y-4">{[0, 1, 2].map((i) => <Skeleton key={i} className="h-20" />)}</div>
        : !entries?.length ? <EmptyState icon={<History className="size-7" />} title="No audit entries" description="Changes to this record will be listed here." />
        : (
          <ol className="relative space-y-5 border-l-2 border-primary-200 pl-5">
            {entries.map((e) => {
              const keys = Array.from(new Set([...Object.keys(e.previous ?? {}), ...Object.keys(e.new ?? {})]))
              return (
                <li key={e.id} className="relative">
                  <span className="absolute -left-[27px] top-1 size-3 rounded-full border-2 border-white bg-primary" aria-hidden />
                  <p className="text-small font-medium">{e.action.replace(/_/g, ' ')}</p>
                  <p className="text-caption text-ink-muted">{e.actor_type === 'SYSTEM' ? 'System' : (e.actor_name ?? 'Unknown')}{e.actor_role && ` · ${e.actor_role.replace(/_/g, ' ').toLowerCase()}`} · {fmtDateTime(e.created_at)}</p>
                  {e.reason && <p className="mt-1 text-small italic text-ink-muted">“{e.reason}”</p>}
                  {keys.length > 0 && (
                    <dl className="mt-2 divide-y divide-line-soft rounded border border-line-soft text-caption">
                      {keys.map((k) => (
                        <div key={k} className="grid grid-cols-[110px_1fr] gap-2 px-2 py-1.5">
                          <dt className="font-medium text-ink-muted">{k.replace(/_/g, ' ')}</dt>
                          <dd className="flex flex-wrap items-center gap-1.5 break-all">
                            <span className="rounded bg-danger-soft px-1 text-danger line-through decoration-danger/40">{show(e.previous?.[k])}</span>
                            <ArrowRight className="size-3 shrink-0 text-ink-faint" aria-hidden />
                            <span className="rounded bg-success-soft px-1 text-success">{show(e.new?.[k])}</span>
                          </dd>
                        </div>))}
                    </dl>)}
                </li>)
            })}
          </ol>)}
    </Drawer>
  )
}
