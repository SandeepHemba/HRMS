import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

export interface TabDef { id: string; label: ReactNode; content: ReactNode; badge?: ReactNode }

export function Tabs({ tabs, initial, onChange, className }: { tabs: TabDef[]; initial?: string; onChange?: (id: string) => void; className?: string }) {
  const [active, setActive] = useState(initial ?? tabs[0]?.id)
  const cur = tabs.find((t) => t.id === active) ?? tabs[0]
  const move = (dir: number) => {
    const i = tabs.findIndex((t) => t.id === cur?.id)
    const next = tabs[(i + dir + tabs.length) % tabs.length]
    if (next) { setActive(next.id); onChange?.(next.id) }
  }
  return (
    <div className={className}>
      <div role="tablist" className="flex gap-1 overflow-x-auto overflow-y-hidden border-b border-line-soft"
        onKeyDown={(e) => { if (e.key === 'ArrowRight') move(1); if (e.key === 'ArrowLeft') move(-1) }}>
        {tabs.map((t) => (
          <button key={t.id} role="tab" type="button" aria-selected={t.id === cur?.id} tabIndex={t.id === cur?.id ? 0 : -1}
            onClick={() => { setActive(t.id); onChange?.(t.id) }}
            className={cn('-mb-px flex items-center gap-2 whitespace-nowrap border-b-2 px-3 py-2.5 sm:px-4 text-btn uppercase transition-colors',
              t.id === cur?.id ? 'border-primary text-primary' : 'border-transparent text-ink-muted hover:text-ink')}>
            {t.label}{t.badge !== undefined && t.badge !== null && <span className="inline-grid min-w-5 place-items-center rounded-full bg-primary px-1.5 text-[11px] font-medium leading-5 text-white">{t.badge}</span>}
          </button>
        ))}
      </div>
      <div role="tabpanel" className="pt-4">{cur?.content}</div>
    </div>
  )
}
