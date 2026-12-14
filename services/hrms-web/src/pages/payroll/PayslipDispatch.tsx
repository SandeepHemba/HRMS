import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Mail, RotateCw } from 'lucide-react'
import { useState } from 'react'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type DispatchItem, type DispatchView } from '@/lib/api/payroll'
import { fmtDateTime } from '@/lib/format'

/** E-mail state of a paid run's payslips; it refreshes itself while mails are going out. */
export function useDispatch(runId: string, paid: boolean) {
  return useQuery({ queryKey: ['payroll', 'dispatch', runId], queryFn: () => payrollApi.dispatchStatus(runId), enabled: paid,
    refetchInterval: (q) => (q.state.data?.sending ? 1500 : false) })
}

export function dispatchLabel(i?: DispatchItem): string {
  if (!i) return ''
  if (i.sending) return 'Sending'
  if (i.status === 'SENT') return `Sent ${fmtDateTime(i.sent_at)}`
  return i.status === 'FAILED' ? `Failed: ${i.error}` : 'Not Sent'
}

export function DispatchBadge({ item }: { item?: DispatchItem }) {
  if (!item) return null
  if (item.sending) return <Badge tone="info" dot>Sending</Badge>
  if (item.status === 'SENT') return <span className="inline-flex flex-col items-start gap-0.5"><Badge tone="success" dot>Sent</Badge><span className="whitespace-nowrap text-caption text-ink-muted">{fmtDateTime(item.sent_at)}</span></span>
  if (item.status === 'FAILED') return <span title={item.error} aria-label={`Failed: ${item.error}`}><Badge tone="danger" dot>Failed</Badge></span>
  const why = item.payout_status === 'ON_HOLD' ? 'Salary on hold' : !item.email ? 'No e-mail address' : ''
  return <span className="inline-flex flex-col items-start gap-0.5"><Badge tone="neutral" dot>Not Sent</Badge>{why && <span className="whitespace-nowrap text-caption text-ink-muted">{why}</span>}</span>
}

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`

/** The send and resend buttons of a paid run, with the confirmation that says who will get a mail. */
export function DispatchActions({ runId, view }: { runId: string; view?: DispatchView }) {
  const toast = useToast(); const qc = useQueryClient()
  const [confirm, setConfirm] = useState<'all' | 'failed' | null>(null)
  const send = useMutation({ mutationFn: () => payrollApi.dispatchPayslips(runId, confirm === 'failed'),
    onSuccess: (v) => { qc.setQueryData(['payroll', 'dispatch', runId], v); setConfirm(null); toast.success('Payslips are being sent'); void qc.invalidateQueries({ queryKey: ['payroll', 'dispatch', runId] }) },
    onError: (e) => { setConfirm(null); toast.error(e) } })
  if (!view) return null
  const count = confirm === 'failed' ? view.failed : view.recipients
  return (<>
    {view.failed > 0 && <Button variant="outlined" icon={<RotateCw className="size-4" />} disabled={!view.configured} onClick={() => setConfirm('failed')}>Resend Failed ({view.failed})</Button>}
    <Button icon={<Mail className="size-4" />} disabled={!view.configured || view.recipients === 0} title={view.configured ? undefined : 'E-mail is not set up on this server'}
      onClick={() => setConfirm('all')}>Send Payslips via Email</Button>
    <Modal open={!!confirm} onClose={() => setConfirm(null)} size="sm" title={confirm === 'failed' ? 'Resend failed payslips?' : 'Send payslips by e-mail?'}
      footer={<ModalActions onCancel={() => setConfirm(null)} submitLabel={`Send ${plural(count, 'e-mail')}`} loading={send.isPending} disabled={count === 0} onSubmit={() => send.mutate()} />}>
      <p className="text-small">{plural(count, 'employee')} will get their payslip as a PDF attachment with a link to My Payslips.</p>
      <ul className="mt-2 list-disc pl-5 text-small text-ink-muted">
        <li>{view.on_hold} on hold, excluded</li>
        {view.sent > 0 && <li>{view.sent} already sent, not sent again</li>}
        {view.no_email > 0 && <li>{view.no_email} without an e-mail address</li>}
      </ul>
    </Modal>
  </>)
}
