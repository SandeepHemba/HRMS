import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { StatCard } from '@/components/data/StatCard'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Drawer } from '@/components/ui/Drawer'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { financeApi, type Loan } from '@/lib/api/finance'
import { fmtPaise, monthLabel } from '@/lib/money'
import { LoanSummary } from './LoanQueuePage'
import { RupeeInput, ScheduleTable, ViewButton, label, pctBps } from './shared'

/** Indicative EMI shown while applying; the server computes the authoritative schedule. */
function estimateEmi(p: number, bps: number, n: number, method: string): number {
  if (!(p > 0) || !(n > 0)) return 0
  if (bps === 0) return Math.round(p / n)
  if (method === 'FLAT') return Math.round((p + (p * bps * n) / 120000) / n)
  const r = bps / 120000
  return Math.round((p * r * (1 + r) ** n) / ((1 + r) ** n - 1))
}

export function MyLoansPage() {
  const qc = useQueryClient(); const toast = useToast()
  const loans = useQuery({ queryKey: ['fin', 'loans', 'mine'], queryFn: financeApi.myLoans })
  const heads = useQuery({ queryKey: ['fin', 'loan-heads', 'mine'], queryFn: () => financeApi.loanHeads('mine') })
  const [open, setOpen] = useState(false)
  const [sel, setSel] = useState<string | null>(null)
  const [f, setF] = useState({ head: '', amount: '', tenure: '', reason: '' })
  const one = useQuery({ queryKey: ['fin', 'loan', 'mine', sel], queryFn: () => financeApi.loan('mine', sel!), enabled: !!sel })
  const head = heads.data?.items.find((h) => h.id === f.head)
  const paise = Math.round(Number(f.amount) * 100)
  const apply = useMutation({ mutationFn: () => financeApi.applyLoan({ head_id: f.head, principal_paise: paise, tenure_months: Number(f.tenure), reason: f.reason || undefined }),
    onSuccess: () => { toast.success('Application submitted'); setOpen(false); void qc.invalidateQueries({ queryKey: ['fin'] }) }, onError: toast.error })
  const items = loans.data?.items ?? []
  const active = items.filter((l) => l.status === 'DISBURSED')
  const outstanding = active.reduce((s, l) => s + l.outstanding_paise, 0)
  const emi = active.reduce((s, l) => s + l.emi_amount_paise, 0)
  const pending = items.filter((l) => l.status.startsWith('PENDING')).length
  const cols: ColumnDef<Loan, any>[] = [
    { accessorKey: 'head_name', header: 'Type' }, { accessorKey: 'principal_paise', header: 'Amount', cell: (c) => fmtPaise(c.row.original.principal_paise || c.row.original.requested_paise) },
    { accessorKey: 'tenure_months', header: 'Months' }, { accessorKey: 'emi_amount_paise', header: 'EMI', cell: (c) => (c.getValue<number>() ? fmtPaise(c.getValue<number>()) : '—') },
    { accessorKey: 'outstanding_paise', header: 'Balance', cell: (c) => (c.row.original.status === 'DISBURSED' ? fmtPaise(c.getValue<number>()) : '—') },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const l = one.data
  const deducted = (l?.schedule ?? []).filter((s) => s.status === 'DEDUCTED' || s.status === 'PREPAID')
  return (<>
    <PageHeader title="My Loans & Advances" subtitle="Apply, track approval and see every EMI deducted from your salary." />
    <div className="grid gap-x-4 gap-y-8 pb-6 pt-6 sm:grid-cols-3">
      <StatCard label="Outstanding balance" value={fmtPaise(outstanding)} tone="warning" loading={loans.isLoading} />
      <StatCard label="Monthly EMI" value={fmtPaise(emi)} loading={loans.isLoading} hint="Deducted in payroll" />
      <StatCard label="Awaiting approval" value={pending} tone="info" loading={loans.isLoading} />
    </div>
    <DataTable<Loan> columns={cols} data={items} loading={loans.isLoading} getRowId={(r) => r.id} emptyTitle="No loans or advances yet" onAdd={() => { setF({ head: '', amount: '', tenure: '', reason: '' }); setOpen(true) }} addLabel="Apply"
      rowActions={(r) => <ViewButton name={r.head_name} onClick={() => setSel(r.id)} />} />
    <Modal open={open} onClose={() => setOpen(false)} title="Apply for a loan or advance"
      footer={<ModalActions onCancel={() => setOpen(false)} submitLabel="Submit" loading={apply.isPending} disabled={!f.head || !(paise > 0) || !(Number(f.tenure) > 0)} onSubmit={() => apply.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Type" value={f.head} onChange={(e) => setF({ ...f, head: e.target.value })} options={(heads.data?.items ?? []).filter((h) => h.is_active).map((h) => ({ value: h.id, label: h.name }))} wrapperClassName="sm:col-span-2" />
        {head && <p className="text-small text-ink-muted sm:col-span-2">Up to {fmtPaise(head.max_amount_paise)} over {head.max_tenure_months} months · {pctBps(head.annual_interest_rate_bps)} {label(head.interest_method)}{head.min_service_months ? ` · after ${head.min_service_months} months of service` : ''}</p>}
        <RupeeInput label="Amount (₹)" value={f.amount} onChange={(v) => setF({ ...f, amount: v })} />
        <Input label="Tenure (months)" type="number" min={1} max={head?.max_tenure_months} value={f.tenure} onChange={(e) => setF({ ...f, tenure: e.target.value })} />
        {head && paise > 0 && Number(f.tenure) > 0 && <p className="text-small sm:col-span-2" aria-live="polite">Estimated EMI: <b>{fmtPaise(estimateEmi(paise, head.annual_interest_rate_bps, Number(f.tenure), head.interest_method))}</b> per month (final schedule is set on approval)</p>}
        <Textarea label="Reason" rows={3} value={f.reason} onChange={(e) => setF({ ...f, reason: e.target.value })} wrapperClassName="sm:col-span-2" />
      </div>
    </Modal>
    <Drawer open={!!sel} onClose={() => setSel(null)} title={l?.head_name ?? 'Loan'} width="w-[min(100vw,600px)]">
      {l && <div className="space-y-5"><LoanSummary l={l} />
        <div><h3 className="mb-2 text-small font-medium">EMI schedule</h3><ScheduleTable rows={l.schedule ?? []} /></div>
        {deducted.length > 0 && <div><h3 className="mb-2 text-small font-medium">Deduction history</h3><ul className="divide-y divide-line-soft rounded border border-line-soft text-small">{deducted.map((d) => <li key={d.installment_no} className="flex justify-between p-2"><span>{monthLabel(d.due_month, d.due_year)}</span><span className="tabular-nums">{fmtPaise(d.paid_paise)}</span></li>)}</ul></div>}</div>}
    </Drawer>
  </>)
}
