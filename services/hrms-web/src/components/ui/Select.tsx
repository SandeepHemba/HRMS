import { ChevronDown } from 'lucide-react'
import { forwardRef, useId, type SelectHTMLAttributes } from 'react'
import { cn } from '@/lib/cn'
import { Chrome, inputBase } from './Input'

export interface Option { value: string; label: string; disabled?: boolean }

interface Props extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string
  options: Option[]
  error?: string
  hint?: string
  /** Text of the empty choice; pass null to omit it. */
  placeholder?: string | null
  wrapperClassName?: string
}

export const Select = forwardRef<HTMLSelectElement, Props>(function Select(
  { label, options, error, hint, placeholder = 'Select…', required, wrapperClassName, className, id, ...rest }, ref,
) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <Chrome label={label} error={error} hint={hint} required={required} alwaysFloat htmlFor={fid} wrapperClassName={wrapperClassName}
      endAdornment={<ChevronDown className="pointer-events-none size-5 text-ink-icon" aria-hidden />}>
      <select ref={ref} id={fid} aria-invalid={!!error} className={cn(inputBase, 'appearance-none pr-10', className)} {...rest}>
        {placeholder !== null && <option value="" className="bg-white text-ink">{placeholder}</option>}
        {options.map((o) => <option key={o.value} value={o.value} disabled={o.disabled} className="bg-white text-ink">{o.label}</option>)}
      </select>
    </Chrome>
  )
})
