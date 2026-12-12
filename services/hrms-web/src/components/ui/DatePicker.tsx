import { Calendar } from 'lucide-react'
import { forwardRef, useEffect, useId, useImperativeHandle, useRef, useState, type InputHTMLAttributes } from 'react'
import { cn } from '@/lib/cn'
import { fmtDate, parseEntry, showEntry, type EntryKind } from '@/lib/format'
import { Chrome, inputBase } from './Input'

interface Props extends Omit<InputHTMLAttributes<HTMLInputElement>, 'type' | 'value' | 'onChange' | 'defaultValue' | 'min' | 'max'> {
  label: string
  error?: string
  hint?: string
  /** 'date' (default), 'time' or 'datetime-local'. */
  kind?: EntryKind
  wrapperClassName?: string
  /** ISO value: YYYY-MM-DD, HH:MM or YYYY-MM-DDTHH:MM. */
  value?: string
  onChange?: (e: { target: { value: string; name?: string } }) => void
  min?: string
  max?: string
}

const PLACEHOLDER: Record<EntryKind, string> = { date: 'DD-MM-YYYY', time: 'hh:mm AM/PM', 'datetime-local': 'DD-MM-YYYY hh:mm AM/PM' }

/**
 * A date / time field that reads and shows the Indian format whatever the browser's locale is, while its value
 * stays ISO. Dates can also be picked from the browser's calendar.
 */
export const DatePicker = forwardRef<HTMLInputElement, Props>(function DatePicker(
  { label, error, hint, kind = 'date', required, wrapperClassName, className, id, value = '', onChange, onBlur, name, min, max, disabled, ...rest }, ref,
) {
  const auto = useId()
  const fid = id ?? auto
  const input = useRef<HTMLInputElement>(null)
  const picker = useRef<HTMLInputElement>(null)
  useImperativeHandle(ref, () => input.current!)
  const [text, setText] = useState(() => showEntry(kind, value))
  const [bad, setBad] = useState<string>()
  const last = useRef(value)
  useEffect(() => {
    if (value !== last.current) { last.current = value; setText(showEntry(kind, value)); setBad(undefined) }
  }, [value, kind])
  const emit = (iso: string) => { last.current = iso; onChange?.({ target: { value: iso, name } }) }
  const day = (v: string) => v.slice(0, 10)
  const range = (iso: string) => kind === 'time' ? undefined
    : min && day(iso) < day(min) ? `Must be on or after ${fmtDate(day(min))}`
      : max && day(iso) > day(max) ? `Must be on or before ${fmtDate(day(max))}` : undefined
  return (
    <Chrome label={label} error={error ?? bad} hint={hint} required={required} alwaysFloat htmlFor={fid} wrapperClassName={wrapperClassName}
      endAdornment={kind !== 'time' ? <>
        <button type="button" aria-label="Open calendar" disabled={disabled} className="rounded-full p-2 text-ink-icon hover:bg-black/5 disabled:opacity-40"
          onClick={() => picker.current?.showPicker?.()}><Calendar className="size-4" aria-hidden /></button>
        <input ref={picker} type="date" tabIndex={-1} aria-hidden className="pointer-events-none absolute bottom-0 right-2 size-0 opacity-0"
          value={day(value)} min={min && day(min)} max={max && day(max)}
          onChange={(e) => {
            if (!e.target.value) return
            // a picked day keeps the time already typed
            const time = kind === 'datetime-local' ? value.slice(11) || (parseEntry('time', text.slice(11)) ?? '') : ''
            const next = kind === 'date' ? e.target.value : time ? `${e.target.value}T${time}` : ''
            setText(next ? showEntry(kind, next) : `${fmtDate(e.target.value)} `); setBad(undefined); emit(next)
            if (!next) input.current?.focus()
          }} />
      </> : undefined}>
      <input ref={input} id={fid} name={name} type="text" inputMode="text" autoComplete="off" disabled={disabled} placeholder={PLACEHOLDER[kind]}
        aria-invalid={!!(error ?? bad)} data-min={min} data-max={max} className={cn(inputBase, 'placeholder:text-ink-faint', kind !== 'time' && 'w-[calc(100%-2.75rem)] pr-1', kind === 'datetime-local' && 'placeholder:text-small', className)} {...rest} value={text}
        onChange={(e) => {
          const t = e.target.value
          setText(t); setBad(undefined)
          emit(t.trim() === '' ? '' : parseEntry(kind, t) ?? '')
        }}
        onBlur={(e) => {
          if (text.trim()) {
            const iso = parseEntry(kind, text)
            if (iso === null) setBad(`Use ${PLACEHOLDER[kind]}`)
            else { setText(showEntry(kind, iso)); setBad(range(iso)) }
          }
          onBlur?.(e)
        }} />
    </Chrome>
  )
})
