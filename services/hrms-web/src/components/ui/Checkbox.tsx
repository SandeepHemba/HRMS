import { Check } from 'lucide-react'
import { forwardRef, useId, type InputHTMLAttributes, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

interface Props extends Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> {
  label: ReactNode
  hint?: string
  variant?: 'checkbox' | 'switch'
}

/** One control for both checkboxes and on/off switches (same semantics: a boolean). */
export const Checkbox = forwardRef<HTMLInputElement, Props>(function Checkbox({ label, hint, variant = 'checkbox', className, id, ...rest }, ref) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <label htmlFor={fid} className={cn('inline-flex cursor-pointer select-none items-start gap-2.5', rest.disabled && 'cursor-not-allowed opacity-60', className)}>
      <input ref={ref} id={fid} type="checkbox" role={variant === 'switch' ? 'switch' : undefined} className="peer sr-only" {...rest} />
      {variant === 'switch' ? (
        <span className="relative mt-0.5 h-5 w-9 shrink-0 rounded-full bg-black/30 transition-colors peer-checked:bg-primary-300 peer-focus-visible:ring-2 peer-focus-visible:ring-primary
          after:absolute after:left-0 after:top-[-1px] after:size-[22px] after:rounded-full after:bg-white after:shadow-e1 after:transition-transform after:content-[''] peer-checked:after:translate-x-[14px] peer-checked:after:bg-primary" />
      ) : (
        <span className="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-sm border-2 border-ink-icon text-transparent transition-colors peer-checked:border-primary peer-checked:bg-primary peer-checked:text-white peer-focus-visible:ring-2 peer-focus-visible:ring-primary/50">
          <Check className="size-3.5" strokeWidth={3} aria-hidden />
        </span>
      )}
      <span className="text-body leading-6">{label}{hint && <span className="block text-caption text-ink-muted">{hint}</span>}</span>
    </label>
  )
})
