import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, ChevronDown, ChevronRight, Download, HandCoins, ListPlus, RefreshCcw, Undo2 } from 'lucide-react'
import { Fragment, useMemo, useState } from 'react'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody } from '@/components/ui/Card'
import { Checkbox } from '@/components/ui/Checkbox'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState } from '@/components/ui/EmptyState'
import { Select } from '@/components/ui/Select'
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { downloadRetroReceipt, payrollApi, type PaidInput, type RetroAdjustment } from '@/lib/api/payroll'
import { fmtDate } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import { PaymentDialog } from './PaymentDialog'
import { PayBadge, RetroDaysTable } from './PayslipExtras'

const FILTERS = [{ value: '', label: 'All' }, { value: 'PENDING', label: 'Pending' }, { value: 'QUEUED_NEXT_RUN', label: 'Queued for next run' }, { value: 'PAID', label: 'Paid' }, { value: 'VOID', label: 'Void' }, { value: 'CANCELLED', label: 'Dismissed' }]
const TH = 'px-3 py-2 font-medium whitespace-nowrap'
const period = (r: RetroAdjustment) => `${['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'][r.source_month - 1]} ${r.source_year}`
const priced = (r: RetroAdjustment) => r.net_paise !== null
const payable = (r: RetroAdjustment) => (r.net_paise ?? 0) > 0
const RECOVERY_HINT = 'Nothing to pay out: a recovery has to be queued into a regular payroll run.'
const whyUnpriced = (e: string) => (e.includes('no payslip') ? 'No payslip in source run' : e.includes('no salary structure') ? 'No salary structure for the month' : 'Cannot be priced')

function Details({ r }: { r: RetroAdjustment }) {
  const d = useQuery({ queryKey: ['payroll', 'retro', r.id], queryFn: () => payrollApi.retroOne(r.id) })
  if (d.isLoading) return <p className="text-small text-ink-muted">Loading recovered dates…</p>
  const days = d.data?.days ?? []
  return (
    <div className="space-y-2" data-testid="retro-days">
      <div className="flex flex-wrap items-center justify-between gap-2"><h4 className="font-medium">Recovered dates · {period(r)}</h4>{r.priced_at && <span className="text-caption text-ink-muted">Priced {fmtDate(r.priced_at)}</span>}</div>
      <RetroDaysTable days={days} />
    </div>
  )
}

