import { X } from 'lucide-react'
import { useId, useRef, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { Button } from './Button'
import { Overlay } from './Overlay'

interface Props {
  open: boolean
  onClose: () => void
  title: ReactNode
  children: ReactNode
  /** Footer buttons; use <ModalActions> for the standard Cancel + primary pair. */
  footer?: ReactNode
  size?: 'sm' | 'md' | 'lg'
  dismissible?: boolean
}

const widths = { sm: 'w-[min(92vw,400px)]', md: 'w-[min(92vw,600px)]', lg: 'w-[min(92vw,840px)]' }

export function Modal({ open, onClose, title, children, footer, size = 'md', dismissible = true }: Props) {
  const tid = useId()
  return (
    <Overlay open={open} onClose={onClose} align="center" labelledBy={tid} dismissible={dismissible}>
      <div className={cn('flex max-h-[90dvh] animate-pop-in flex-col rounded bg-surface shadow-e16', widths[size])}>
        <div className="flex items-start justify-between px-4 pb-2 pt-4 sm:px-6 sm:pt-5">
          <h2 id={tid} className="text-h6">{title}</h2>
          {dismissible && <button type="button" aria-label="Close" onClick={onClose} className="-mr-2 -mt-1 rounded-full p-2 text-ink-icon hover:bg-black/5"><X className="size-5" /></button>}
        </div>
        <div className="overflow-y-auto px-4 py-3 sm:px-6">{children}</div>
        {footer && <div className="flex justify-end gap-2 px-4 pb-4 pt-3 sm:px-6">{footer}</div>}
      </div>
    </Overlay>
  )
}

export function ModalActions({ onCancel, submitLabel = 'Save', loading, disabled, onSubmit, form, cancelLabel = 'Cancel' }: {
  onCancel: () => void; submitLabel?: string; loading?: boolean; disabled?: boolean; onSubmit?: () => void; form?: string; cancelLabel?: string
}) {
  // A fast double-click lands before `loading` disables the button; swallow the repeat.
  const last = useRef(0)
  const click = onSubmit ? () => { const now = Date.now(); if (now - last.current < 700) return; last.current = now; onSubmit() } : undefined
  return (
    <>
      <Button variant="text" onClick={onCancel}>{cancelLabel}</Button>
      <Button type={form ? 'submit' : 'button'} form={form} onClick={click} loading={loading} disabled={disabled}>{submitLabel}</Button>
    </>
  )
}
