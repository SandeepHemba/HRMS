import { Loader2 } from 'lucide-react'
import { forwardRef, type ButtonHTMLAttributes, type ReactNode } from 'react'
import { cn } from '@/lib/cn'

export type ButtonVariant = 'contained' | 'outlined' | 'text' | 'danger' | 'grid'
interface Props extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: 'sm' | 'md'
  loading?: boolean
  icon?: ReactNode
  fullWidth?: boolean
}

const variants: Record<ButtonVariant, string> = {
  contained: 'bg-primary text-white shadow-e2 hover:bg-primary-600 hover:shadow-e3 active:shadow-e8 disabled:bg-black/10 disabled:text-ink-faint disabled:shadow-none',
  outlined: 'border border-primary/50 text-primary hover:bg-primary/5 hover:border-primary disabled:border-black/10 disabled:text-ink-faint',
  text: 'text-primary hover:bg-primary/5 disabled:text-ink-faint',
  danger: 'bg-danger text-white shadow-e2 hover:bg-[#b71c1c] disabled:bg-black/10 disabled:text-ink-faint disabled:shadow-none',
  // The compact "ADD" button that sits in the grid header of the reference tables.
  grid: 'bg-primary text-black border border-black rounded-[5px] text-xs font-semibold px-2 py-0.5 hover:bg-primary-600 hover:text-white',
}

export const Button = forwardRef<HTMLButtonElement, Props>(function Button(
  { variant = 'contained', size = 'md', loading, icon, fullWidth, className, children, disabled, type = 'button', ...rest }, ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      className={cn(
        'inline-flex items-center justify-center gap-2 rounded text-btn uppercase transition-all duration-200 ease-mui select-none',
        variant !== 'grid' && (size === 'sm' ? 'px-2.5 py-1 text-xs' : 'px-4 py-1.5'),
        variants[variant],
        fullWidth && 'w-full',
        'disabled:cursor-not-allowed',
        className,
      )}
      {...rest}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : icon}
      {children}
    </button>
  )
})

export function IconButton({ label, className, children, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button type="button" aria-label={label} title={label}
      className={cn('inline-flex size-10 items-center justify-center rounded-full text-ink-icon transition-colors hover:bg-black/5 disabled:opacity-40', className)} {...rest}>
      {children}
    </button>
  )
}
