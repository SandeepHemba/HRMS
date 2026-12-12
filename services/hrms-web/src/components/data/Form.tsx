import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useRef, type ReactNode } from 'react'
import {
  Controller, FormProvider, useForm, useFormContext,
  type DefaultValues, type FieldValues, type Path, type SubmitHandler, type UseFormReturn,
} from 'react-hook-form'
import type { ZodType } from 'zod'
import { ApiError } from '@/lib/api/errors'
import { cn } from '@/lib/cn'
import { Checkbox } from '@/components/ui/Checkbox'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input, Textarea } from '@/components/ui/Input'
import { Select, type Option } from '@/components/ui/Select'
import { Button } from '@/components/ui/Button'
import { useToast } from '@/components/ui/Toast'

export type FieldKind = 'text' | 'email' | 'password' | 'tel' | 'number' | 'textarea' | 'select' | 'date' | 'time' | 'datetime-local' | 'checkbox' | 'switch'

export interface FieldDef<T extends FieldValues> {
  name: Path<T>
  label: string
  kind?: FieldKind
  options?: Option[]
  hint?: string
  placeholder?: string
  required?: boolean
  disabled?: boolean
  /** Earliest and latest choice of a date field. */
  min?: string
  max?: string
  /** Grid span on 2-column layouts. */
  full?: boolean
  maxLength?: number
  autoComplete?: string
  rows?: number
}

/** One field bound to the surrounding <Form>; resolves its own error text. Use it directly for custom layouts. */
export function FormField<T extends FieldValues>({ name, label, kind = 'text', options, hint, placeholder, required, disabled, maxLength, autoComplete, rows, full, min, max }: FieldDef<T>) {
  const { register, control, formState: { errors } } = useFormContext<T>()
  const err = (errors as Record<string, { message?: string } | undefined>)[name]?.message as string | undefined
  const wrap = cn(full && 'sm:col-span-2')
  switch (kind) {
    case 'select':
      return <Select wrapperClassName={wrap} label={label} options={options ?? []} {...(placeholder !== undefined && { placeholder })} error={err} hint={hint} required={required} disabled={disabled} {...register(name)} />
    case 'date': case 'time': case 'datetime-local':
      return <Controller control={control} name={name} render={({ field }) => (
        <DatePicker wrapperClassName={wrap} kind={kind} label={label} error={err} hint={hint} required={required} disabled={disabled} min={min} max={max}
          name={field.name} value={field.value ?? ''} onChange={(e) => field.onChange(e.target.value)} onBlur={field.onBlur} ref={field.ref} />)} />
    case 'textarea':
      return <Textarea wrapperClassName={wrap} label={label} error={err} hint={hint} required={required} disabled={disabled} rows={rows} maxLength={maxLength} {...register(name)} />
    case 'checkbox': case 'switch':
      return (
        <div className={cn('flex min-h-field items-center', wrap)}>
          <Controller control={control} name={name} render={({ field }) => (
            <Checkbox variant={kind === 'switch' ? 'switch' : 'checkbox'} label={label} hint={err ?? hint} disabled={disabled}
              checked={!!field.value} onChange={(e) => field.onChange(e.target.checked)} onBlur={field.onBlur} ref={field.ref} />)} />
        </div>)
    case 'number':
      return <Input wrapperClassName={wrap} type="number" label={label} error={err} hint={hint} required={required} disabled={disabled} {...register(name, { valueAsNumber: true })} />
    default:
      return <Input wrapperClassName={wrap} type={kind} label={label} error={err} hint={hint} required={required} disabled={disabled} maxLength={maxLength} autoComplete={autoComplete} {...register(name)} />
  }
}

/** <form> + react-hook-form context + Zod validation + server-error mapping. */
export function Form<T extends FieldValues>({ form, onSubmit, children, id, className }: {
  form: UseFormReturn<T>; onSubmit: SubmitHandler<T>; children: ReactNode; id?: string; className?: string
}) {
  // A fast double-click fires two submits before the button re-renders as disabled; drop the second.
  const busy = useRef(false)
  const guarded: SubmitHandler<T> = async (values, event) => {
    if (busy.current) return
    busy.current = true
    try { await onSubmit(values, event) } finally { busy.current = false }
  }
  return (
    <FormProvider {...form}>
      <form id={id} noValidate onSubmit={form.handleSubmit(guarded)} className={className}>{children}</form>
    </FormProvider>
  )
}

export function useZodForm<T extends FieldValues>(schema: ZodType<T, any>, defaultValues?: DefaultValues<T>) {
  return useForm<T>({ resolver: zodResolver(schema as never) as never, defaultValues, mode: 'onTouched' })
}

/** Copies per-field server validation messages onto the form; returns true if any were applied. */
export function applyServerErrors<T extends FieldValues>(form: UseFormReturn<T>, e: unknown): boolean {
  if (!(e instanceof ApiError) || e.code !== 'VALIDATION_FAILED') return false
  let applied = false
  for (const [k, v] of Object.entries(e.details)) {
    if (k in form.getValues() || Object.keys(form.formState.defaultValues ?? {}).includes(k)) {
      form.setError(k as Path<T>, { type: 'server', message: v.startsWith(`${k}:`) ? v.slice(k.length + 1).trim() : v })
      applied = true
    }
  }
  return applied
}

interface BuilderProps<T extends FieldValues> {
  schema: ZodType<T, any>
  fields: FieldDef<T>[]
  defaultValues?: DefaultValues<T>
  onSubmit: (v: T, form: UseFormReturn<T>) => Promise<unknown> | unknown
  submitLabel?: string
  onCancel?: () => void
  columns?: 1 | 2
  /** Render only the fields (no buttons); submit with the form `id` from a modal footer. */
  id?: string
  hideActions?: boolean
  submitting?: boolean
}

/** Declarative form: pass a Zod schema and a field list. */
export function FormBuilder<T extends FieldValues>({ schema, fields, defaultValues, onSubmit, submitLabel = 'Save', onCancel, columns = 2, id, hideActions, submitting }: BuilderProps<T>) {
  const form = useZodForm<T>(schema, defaultValues)
  const toast = useToast()
  useEffect(() => { if (defaultValues) form.reset(defaultValues) }, [JSON.stringify(defaultValues)]) // eslint-disable-line react-hooks/exhaustive-deps
  const submit: SubmitHandler<T> = async (v) => {
    try { await onSubmit(v, form) } catch (e) { if (!applyServerErrors(form, e)) toast.error(e) }
  }
  return (
    <Form form={form} onSubmit={submit} id={id}>
      <div className={cn('grid gap-4', columns === 2 && 'sm:grid-cols-2')}>
        {fields.map((f) => <FormField<T> key={f.name} {...f} />)}
      </div>
      {!hideActions && (
        <div className="mt-6 flex justify-end gap-2">
          {onCancel && <Button variant="text" onClick={onCancel}>Cancel</Button>}
          <Button type="submit" loading={submitting ?? form.formState.isSubmitting}>{submitLabel}</Button>
        </div>
      )}
    </Form>
  )
}
