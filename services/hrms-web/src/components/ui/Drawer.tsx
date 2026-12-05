import { X } from 'lucide-react'
import { useId, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Overlay } from './Overlay'

export function Drawer({ open, onClose, title, subtitle, children, footer, width = 'w-[min(100vw,480px)]' }: {
  open: boolean; onClose: () => void; title: ReactNode; subtitle?: ReactNode; children: ReactNode; footer?: ReactNode; width?: string
}) {
  const tid = useId()
  return (
    <Overlay open={open} onClose={onClose} align="right" labelledBy={tid}>
      <aside className={cn('flex h-full animate-slide-in-right flex-col bg-surface shadow-e16', width)}>
        <header className="flex items-start justify-between border-b border-line-soft bg-primary px-5 py-3 text-white">
          <div>
            <h2 id={tid} className="text-h6">{title}</h2>
            {subtitle && <p className="text-small text-white/80">{subtitle}</p>}
          </div>
          <button type="button" aria-label="Close" onClick={onClose} className="-mr-2 rounded-full p-2 hover:bg-white/15"><X className="size-5" /></button>
        </header>
        <div className="flex-1 overflow-y-auto p-5">{children}</div>
        {footer && <footer className="flex justify-end gap-2 border-t border-line-soft px-5 py-3">{footer}</footer>}
      </aside>
    </Overlay>
  )
}
