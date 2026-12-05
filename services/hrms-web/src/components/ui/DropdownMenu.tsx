import { useEffect, useRef, useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

export interface MenuItem { label: ReactNode; onSelect: () => void; icon?: ReactNode; danger?: boolean; disabled?: boolean }

export function DropdownMenu({ trigger, items, align = 'right', className, heading }: {
  trigger: (p: { open: boolean; toggle: () => void }) => ReactNode; items: MenuItem[]; align?: 'left' | 'right'; className?: string; heading?: ReactNode
}) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const down = (e: MouseEvent) => { if (!root.current?.contains(e.target as Node)) setOpen(false) }
    const key = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false) }
    document.addEventListener('mousedown', down)
    document.addEventListener('keydown', key)
    return () => { document.removeEventListener('mousedown', down); document.removeEventListener('keydown', key) }
  }, [open])
  return (
    <div ref={root} className={cn('relative inline-block', className)}>
      {trigger({ open, toggle: () => setOpen((o) => !o) })}
      {open && (
        <ul role="menu" className={cn('absolute z-[1200] mt-1 min-w-44 max-w-[calc(100vw-1rem)] animate-pop-in rounded bg-surface py-1 text-ink shadow-e8', align === 'right' ? 'right-0 origin-top-right' : 'left-0 origin-top-left')}>
          {heading && <li role="presentation" className="border-b border-line px-4 pb-2 pt-1">{heading}</li>}
          {items.map((it, i) => (
            <li key={i} role="none">
              <button role="menuitem" type="button" disabled={it.disabled}
                onClick={() => { setOpen(false); it.onSelect() }}
                className={cn('flex w-full items-center gap-3 px-4 py-2 text-left text-body hover:bg-black/5 disabled:opacity-40', it.danger && 'text-danger')}>
                {it.icon}{it.label}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
