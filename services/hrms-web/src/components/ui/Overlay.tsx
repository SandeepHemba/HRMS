import { useEffect, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'

/** Open overlays, innermost last: only the top one reacts to Escape and Tab (a modal opened from a drawer must not close the drawer too). */
const stack: object[] = []

/** Shared behaviour of Modal and Drawer: portal, scrim, Escape, scroll lock, focus in / focus restore, Tab trap. */
export function Overlay({ open, onClose, children, align, labelledBy, dismissible = true }: {
  open: boolean; onClose: () => void; children: ReactNode; align: 'center' | 'right'; labelledBy?: string; dismissible?: boolean
}) {
  const panel = useRef<HTMLDivElement>(null)
  // Callers pass inline arrows; keep the latest in a ref so re-renders never re-run the focus effect (which stole focus from open selects).
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => {
    if (!open) return
    const token = {}
    stack.push(token)
    const prev = document.activeElement as HTMLElement | null
    const overflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    const focusables = () => Array.from(panel.current?.querySelectorAll<HTMLElement>('a[href],button:not([disabled]),input:not([disabled]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])') ?? [])
    ;(focusables().find((e) => e.dataset.autofocus !== undefined) ?? focusables()[0] ?? panel.current)?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (stack[stack.length - 1] !== token) return
      if (e.key === 'Escape' && dismissible) { e.stopPropagation(); close.current() }
      if (e.key === 'Tab') {
        const f = focusables()
        if (!f.length) return
        const first = f[0]!, last = f[f.length - 1]!
        if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus() }
        else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus() }
      }
    }
    document.addEventListener('keydown', onKey)
    return () => { stack.splice(stack.indexOf(token), 1); document.removeEventListener('keydown', onKey); document.body.style.overflow = overflow; prev?.focus?.() }
  }, [open, dismissible])

  if (!open) return null
  return createPortal(
    <div className={`fixed inset-0 z-[1300] flex ${align === 'center' ? 'items-center justify-center p-4' : 'justify-end'}`}>
      <div className="absolute inset-0 animate-fade-in bg-black/50" onClick={dismissible ? onClose : undefined} aria-hidden />
      <div ref={panel} role="dialog" aria-modal="true" aria-labelledby={labelledBy} tabIndex={-1} className="relative flex max-h-full outline-none">
        {children}
      </div>
    </div>,
    document.body,
  )
}
