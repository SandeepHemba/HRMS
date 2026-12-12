import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { DatePicker } from '@/components/ui/DatePicker'
import { Drawer } from '@/components/ui/Drawer'
import { Input } from '@/components/ui/Input'
import { Checkbox } from '@/components/ui/Checkbox'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { financeApi, type Loan } from '@/lib/api/finance'
import { fmtDate, todayIso } from '@/lib/format'
import { fmtPaise, MONTHS } from '@/lib/money'
import { FIN_STATUSES, KV, ReviewDialog, RupeeInput, ScheduleTable, TextPrompt, ViewButton, label, pctBps } from './shared'

export function LoanSummary({ l }: { l: Loan }) {
  return (
    <dl className="grid grid-cols-2 gap-3">
      <KV k="Employee">{l.employee_name} ({l.emp_code})</KV><KV k="Status"><StatusBadge status={l.status} /></KV>
      <KV k="Type">{l.head_name}</KV><KV k="Interest">{pctBps(l.interest_rate_bps)} {label(l.interest_method)}</KV>
      <KV k="Requested">{fmtPaise(l.requested_paise)}</KV><KV k="Approved principal">{fmtPaise(l.principal_paise)}</KV>
      <KV k="Tenure">{l.tenure_months} months</KV><KV k="EMI">{fmtPaise(l.emi_amount_paise)}</KV>
      <KV k="Total payable">{fmtPaise(l.total_payable_paise)}</KV><KV k="Outstanding">{fmtPaise(l.outstanding_paise)}</KV>
      <KV k="Disbursed">{l.disbursement_date ? fmtDate(l.disbursement_date) : '—'}</KV>
      <KV k="Deductions start">{l.start_deduction_month ? `${MONTHS[l.start_deduction_month - 1]} ${l.start_deduction_year}` : '—'}</KV>
      <div className="col-span-2"><KV k="Reason">{l.reason}</KV></div>
      {l.supervisor_notes && <div className="col-span-2"><KV k="Supervisor notes">{l.supervisor_notes}</KV></div>}
      {l.admin_notes && <div className="col-span-2"><KV k="Admin notes">{l.admin_notes}</KV></div>}
    </dl>
  )
}

