import { Eye, EyeOff } from 'lucide-react'
import { forwardRef, useId, useState, type InputHTMLAttributes, type ReactNode, type TextareaHTMLAttributes } from 'react'
import { cn } from '@/lib/cn'

// Outlined field with a floating label, built like the reference (MUI): the label sits on
// the border and a <legend> carves the notch, so it works on any background colour.
interface FieldChrome {
  label: string
  error?: string
  hint?: string
  required?: boolean
  /** Force the label to its floated position (selects, dates and file pickers always float). */
  alwaysFloat?: boolean
  endAdornment?: ReactNode
  wrapperClassName?: string
}

const floatLabel =
  'peer-focus:-translate-y-[9px] peer-focus:scale-75 peer-focus:text-primary peer-[:not(:placeholder-shown)]:-translate-y-[9px] peer-[:not(:placeholder-shown)]:scale-75'
const openNotch = 'peer-focus:max-w-full peer-focus:px-1 peer-[:not(:placeholder-shown)]:max-w-full peer-[:not(:placeholder-shown)]:px-1'

export function Chrome({ label, error, hint, required, alwaysFloat, htmlFor, children, endAdornment, wrapperClassName, multiline }:
  FieldChrome & { htmlFor: string; children: ReactNode; multiline?: boolean }) {
  return (
    <div className={cn('w-full', wrapperClassName)}>
      <div className={cn('group relative', multiline ? 'min-h-field' : 'h-field')}>
        {children}
        <label
          htmlFor={htmlFor}
          className={cn(
            'pointer-events-none absolute left-0 top-0 max-w-[calc(100%-28px)] origin-top-left translate-x-[14px] translate-y-[16px] truncate text-body text-ink-muted transition-transform duration-200 ease-mui',
            floatLabel,
            alwaysFloat && '-translate-y-[9px] scale-75',
            error && 'text-danger peer-focus:text-danger',
          )}
        >
          {label}{required && ' *'}
        </label>
        <fieldset aria-hidden
          className={cn(
            'pointer-events-none absolute inset-x-0 bottom-0 -top-[5px] m-0 min-w-0 rounded border border-line px-2 transition-colors',
            'group-hover:border-ink peer-focus:border-2 peer-focus:border-primary',
            error && 'border-danger group-hover:border-danger peer-focus:border-danger',
          )}>
          <legend className={cn('invisible h-[11px] max-w-[0.01px] whitespace-nowrap p-0 text-[0.75em] transition-[max-width] duration-100', openNotch, alwaysFloat && 'max-w-full px-1')}>
            <span>{label}{required && ' *'}</span>
          </legend>
        </fieldset>
        {endAdornment && <div className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 [&_button]:pointer-events-auto">{endAdornment}</div>}
      </div>
      {(error || hint) && <p className={cn('mx-3.5 mt-1 text-caption', error ? 'text-danger' : 'text-ink-muted')} role={error ? 'alert' : undefined}>{error ?? hint}</p>}
    </div>
  )
}

export const inputBase =
  'peer h-full w-full rounded bg-transparent px-3.5 text-body text-ink outline-none placeholder:text-transparent disabled:cursor-not-allowed disabled:text-ink-faint'

export type InputProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'size'> & FieldChrome

export const Input = forwardRef<HTMLInputElement, InputProps>(function Input(
  { label, error, hint, alwaysFloat, endAdornment, wrapperClassName, className, id, type = 'text', required, ...rest }, ref,
) {
  const auto = useId()
  const fid = id ?? auto
  const [show, setShow] = useState(false)
  const isPw = type === 'password'
  return (
    <Chrome label={label} error={error} hint={hint} required={required} alwaysFloat={alwaysFloat} htmlFor={fid} wrapperClassName={wrapperClassName}
      endAdornment={isPw ? (
        <button type="button" aria-label={show ? 'Hide password' : 'Show password'} onClick={() => setShow((s) => !s)}
          className="rounded-full p-2 text-ink-icon hover:bg-black/5">
          {show ? <Eye className="size-5" /> : <EyeOff className="size-5" />}
        </button>) : endAdornment}>
      <input ref={ref} id={fid} type={isPw && show ? 'text' : type} placeholder=" " aria-invalid={!!error}
        className={cn(inputBase, (isPw || endAdornment) && 'pr-12', className)} {...rest} />
    </Chrome>
  )
})

export type TextareaProps = TextareaHTMLAttributes<HTMLTextAreaElement> & FieldChrome

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(function Textarea(
  { label, error, hint, alwaysFloat, wrapperClassName, className, id, required, rows = 3, ...rest }, ref,
) {
  const auto = useId()
  const fid = id ?? auto
  return (
    <Chrome label={label} error={error} hint={hint} required={required} alwaysFloat={alwaysFloat} htmlFor={fid} wrapperClassName={wrapperClassName} multiline>
      <textarea ref={ref} id={fid} rows={rows} placeholder=" " aria-invalid={!!error}
        className={cn(inputBase, 'resize-y py-4 leading-6', className)} {...rest} />
    </Chrome>
  )
})