export function RetroAdjustmentsPage() {
  const toast = useToast(); const qc = useQueryClient()
  const [status, setStatus] = useState('')
  const [open, setOpen] = useState<Set<string>>(new Set())
  const [sel, setSel] = useState<Set<string>>(new Set())
  const [dismissing, setDismissing] = useState<RetroAdjustment | null>(null)
  const [dialog, setDialog] = useState<null | { kind: 'queue' | 'pay'; ids: string[] }>(null)
  const q = useQuery({ queryKey: ['payroll', 'retro', 'list', status], queryFn: () => payrollApi.retro(status || undefined) })
  const items = q.data?.items ?? []
  const byId = useMemo(() => new Map(items.map((i) => [i.id, i])), [items])
  const done = () => { setDialog(null); setSel(new Set()); void qc.invalidateQueries({ queryKey: ['payroll'] }) }

  const queue = useMutation({ mutationFn: (ids: string[]) => payrollApi.queueRetro(ids), onSuccess: (r) => { toast.success(`${r.items.length} adjustment(s) queued for the next regular run`); done() }, onError: (e) => { toast.error(e); setDialog(null) } })
  const unqueue = useMutation({ mutationFn: (id: string) => payrollApi.unqueueRetro(id), onSuccess: () => { toast.success('Removed from the next run'); void qc.invalidateQueries({ queryKey: ['payroll'] }) }, onError: toast.error })
  const reprice = useMutation({ mutationFn: (id: string) => payrollApi.reprice(id), onSuccess: () => { toast.success('Re-priced'); void qc.invalidateQueries({ queryKey: ['payroll'] }) }, onError: toast.error })
  const pay = useMutation({
    mutationFn: ({ ids, b }: { ids: string[]; b: PaidInput }) => (ids.length === 1 ? payrollApi.payRetro(ids[0]!, b) : payrollApi.payRetroBatch(ids, b)) as Promise<unknown>,
    onSuccess: (_r, v) => { toast.success(`${v.ids.length} off-cycle payout(s) recorded`); done() },
  })
  const dismiss = useMutation({ mutationFn: ({ id, reason }: { id: string; reason: string }) => payrollApi.dismissRetro(id, reason), onSuccess: () => { toast.success('Adjustment dismissed'); setDismissing(null); void qc.invalidateQueries({ queryKey: ['payroll'] }) }, onError: toast.error })
  const receipt = useMutation({ mutationFn: (id: string) => downloadRetroReceipt(id, false), onError: toast.error })

  const toggle = (set: Set<string>, id: string, on: boolean) => { const n = new Set(set); if (on) n.add(id); else n.delete(id); return n }
  const selectable = items.filter((i) => i.status === 'PENDING' && priced(i))
  const chosen = [...sel].filter((id) => byId.get(id)?.status === 'PENDING')
  const total = chosen.reduce((s, id) => s + (byId.get(id)?.net_paise ?? 0), 0)
  const recoveries = chosen.filter((id) => !payable(byId.get(id)!)).length
  const staleCount = items.filter((i) => i.stale && i.status === 'PENDING').length

  return (<>
    <PageHeader title="Missed Salary Adjustments" crumbs={[{ label: 'Payroll' }, { label: 'Missed salary' }]}
      subtitle="Salary recovered for attendance corrected after a payroll run was processed. Include it in the next regular run, or pay it off-cycle."
      actions={<Select label="Status" placeholder={null} value={status} onChange={(e) => { setStatus(e.target.value); setSel(new Set()) }} options={FILTERS} wrapperClassName="w-56" />} />
    {staleCount > 0 && <p role="status" className="mb-3 flex items-start gap-2 rounded border border-warning/40 bg-warning/10 p-3 text-small"><AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden />{staleCount} adjustment(s) changed after they were priced. Re-price them before queuing or paying.</p>}
    {chosen.length > 0 && (
      <div role="region" aria-label="Selected adjustments" className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded border border-primary/30 bg-primary-50 p-3">
        <span className="text-small"><strong>{chosen.length}</strong> selected · net {fmtPaise(total)}</span>
        <span className="flex flex-wrap gap-2">
          <Button size="sm" variant="outlined" icon={<ListPlus className="size-4" />} onClick={() => setDialog({ kind: 'queue', ids: chosen })}>Queue for next run</Button>
          <Button size="sm" icon={<HandCoins className="size-4" />} disabled={recoveries > 0} title={recoveries > 0 ? RECOVERY_HINT : undefined} onClick={() => setDialog({ kind: 'pay', ids: chosen })}>Pay off-cycle</Button>
        </span>
        {recoveries > 0 && <p className="w-full text-caption text-ink-muted">{recoveries} selected item(s) have nothing to pay out. Recoveries are queued into a regular payroll run; unselect them to pay the rest off-cycle.</p>}
      </div>)}
    <Card>
      {q.isLoading ? <PageLoader /> : items.length === 0 ? <EmptyState title="No missed-salary adjustments" description="They appear here when attendance is corrected for a month whose payroll was already processed." /> : (
        <CardBody className="p-0">
          <div className="overflow-x-auto">
            <table className="w-full min-w-[920px] text-left text-small" data-testid="retro-table">
              <thead className="border-b border-line-soft text-caption text-ink-muted">
                <tr>
                  <th className="w-10 px-3 py-2"><Checkbox label={<span className="sr-only">Select all pending</span>} checked={selectable.length > 0 && selectable.every((i) => sel.has(i.id))} onChange={(e) => setSel(e.target.checked ? new Set(selectable.map((i) => i.id)) : new Set())} /></th>
                  <th className={TH}>Employee</th><th className={TH}>Month</th><th className={`${TH} text-right`}>Dates</th><th className={`${TH} text-right`}>Gross</th><th className={`${TH} text-right`}>Statutory</th><th className={`${TH} text-right`}>TDS</th><th className={`${TH} text-right`}>Net</th><th className={TH}>Status</th><th className={TH}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {items.map((r) => {
                  const isOpen = open.has(r.id)
                  return (
                    <Fragment key={r.id}>
                      <tr className="border-b border-line-soft align-top" data-testid="retro-row" data-status={r.status}>
                        <td className="px-3 py-2">{r.status === 'PENDING' && priced(r) && <Checkbox label={<span className="sr-only">Select {r.employee_name}</span>} checked={sel.has(r.id)} onChange={(e) => setSel((s) => toggle(s, r.id, e.target.checked))} />}</td>
                        <td className="px-3 py-2"><button type="button" aria-expanded={isOpen} aria-label={`${isOpen ? 'Hide' : 'Show'} dates for ${r.employee_name}`} onClick={() => setOpen((s) => toggle(s, r.id, !isOpen))} className="flex items-center gap-1 text-left">
                          {isOpen ? <ChevronDown className="size-4 shrink-0" aria-hidden /> : <ChevronRight className="size-4 shrink-0" aria-hidden />}<span><span className="font-medium">{r.employee_name}</span><span className="block text-caption text-ink-muted">{r.emp_code}</span></span></button></td>
                        <td className="px-3 py-2 whitespace-nowrap">{period(r)}</td>
                        <td className="px-3 py-2 text-right tabular-nums">{r.dates_count}<span className="block text-caption text-ink-muted">{r.payable_days_delta} day(s)</span></td>
                        <td className="px-3 py-2 text-right tabular-nums">{fmtPaise(r.gross_paise)}</td>
                        <td className="px-3 py-2 text-right tabular-nums">{fmtPaise(r.statutory_paise)}</td>
                        <td className="px-3 py-2 text-right tabular-nums">{fmtPaise(r.tds_paise)}</td>
                        <td className="px-3 py-2 text-right font-medium tabular-nums">{fmtPaise(r.net_paise)}</td>
                        <td className="px-3 py-2"><div className="flex flex-wrap items-center gap-1"><PayBadge status={r.status} />{r.stale && r.status === 'PENDING' && <Badge tone="warning">Needs re-price</Badge>}{r.disbursement === 'OFF_CYCLE' && r.status === 'PENDING' && <Badge tone="info">Off-cycle requested</Badge>}{r.disbursement && r.status === 'PAID' && <Badge tone="neutral">{r.disbursement === 'OFF_CYCLE' ? 'Off-cycle' : 'Regular run'}</Badge>}{r.held_run_status === 'DRAFT' && r.status === 'QUEUED_NEXT_RUN' && <Badge tone="neutral">In draft run</Badge>}{r.status === 'PENDING' && r.pricing?.error && <Badge tone="danger">{whyUnpriced(r.pricing.error)}</Badge>}</div>
                          {r.status === 'PENDING' && r.pricing?.error && <p className="mt-1 max-w-56 text-caption text-ink-muted">{r.pricing.error}</p>}
                          {r.cancel_reason && <p className="mt-1 max-w-56 text-caption text-ink-muted">{r.cancel_reason}</p>}</td>
                        <td className="px-3 py-2"><div className="flex flex-wrap gap-1">
                          {r.status === 'PENDING' && <>
                            <Button size="sm" variant="text" icon={<RefreshCcw className="size-4" />} loading={reprice.isPending && reprice.variables === r.id} onClick={() => reprice.mutate(r.id)} aria-label={`Re-price ${r.employee_name} ${period(r)}`}>Re-price</Button>
                            <Button size="sm" variant="outlined" disabled={!priced(r) || r.stale} onClick={() => setDialog({ kind: 'queue', ids: [r.id] })} aria-label={`Queue ${r.employee_name} ${period(r)} for the next run`}>Queue</Button>
                            <Button size="sm" disabled={!payable(r) || r.stale} title={priced(r) && !payable(r) ? RECOVERY_HINT : undefined} onClick={() => setDialog({ kind: 'pay', ids: [r.id] })} aria-label={`Pay ${r.employee_name} ${period(r)} off-cycle`}>Pay off-cycle</Button>
                            {priced(r) && !payable(r) && <span className="w-full text-caption text-ink-muted">Recovery: queue it into a payroll run.</span>}
                            {r.pricing?.error && <Button size="sm" variant="text" onClick={() => setDismissing(r)} aria-label={`Dismiss ${r.employee_name} ${period(r)}`}>Dismiss</Button>}</>}
                          {r.status === 'QUEUED_NEXT_RUN' && <Button size="sm" variant="outlined" icon={<Undo2 className="size-4" />} loading={unqueue.isPending && unqueue.variables === r.id} disabled={!!r.held_run_status && r.held_run_status !== 'DRAFT'} title={r.held_run_status && r.held_run_status !== 'DRAFT' ? 'A processed payroll run already includes it' : undefined} onClick={() => unqueue.mutate(r.id)} aria-label={`Unqueue ${r.employee_name} ${period(r)}`}>Unqueue</Button>}
                          {r.status === 'PAID' && r.disbursement === 'OFF_CYCLE' && <Button size="sm" variant="outlined" icon={<Download className="size-4" />} loading={receipt.isPending && receipt.variables === r.id} onClick={() => receipt.mutate(r.id)} aria-label={`Download receipt for ${r.employee_name} ${period(r)}`}>Receipt PDF</Button>}
                        </div></td>
                      </tr>
                      {isOpen && <tr className="border-b border-line-soft bg-black/[0.02]"><td colSpan={10} className="px-3 py-3 sm:px-6"><Details r={r} /></td></tr>}
                    </Fragment>)
                })}
              </tbody>
            </table>
          </div>
        </CardBody>)}
    </Card>

    {dismissing && <ConfirmDialog open title="Dismiss this adjustment?" confirmLabel="Dismiss" reasonLabel="Reason" reasonMin={3} loading={dismiss.isPending} onCancel={() => setDismissing(null)}
      onConfirm={(reason) => dismiss.mutate({ id: dismissing.id, reason })} message={`${dismissing.employee_name}, ${period(dismissing)}: it will not be paid or recovered. The record is kept.`} />}
    {dialog?.kind === 'queue' && <ConfirmDialog open title={`Queue ${dialog.ids.length} adjustment(s) for the next run?`} confirmLabel="Queue" loading={queue.isPending} onCancel={() => setDialog(null)} onConfirm={() => queue.mutate(dialog.ids)}
      message="They are paid as a taxable “Missed Attendance Pay” line in the next regular payroll run for the employee. You can unqueue them until that run is processed." />}
    {dialog?.kind === 'pay' && <PaymentDialog required title={`Pay ${dialog.ids.length} adjustment(s) off-cycle`} submitLabel="Record payout" loading={pay.isPending} onClose={() => setDialog(null)}
      intro={`Records an off-cycle payout of ${fmtPaise(dialog.ids.reduce((s, id) => s + (byId.get(id)?.net_paise ?? 0), 0))}${dialog.ids.length > 1 ? `, with the same mode, UTR and date for all ${dialog.ids.length}` : ` to ${byId.get(dialog.ids[0]!)?.employee_name ?? 'the employee'}`}. PF, ESI, PT and TDS are already deducted.`}
      onSubmit={(b) => pay.mutateAsync({ ids: dialog.ids, b })} />}
  </>)
}
