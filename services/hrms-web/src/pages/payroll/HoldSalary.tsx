import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type Run, type RunItem } from '@/lib/api/payroll'
import { fmtPaise } from '@/lib/money'
import { PaymentDialog } from './PaymentDialog'

/** Payout state of one payslip; the reason of a hold shows on hover and to screen readers. */
export function PayoutBadge({ item }: { item: RunItem }) {
  if (item.payout_status === 'ON_HOLD') return <span title={item.hold_reason} aria-label={`On hold: ${item.hold_reason ?? ''}`}><Badge tone="warning" dot>On Hold</Badge></span>
  if (item.payout_status !== 'RELEASED') return null
  const how = item.release_method === 'NEXT_RUN' ? (item.release_paid ? 'Paid with a later run' : 'Goes with the next run') : 'Paid separately'
  return <span title={`${how}. Held for: ${item.hold_reason ?? ''}`} aria-label={`Released: ${how}`}><Badge tone="info" dot>Released</Badge></span>
}

/** Hold before the run is paid; after that, a held salary can only be released. */
export function holdAction(run: Run, item: RunItem): 'Hold Salary' | 'Release Hold' | null {
  if (item.payout_status === 'ON_HOLD') return 'Release Hold'
  return run.status !== 'PAID' && item.payout_status === 'PAYABLE' && item.id ? 'Hold Salary' : null
}

/** The dialog behind Hold Salary / Release Hold, for one employee of a run. */
export function HoldDialog({ run, item, onClose }: { run: Run; item: RunItem; onClose: () => void }) {
  const toast = useToast(); const qc = useQueryClient()
  const [reason, setReason] = useState('')
  const [tried, setTried] = useState(false)
  const [payNow, setPayNow] = useState(false)
  const done = (msg: string) => () => { toast.success(msg); onClose(); void qc.invalidateQueries({ queryKey: ['payroll'] }) }
  const hold = useMutation({ mutationFn: () => payrollApi.holdSalary(run.id, item.id!, reason.trim()), onSuccess: done('Salary put on hold'), onError: toast.error })
  const unhold = useMutation({ mutationFn: () => payrollApi.removeHold(run.id, item.id!), onSuccess: done('Hold removed'), onError: toast.error })
  const release = useMutation({ mutationFn: (b: Parameters<typeof payrollApi.releaseSalary>[2]) => payrollApi.releaseSalary(run.id, item.id!, b),
    onSuccess: (_, b) => done(b.method === 'DIRECT' ? 'Salary released and recorded as paid' : 'Salary will be paid with the next run')(), onError: toast.error })
  const who = `${item.employee_name} · ${item.emp_code}`
  const close = <Button variant="text" onClick={onClose}>Cancel</Button>
  const short = reason.trim().length < 3

  if (item.payout_status !== 'ON_HOLD') return (
    <Modal open onClose={onClose} title="Hold salary" footer={<>{close}<Button loading={hold.isPending} onClick={() => { setTried(true); if (!short) hold.mutate() }}>Hold Salary</Button></>}>
      <p className="mb-3 text-small text-ink-muted">{who}: {fmtPaise(item.net_paise)} stays out of the bank advice until you release it. PF, ESIC, PT and TDS do not change.</p>
      <Input label="Reason" maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} error={tried && short ? 'Give the reason (at least 3 characters)' : undefined} />
    </Modal>
  )
  if (run.status !== 'PAID') return (
    <Modal open onClose={onClose} title="Release hold" footer={<>{close}<Button loading={unhold.isPending} onClick={() => unhold.mutate()}>Release Hold</Button></>}>
      <p className="text-small">{who} was held for: {item.hold_reason}</p>
      <p className="mt-2 text-small text-ink-muted">{fmtPaise(item.net_paise)} will be paid with this run again.</p>
    </Modal>
  )
  if (payNow) return (
    <PaymentDialog title={`Release and pay ${who}`} intro={`${fmtPaise(item.net_paise)} held salary. Enter how it was paid.`} required submitLabel="Release and mark paid"
      loading={release.isPending} onSubmit={(b) => release.mutateAsync({ ...b, method: 'DIRECT' }).catch(() => undefined)} onClose={onClose} />
  )
  return (
    <Modal open onClose={onClose} title="Release hold" footer={<>{close}
      <Button variant="outlined" loading={release.isPending} onClick={() => release.mutate({ method: 'NEXT_RUN' })}>Add to next payroll run</Button>
      <Button onClick={() => setPayNow(true)}>Pay now</Button></>}>
      <p className="text-small">{who} was held for: {item.hold_reason}</p>
      <p className="mt-2 text-small text-ink-muted">This run is already paid, so {fmtPaise(item.net_paise)} is paid on its own now, or added to the next run as "Released Hold Salary".</p>
    </Modal>
  )
}
