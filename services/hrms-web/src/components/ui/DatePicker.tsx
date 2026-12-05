import { forwardRef, useId, type InputHTMLAttributes } from 'react'
import { cn } from '@/lib/cn'
import { Chrome, inputBase } from './Input'

interface Props extends Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> {
  label: string
  error?: string
  hint?: string
  /** 'date' (default), 'time' or 'datetime-local'. Browser-native pickers keep keyboard and a11y behaviour intact. */
  kind?: 'date' | 'time' | 'datetime-local'
  wrapperClassName?: string
}

export const DatePicker = forwardRef<HTMLInputElement, Props>(function DatePicker(
  { label, error, hint, kind = 'date', required, wrapperClassName, className, id, ...rest }, ref,
) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <Chrome label={label} error={error} hint={hint} required={required} alwaysFloat htmlFor={fid} wrapperClassName={wrapperClassName}>
      <input ref={ref} id={fid} type={kind} aria-invalid={!!error} className={cn(inputBase, 'pr-2', className)} {...rest} />
    </Chrome>
  )
})
