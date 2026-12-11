import { useMemo } from 'react'
import { z } from 'zod'
import { FormBuilder, type FieldDef } from '@/components/data/Form'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { PAYMENT_MODES, type PaidInput } from '@/lib/api/payroll'
import { todayIso } from '@/lib/format'

const modeLabel = (m: string) => m.replace(/_/g, ' ').toLowerCase().replace(/^./, (c) => c.toUpperCase()).replace(/\b(neft|rtgs|imps|upi)\b/i, (x) => x.toUpperCase())

const makeSchema = (required: boolean, today: string) => z.object({
  payment_mode: z.string().optional(),
  payment_reference: z.string().trim().max(100, 'At most 100 characters').optional(),
  paid_on: z.string().optional(),
  note: z.string().trim().max(500, 'At most 500 characters').optional(),
}).superRefine((v, ctx) => {
  if (required && !v.payment_mode) ctx.addIssue({ code: 'custom', path: ['payment_mode'], message: 'Choose how it was paid' })
  if (required && !v.payment_reference?.trim()) ctx.addIssue({ code: 'custom', path: ['payment_reference'], message: 'Enter the UTR or reference' })
  if (required && !v.paid_on) ctx.addIssue({ code: 'custom', path: ['paid_on'], message: 'Pick the payment date' })
  if (v.paid_on && v.paid_on > today) ctx.addIssue({ code: 'custom', path: ['paid_on'], message: 'The payment date cannot be in the future' })
})
type F = z.infer<ReturnType<typeof makeSchema>>

/**
 * Payment details of a disbursement. For a regular run every field is optional (blank falls back to a bank transfer dated today);
 * for an off-cycle payout the mode, reference (UTR) and date are mandatory.
 */
export function PaymentDialog({ title, intro, required, submitLabel, loading, onSubmit, onClose }: {
  title: string; intro?: React.ReactNode; required: boolean; submitLabel: string; loading?: boolean; onSubmit: (b: PaidInput) => Promise<unknown> | unknown; onClose: () => void
}) {
  const today = todayIso()
  const schema = useMemo(() => makeSchema(required, today), [required, today])
  const fields: FieldDef<F>[] = [
    { name: 'payment_mode', label: 'Payment mode', kind: 'select', required, options: PAYMENT_MODES.map((m) => ({ value: m, label: modeLabel(m) })), placeholder: required ? 'Select…' : 'Bank transfer (default)' },
    { name: 'paid_on', label: 'Paid on', kind: 'date', required, hint: required ? undefined : 'Defaults to today' },
    { name: 'payment_reference', label: 'Reference / UTR', kind: 'text', required, maxLength: 100, full: true, ...(required ? {} : { hint: 'Defaults to the payroll period' }) },
    { name: 'note', label: 'Note', kind: 'textarea', rows: 2, maxLength: 500, full: true },
  ]
  return (
    <Modal open onClose={onClose} title={title}
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button type="submit" form="payment-form" loading={loading}>{submitLabel}</Button></>}>
      {intro && <p className="mb-3 text-small text-ink-muted">{intro}</p>}
      <FormBuilder<F> id="payment-form" hideActions columns={2} schema={schema} fields={fields} defaultValues={{ payment_mode: '', payment_reference: '', paid_on: required ? today : '', note: '' }}
        onSubmit={(v) => onSubmit(Object.fromEntries(Object.entries(v).filter(([, x]) => typeof x === 'string' && x.trim() !== '')) as PaidInput)} />
    </Modal>
  )
}
