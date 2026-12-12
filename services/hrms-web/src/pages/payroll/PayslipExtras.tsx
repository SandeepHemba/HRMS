import { useMutation } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { Badge, type Tone } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { useToast } from '@/components/ui/Toast'
import { downloadRetroReceipt, type PaymentView, type RetroBreakdown, type RetroDay } from '@/lib/api/payroll'
import { fmtDate } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import type { AttendanceSource } from '@/lib/api/types'
import { SourceBadge } from '../shared/AttendanceEntry'

export const KIND_LABEL: Record<string, string> = { REGULAR_RUN: 'Regular payroll run', OFF_CYCLE_RETRO: 'Off-cycle missed salary' }
const label = (s: string) => s.replace(/_/g, ' ').toLowerCase().replace(/^./, (c) => c.toUpperCase())
/** Badge for a payment / adjustment status (PAID, QUEUED_NEXT_RUN, PENDING, VOID, …); local so the global status colours stay untouched. */
export function PayBadge({ status }: { status: string }) {
  const tone: Tone = ({ PAID: 'success', COMPLETED: 'success', SUCCESS: 'success', QUEUED_NEXT_RUN: 'info', PENDING: 'warning', FAILED: 'danger' } as Record<string, Tone>)[status] ?? 'neutral'
  return <Badge tone={tone} dot>{status === 'CANCELLED' ? 'Dismissed' : label(status)}</Badge>
}
const TH = 'px-3 py-2 font-medium whitespace-nowrap'

export function PaymentHistory({ payments }: { payments: PaymentView[] }) {
  if (payments.length === 0) return null
  return (
    <section aria-label="Payment details" data-testid="payment-history" className="mt-5">
      <h3 className="mb-2 text-subtitle font-medium">Payment details</h3>
      <div className="overflow-x-auto rounded border border-line-soft">
        <table className="w-full min-w-[560px] text-left text-small">
          <thead className="border-b border-line-soft bg-black/[0.02] text-caption text-ink-muted">
            <tr><th className={TH}>Payment</th><th className={`${TH} text-right`}>Amount</th><th className={TH}>Mode</th><th className={TH}>Reference / UTR</th><th className={TH}>Paid on</th><th className={TH}>Status</th></tr>
          </thead>
          <tbody>
            {payments.map((p) => (
              <tr key={p.id} className="border-b border-line-soft last:border-0 align-top">
                <td className="px-3 py-2">{KIND_LABEL[p.kind] ?? label(p.kind)}</td>
                <td className="px-3 py-2 text-right tabular-nums">{fmtPaise(p.amount_paise)}</td>
                <td className="px-3 py-2">{label(p.payment_mode)}</td>
                <td className="px-3 py-2 break-all">{p.payment_reference || '—'}</td>
                <td className="px-3 py-2 whitespace-nowrap">{p.paid_on ? fmtDate(p.paid_on) : '—'}</td>
                <td className="px-3 py-2"><PayBadge status={p.status} /></td>
              </tr>))}
          </tbody>
        </table>
      </div>
    </section>
  )
}

export function RetroDaysTable({ days }: { days: RetroDay[] }) {
  if (days.length === 0) return <p className="text-small text-ink-muted">No dates recorded.</p>
  return (
    <div className="overflow-x-auto rounded border border-line-soft">
      <table className="w-full min-w-[740px] text-left text-small">
        <thead className="border-b border-line-soft bg-black/[0.02] text-caption text-ink-muted">
          <tr><th className={TH}>Date</th><th className={TH}>Change</th><th className={TH}>Source</th><th className={TH}>Verified by</th><th className={TH}>Note</th><th className={TH}>Client ref</th></tr>
        </thead>
        <tbody>
          {days.map((d) => (
            <tr key={d.business_date} className="border-b border-line-soft last:border-0 align-top">
              <td className="px-3 py-2 whitespace-nowrap">{fmtDate(d.business_date)}</td>
              <td className="px-3 py-2 whitespace-nowrap">{label(d.old_status)} <span role="img" aria-label="changed to">→</span> <strong>{label(d.new_status)}</strong></td>
              <td className="px-3 py-2"><SourceBadge row={{ source: d.source as AttendanceSource }} /></td>
              <td className="px-3 py-2">{d.verified_by_name || '—'}{d.verified_at && <div className="text-caption text-ink-muted">{fmtDate(d.verified_at)}</div>}</td>
              <td className="px-3 py-2">{d.verification_note || '—'}</td>
              <td className="px-3 py-2 break-all">{d.client_reference || '—'}</td>
            </tr>))}
        </tbody>
      </table>
    </div>
  )
}