export function LoanQueuePage() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('')
  const [sel, setSel] = useState<string | null>(null)
  const [dlg, setDlg] = useState<'decide' | 'disburse' | 'prepay' | 'skip' | null>(null)
  const [skipNo, setSkipNo] = useState(0)
  const now = new Date()
  const [dis, setDis] = useState({ date: todayIso(), month: String(now.getMonth() + 2 > 12 ? 1 : now.getMonth() + 2), year: String(now.getMonth() + 2 > 12 ? now.getFullYear() + 1 : now.getFullYear()) })
  const [pp, setPp] = useState({ amount: '', foreclose: false })
  const [adj, setAdj] = useState({ principal: '', tenure: '' })
  const list = useQuery({ queryKey: ['fin', 'loans', 'admin', status], queryFn: () => financeApi.loans('admin', status || undefined) })
  const one = useQuery({ queryKey: ['fin', 'loan', 'admin', sel], queryFn: () => financeApi.loan('admin', sel!), enabled: !!sel })
  const done = (msg: string) => { toast.success(msg); setDlg(null); void qc.invalidateQueries({ queryKey: ['fin'] }) }
  const decide = useMutation({ mutationFn: (v: { approve: boolean; notes: string }) => financeApi.decideLoan(sel!, { approve: v.approve, notes: v.notes,
    principal_paise: adj.principal ? Math.round(Number(adj.principal) * 100) : undefined, tenure_months: adj.tenure ? Number(adj.tenure) : undefined }), onSuccess: (l) => done(l.status === 'REJECTED' ? 'Rejected' : 'Approved'), onError: toast.error })
  const disburse = useMutation({ mutationFn: () => financeApi.disburse(sel!, { disbursement_date: dis.date, start_deduction_month: Number(dis.month), start_deduction_year: Number(dis.year) }), onSuccess: () => done('Disbursed; EMI schedule created'), onError: toast.error })
  const prepay = useMutation({ mutationFn: () => financeApi.prepay(sel!, pp.foreclose ? { foreclose: true } : { amount_paise: Math.round(Number(pp.amount) * 100) }), onSuccess: () => done('Prepayment recorded'), onError: toast.error })
  const skip = useMutation({ mutationFn: (reason: string) => financeApi.skip(sel!, skipNo, reason), onSuccess: () => done('Instalment skipped; tenure extended'), onError: toast.error })

  const cols: ColumnDef<Loan, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'head_name', header: 'Type' },
    { accessorKey: 'principal_paise', header: 'Amount', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Loan) => r.principal_paise / 100 } },
    { accessorKey: 'tenure_months', header: 'Months' },
    { accessorKey: 'outstanding_paise', header: 'Outstanding', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Loan) => r.outstanding_paise / 100 } },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const l = one.data
  const act = l && (
    <>
      {(l.status === 'PENDING_ADMIN' || l.status === 'PENDING_SUPERVISOR') && <Button onClick={() => { setAdj({ principal: '', tenure: '' }); setDlg('decide') }}>Review</Button>}
      {l.status === 'APPROVED' && <Button onClick={() => setDlg('disburse')}>Disburse</Button>}
      {l.status === 'DISBURSED' && <Button variant="outlined" onClick={() => { setPp({ amount: '', foreclose: false }); setDlg('prepay') }}>Prepay / foreclose</Button>}
    </>
  )
  return (<>
    <PageHeader title="Loans & Advances" crumbs={[{ label: 'Finance' }]} subtitle="Approve, disburse and manage EMI recovery. Payroll deducts loan instalments as Loan Recovery and salary advances as Advance Recovery." />
    <DataTable<Loan> columns={cols} data={list.data?.items ?? []} loading={list.isLoading} getRowId={(r) => r.id} exportName="Loans" emptyTitle="No loans or advances"
      toolbar={<Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-52" value={status} onChange={(e) => setStatus(e.target.value)} options={FIN_STATUSES.map((s) => ({ value: s, label: label(s) }))} />}
      rowActions={(r) => <ViewButton name={r.employee_name} onClick={() => setSel(r.id)} />} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={l ? `${l.head_name} · ${l.employee_name}` : 'Loan'} width="w-[min(100vw,640px)]" footer={act}>
      {l && <div className="space-y-5"><LoanSummary l={l} /><div><h3 className="mb-2 text-small font-medium">EMI schedule</h3>
        <ScheduleTable rows={l.schedule ?? []} onSkip={l.status === 'DISBURSED' ? (n) => { setSkipNo(n); setDlg('skip') } : undefined} /></div></div>}
    </Drawer>
    <ReviewDialog open={dlg === 'decide'} title="Approve or reject" onClose={() => setDlg(null)} loading={decide.isPending} onSubmit={(approve, notes) => decide.mutate({ approve, notes })}
      extra={<div className="grid gap-4 sm:grid-cols-2"><RupeeInput label="Approve a different amount (₹)" value={adj.principal} onChange={(v) => setAdj({ ...adj, principal: v })} hint="Optional" /><Input label="Different tenure (months)" type="number" min={1} value={adj.tenure} onChange={(e) => setAdj({ ...adj, tenure: e.target.value })} hint="Optional" /></div>} />
    <Modal open={dlg === 'disburse'} onClose={() => setDlg(null)} title="Disburse" size="sm" footer={<ModalActions onCancel={() => setDlg(null)} submitLabel="Disburse" loading={disburse.isPending} onSubmit={() => disburse.mutate()} />}>
      <div className="space-y-4"><DatePicker label="Disbursement date" value={dis.date} onChange={(e) => setDis({ ...dis, date: e.target.value })} />
        <div className="grid grid-cols-2 gap-4"><Select label="First deduction month" placeholder={null} value={dis.month} onChange={(e) => setDis({ ...dis, month: e.target.value })} options={MONTHS.map((m, i) => ({ value: String(i + 1), label: m }))} />
          <Input label="Year" type="number" value={dis.year} onChange={(e) => setDis({ ...dis, year: e.target.value })} /></div></div>
    </Modal>
    <Modal open={dlg === 'prepay'} onClose={() => setDlg(null)} title="Prepay or foreclose" size="sm"
      footer={<ModalActions onCancel={() => setDlg(null)} submitLabel={pp.foreclose ? 'Foreclose' : 'Prepay'} loading={prepay.isPending} disabled={!pp.foreclose && !(Number(pp.amount) > 0)} onSubmit={() => prepay.mutate()} />}>
      <div className="space-y-4"><p className="text-small text-ink-muted">Outstanding: {l ? fmtPaise(l.outstanding_paise) : ''}. A part prepayment clears the latest instalments first.</p>
        {l?.payoff_paise !== undefined && <p className="rounded bg-surface-alt p-2 text-small" data-testid="payoff">Foreclosing today takes <strong>{fmtPaise(l.payoff_paise)}</strong>: principal owed plus interest to date{l.outstanding_paise > l.payoff_paise ? `. Interest not yet accrued (${fmtPaise(l.outstanding_paise - l.payoff_paise)}) is waived` : ''}.</p>}
        <Checkbox label="Foreclose (close the loan today)" checked={pp.foreclose} onChange={(e) => setPp({ ...pp, foreclose: e.target.checked })} />
        {!pp.foreclose && <RupeeInput label="Prepayment amount (₹)" value={pp.amount} onChange={(v) => setPp({ ...pp, amount: v })} />}</div>
    </Modal>
    <TextPrompt open={dlg === 'skip'} title={`Skip instalment ${skipNo}`} field="Reason" hint="The tenure is extended by one month." submitLabel="Skip" loading={skip.isPending} onClose={() => setDlg(null)} onSubmit={(v) => skip.mutate(v)} />
  </>)
}
