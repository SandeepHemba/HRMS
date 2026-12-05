import { Eye } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { PresignedFileViewer } from '@/components/data/PresignedFileViewer'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { financeApi, type Claim, type ClaimLine, type Installment } from '@/lib/api/finance'
import { monthLabel, fmtPaise, rupeesToPaise } from '@/lib/money'
import { fmtDate } from '@/lib/format'

export const FIN_STATUSES = ['PENDING_SUPERVISOR', 'PENDING_ADMIN', 'APPROVED', 'DISBURSED', 'CLOSED', 'REJECTED']
export const label = (s: string) => s.replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase())
export const pctBps = (bps: number) => `${(bps / 100).toFixed(bps % 100 === 0 ? 0 : 2)}%`

/** A rupee field that reports integer paise (or NaN while empty/invalid). */
export function RupeeInput({ label: l, value, onChange, error, hint, required }: { label: string; value: string; onChange: (v: string, paise: number) => void; error?: string; hint?: string; required?: boolean }) {
  return <Input label={l} inputMode="decimal" value={value} required={required} error={error} hint={hint} onChange={(e) => onChange(e.target.value, rupeesToPaise(e.target.value))} />
}

export function KV({ k, children }: { k: string; children: ReactNode }) {
  return <div className="min-w-0"><dt className="text-caption text-ink-muted">{k}</dt><dd className="break-words text-small">{children ?? '—'}</dd></div>
}

/** Approve/reject with notes; rejecting requires a reason. */
export function ReviewDialog({ open, title, approveLabel = 'Approve', onClose, onSubmit, loading, extra }: {
  open: boolean; title: string; approveLabel?: string; onClose: () => void; loading?: boolean; extra?: ReactNode
  onSubmit: (approve: boolean, notes: string) => void
}) {
  const [notes, setNotes] = useState('')
  return (
    <Modal open={open} onClose={onClose} title={title}
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button>
        <Button variant="danger" loading={loading} disabled={!notes.trim()} onClick={() => onSubmit(false, notes.trim())}>Reject</Button>
        <Button loading={loading} onClick={() => onSubmit(true, notes.trim())}>{approveLabel}</Button></>}>
      <div className="space-y-4">{extra}<Textarea label="Notes" rows={3} value={notes} onChange={(e) => setNotes(e.target.value)} hint="Required when rejecting" /></div>
    </Modal>
  )
}

export function TextPrompt({ open, title, field, hint, submitLabel = 'Save', onClose, onSubmit, loading }: {
  open: boolean; title: string; field: string; hint?: string; submitLabel?: string; onClose: () => void; loading?: boolean; onSubmit: (v: string) => void
}) {
  const [v, setV] = useState('')
  return (
    <Modal open={open} onClose={onClose} title={title} size="sm" footer={<ModalActions onCancel={onClose} submitLabel={submitLabel} loading={loading} disabled={!v.trim()} onSubmit={() => onSubmit(v.trim())} />}>
      <Input label={field} value={v} hint={hint} onChange={(e) => setV(e.target.value)} data-autofocus />
    </Modal>
  )
}

export function ScheduleTable({ rows, onSkip }: { rows: Installment[]; onSkip?: (no: number) => void }) {
  if (!rows.length) return <p className="text-small text-ink-muted">The schedule is created when the loan is disbursed.</p>
  return (
    <div className="overflow-x-auto rounded border border-line-soft">
      <table className="w-full min-w-[420px] text-small">
        <caption className="sr-only">EMI schedule</caption>
        <thead className="bg-surface-alt text-left text-caption text-ink-muted"><tr><th className="p-2">#</th><th className="p-2">Due</th><th className="p-2 text-right">Principal</th><th className="p-2 text-right">Interest</th><th className="p-2 text-right">EMI</th><th className="p-2">Status</th>{onSkip && <th className="p-2"><span className="sr-only">Actions</span></th>}</tr></thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.installment_no} className="border-t border-line-soft/60">
              <td className="p-2">{r.installment_no}</td><td className="p-2 whitespace-nowrap">{monthLabel(r.due_month, r.due_year)}</td>
              <td className="p-2 text-right tabular-nums">{fmtPaise(r.principal_component_paise)}</td><td className="p-2 text-right tabular-nums">{fmtPaise(r.interest_component_paise)}</td>
              <td className="p-2 text-right tabular-nums">{fmtPaise(r.emi_paise)}</td><td className="p-2"><StatusBadge status={r.status} /></td>
              {onSkip && <td className="p-2 text-right">{r.status === 'PENDING' && <Button size="sm" variant="text" onClick={() => onSkip(r.installment_no)}>Skip</Button>}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function ReceiptLink({ line, scope }: { line: ClaimLine; scope: 'admin' | 'team' | 'mine' }) {
  if (!line.has_receipt) return <span className="text-caption text-ink-muted">No receipt</span>
  return <PresignedFileViewer queryKey={['finance', 'receipt', line.id]} fetchUrl={() => financeApi.receipt(scope, line.id)} title={line.receipt_filename ?? 'Receipt'} label="Receipt" />
}

/** Claim lines with receipts; `editable` lets a reviewer lower the approved amount per line. */
export function ClaimLines({ claim, scope, approved, onApproved }: { claim: Claim; scope: 'admin' | 'team' | 'mine'; approved?: Record<string, string>; onApproved?: (id: string, v: string) => void }) {
  return (
    <div className="overflow-x-auto rounded border border-line-soft">
      <table className="w-full min-w-[460px] text-small">
        <caption className="sr-only">Claim lines</caption>
        <thead className="bg-surface-alt text-left text-caption text-ink-muted"><tr><th className="p-2">Date</th><th className="p-2">Head</th><th className="p-2 text-right">Claimed</th><th className="p-2 text-right">Approved</th><th className="p-2">Receipt</th></tr></thead>
        <tbody>
          {(claim.lines ?? []).map((l) => (
            <tr key={l.id} className="border-t border-line-soft/60 align-top">
              <td className="p-2 whitespace-nowrap">{fmtDate(l.expense_date)}</td>
              <td className="p-2">{l.head_name}{l.distance_km ? <span className="block text-caption text-ink-muted">{l.distance_km} km</span> : null}{l.description && <span className="block text-caption text-ink-muted">{l.description}</span>}</td>
              <td className="p-2 text-right tabular-nums">{fmtPaise(l.claimed_paise)}</td>
              <td className="p-2 text-right tabular-nums">
                {onApproved ? <input aria-label={`Approved amount for ${l.head_name}`} inputMode="decimal" className="w-24 rounded border border-line px-2 py-1 text-right" value={approved?.[l.id] ?? ''} onChange={(e) => onApproved(l.id, e.target.value)} /> : fmtPaise(l.approved_paise)}
              </td>
              <td className="p-2"><ReceiptLink line={l} scope={scope} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function ViewButton({ onClick, name }: { onClick: () => void; name: string }) {
  return <IconButton label={`View ${name}`} onClick={onClick}><Eye className="size-4" /></IconButton>
}