const Money = ({ l, v, strong }: { l: string; v: number | null; strong?: boolean }) => (
  <div><div className="text-caption text-ink-muted">{l}</div><div className={`tabular-nums ${strong ? 'text-h6' : 'text-body'}`}>{v === null ? '—' : fmtPaise(v)}</div></div>)

function RetroCard({ r, own }: { r: RetroBreakdown; own: boolean }) {
  const toast = useToast()
  const receipt = useMutation({ mutationFn: () => downloadRetroReceipt(r.adjustment_id, own, `missed-salary-receipt-${r.source_period.replace(' ', '-')}.pdf`), onError: toast.error })
  const included = r.role === 'INCLUDED_IN_THIS_PAYSLIP'
  return (
    <div className="rounded border border-line-soft p-3 sm:p-4" data-testid="retro-breakdown">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <h4 className="font-medium">Missed attendance recovery · {r.source_period}</h4>
          <p className="text-caption text-ink-muted">{included ? 'Paid with this payslip as “Missed Attendance Pay”.'
            : r.settlement === 'REGULAR_RUN' ? `Recovered after the ${r.source_period} payslip and paid with the ${r.applied_period} payroll run${r.payment?.paid_on ? ` on ${fmtDate(r.payment.paid_on)}` : ''}.`
              : `Recovered after the ${r.source_period} payslip, paid separately.`}</p>
        </div>
        <span className="flex flex-wrap items-center gap-2">
          {r.settlement && <Badge tone={r.settlement === 'OFF_CYCLE_RETRO' ? 'info' : 'success'}>{KIND_LABEL[r.settlement]}</Badge>}
          <PayBadge status={r.status} />
        </span>
      </div>
      <div className="mb-3 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        <Money l={`Original net (${r.source_period})`} v={r.original_net_paise} />
        <Money l="Extra gross" v={r.gross_paise} />
        <Money l="Statutory" v={r.statutory_paise} />
        <Money l="TDS" v={r.tds_paise} />
        <Money l="Extra net pay" v={r.net_paise} strong />
        <div><div className="text-caption text-ink-muted">Days recovered</div><div className="tabular-nums">{r.payable_days_delta}</div></div>
      </div>
      <RetroDaysTable days={r.days} />
      {r.payment && <p className="mt-3 text-small text-ink-muted">Paid {r.payment.paid_on ? fmtDate(r.payment.paid_on) : ''} by {label(r.payment.payment_mode)}{r.payment.payment_reference ? ` · ref ${r.payment.payment_reference}` : ''}.</p>}
      {r.settlement === 'OFF_CYCLE_RETRO' && r.status === 'PAID' && (
        <div className="mt-3 flex justify-end"><Button size="sm" variant="outlined" icon={<Download className="size-4" />} loading={receipt.isPending} onClick={() => receipt.mutate()}>Download off-cycle receipt PDF</Button></div>)}
    </div>
  )
}

export function RetroBreakdownPanel({ items, own }: { items: RetroBreakdown[]; own: boolean }) {
  if (items.length === 0) return null
  return (
    <section aria-label="Retroactive attendance recovery" data-testid="retro-section" className="mt-5">
      <h3 className="mb-2 text-subtitle font-medium">Retroactive attendance recovery</h3>
      <div className="space-y-3">{items.map((r) => <RetroCard key={r.adjustment_id + r.role} r={r} own={own} />)}</div>
    </section>
  )
}

/** Everything a payslip shows beyond its lines. Renders nothing for a standard payslip, so those stay exactly as they were. */
export function PayslipExtras({ payments, retro, own }: { payments?: PaymentView[]; retro?: RetroBreakdown[]; own: boolean }) {
  if (!payments?.length && !retro?.length) return null
  return <><RetroBreakdownPanel items={retro ?? []} own={own} /><PaymentHistory payments={payments ?? []} /></>
}
