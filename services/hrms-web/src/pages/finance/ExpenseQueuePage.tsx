import { ProjectFilter } from '@/components/data/ProjectFilter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Drawer } from '@/components/ui/Drawer'
import { Input } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { financeApi, type Advance, type Claim } from '@/lib/api/finance'
import { fmtDate } from '@/lib/format'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { ClaimLines, KV, ReviewDialog, RupeeInput, TextPrompt, ViewButton, label } from './shared'

const ADV = ['PENDING_SUPERVISOR', 'PENDING_ADMIN', 'DISBURSED', 'PARTIALLY_ADJUSTED', 'SETTLED', 'REJECTED']
const CLM = ['PENDING_SUPERVISOR', 'PENDING_ADMIN', 'APPROVED', 'REIMBURSED', 'SETTLED', 'REJECTED']
const statusOpts = (a: string[]) => a.map((s) => ({ value: s, label: label(s) }))

function Advances() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('')
  const [project, setProject] = useState('')
  const [sel, setSel] = useState<Advance | null>(null)
  const [dlg, setDlg] = useState<'decide' | 'settle' | null>(null)
  const [f, setF] = useState({ amount: '', ref: '', mode: 'REFUND' })
  const q = useQuery({ queryKey: ['fin', 'advances', 'admin', status, project], queryFn: () => financeApi.advances('admin', status || undefined, project || undefined) })
  const done = (m: string) => { toast.success(m); setDlg(null); setSel(null); void qc.invalidateQueries({ queryKey: ['fin'] }) }
  const decide = useMutation({ mutationFn: (v: { approve: boolean; notes: string }) => financeApi.decideAdvance(sel!.id, { approve: v.approve, notes: v.notes, payment_ref: f.ref || undefined, approved_paise: f.amount ? rupeesToPaise(f.amount) : undefined }), onSuccess: (a) => done(a.status === 'REJECTED' ? 'Rejected' : 'Approved and disbursed'), onError: toast.error })
  const settle = useMutation({ mutationFn: () => financeApi.settleAdvance(sel!.id, { mode: f.mode as 'REFUND' | 'PAYROLL' }), onSuccess: () => done('Advance settled'), onError: toast.error })
  const cols: ColumnDef<Advance, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } }, { accessorKey: 'program_name', header: 'Program', meta: { filter: 'text' } },
    { accessorKey: 'requested_paise', header: 'Requested', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'approved_paise', header: 'Approved', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'balance_paise', header: 'Balance', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <DataTable<Advance> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Program advances" emptyTitle="No program advances"
      toolbar={<><Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-52" value={status} onChange={(e) => setStatus(e.target.value)} options={statusOpts(ADV)} /><ProjectFilter value={project} onChange={setProject} /></>}
      rowActions={(r) => <ViewButton name={r.program_name} onClick={() => { setSel(r); setF({ amount: paiseToRupees(r.requested_paise), ref: '', mode: 'REFUND' }) }} />} />
    <Drawer open={!!sel && !dlg} onClose={() => setSel(null)} title={sel?.program_name ?? ''} subtitle={sel?.employee_name}
      footer={sel && (sel.status === 'PENDING_ADMIN' || sel.status === 'PENDING_SUPERVISOR' ? <Button onClick={() => setDlg('decide')}>Review</Button> : sel.status === 'DISBURSED' || sel.status === 'PARTIALLY_ADJUSTED' ? <Button onClick={() => setDlg('settle')}>Settle balance</Button> : null)}>
      {sel && <dl className="grid grid-cols-2 gap-3"><KV k="Status"><StatusBadge status={sel.status} /></KV><KV k="Requested">{fmtPaise(sel.requested_paise)}</KV><KV k="Approved">{fmtPaise(sel.approved_paise)}</KV><KV k="Adjusted against claims">{fmtPaise(sel.adjusted_paise)}</KV>
        <KV k="Balance with employee">{fmtPaise(sel.balance_paise)}</KV><KV k="Payment reference">{sel.payment_ref}</KV><div className="col-span-2"><KV k="Purpose">{sel.purpose}</KV></div>
        {sel.supervisor_notes && <div className="col-span-2"><KV k="Supervisor notes">{sel.supervisor_notes}</KV></div>}{sel.settlement_mode && <KV k="Settled by">{label(sel.settlement_mode)}</KV>}</dl>}
    </Drawer>
    <ReviewDialog open={dlg === 'decide'} title="Approve and disburse" approveLabel="Approve & disburse" onClose={() => setDlg(null)} loading={decide.isPending} onSubmit={(a, n) => decide.mutate({ approve: a, notes: n })}
      extra={<div className="grid gap-4 sm:grid-cols-2"><RupeeInput label="Approved amount (₹)" value={f.amount} onChange={(v) => setF({ ...f, amount: v })} /><Input label="Payment reference" value={f.ref} onChange={(e) => setF({ ...f, ref: e.target.value })} /></div>} />
    <Modal open={dlg === 'settle'} onClose={() => setDlg(null)} title="Settle remaining advance" size="sm" footer={<ModalActions onCancel={() => setDlg(null)} submitLabel="Settle" loading={settle.isPending} onSubmit={() => settle.mutate()} />}>
      <div className="space-y-4"><p className="text-small text-ink-muted">Balance with the employee: {sel ? fmtPaise(sel.balance_paise) : ''}.</p>
        <Select label="How is it settled?" placeholder={null} value={f.mode} onChange={(e) => setF({ ...f, mode: e.target.value })} options={[{ value: 'REFUND', label: 'Employee refunds in cash / bank' }, { value: 'PAYROLL', label: 'Recover in the next payroll' }]} /></div>
    </Modal>
  </>)
}

function Claims() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('')
  const [project, setProject] = useState('')
  const [sel, setSel] = useState<string | null>(null)
  const [dlg, setDlg] = useState<'decide' | 'pay' | null>(null)
  const [appr, setAppr] = useState<Record<string, string>>({})
  const q = useQuery({ queryKey: ['fin', 'claims', 'admin', status, project], queryFn: () => financeApi.claims('admin', status || undefined, project || undefined) })
  const one = useQuery({ queryKey: ['fin', 'claim', 'admin', sel], queryFn: () => financeApi.claim('admin', sel!), enabled: !!sel })
  const c = one.data
  const open = (id: string) => { setSel(id); setAppr({}) }
  const done = (m: string) => { toast.success(m); setDlg(null); void qc.invalidateQueries({ queryKey: ['fin'] }) }
  const lines = () => (c?.lines ?? []).map((l) => ({ id: l.id, approved_paise: appr[l.id] !== undefined && appr[l.id] !== '' ? rupeesToPaise(appr[l.id]!) : (l.approved_paise || l.claimed_paise) }))
  const decide = useMutation({ mutationFn: (v: { approve: boolean; notes: string }) => financeApi.decideClaim(sel!, { approve: v.approve, notes: v.notes, lines: v.approve ? lines() : undefined }), onSuccess: (r) => done(r.status === 'REJECTED' ? 'Rejected' : 'Approved'), onError: toast.error })
  const pay = useMutation({ mutationFn: (ref: string) => financeApi.reimburse(sel!, ref), onSuccess: () => done('Marked reimbursed'), onError: toast.error })
  const cols: ColumnDef<Claim, any>[] = [
    { accessorKey: 'claim_no', header: 'Claim #' }, { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'project_code', header: 'Project', cell: (x) => x.getValue<string | undefined>() ?? '—', meta: { exportValue: (r: Claim) => r.project_code ?? '' } },
    { accessorKey: 'title', header: 'Title', meta: { filter: 'text' } }, { accessorKey: 'total_claimed_paise', header: 'Claimed', cell: (x) => fmtPaise(x.getValue<number>()), meta: { exportValue: (r: Claim) => r.total_claimed_paise / 100 } },
    { accessorKey: 'net_payable_paise', header: 'Net payable', cell: (x) => fmtPaise(x.getValue<number>()) }, { accessorKey: 'status', header: 'Status', cell: (x) => <StatusBadge status={x.getValue<string>()} /> },
  ]
  return (<>
    <DataTable<Claim> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Expense claims" emptyTitle="No expense claims"
      toolbar={<><Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-52" value={status} onChange={(e) => setStatus(e.target.value)} options={statusOpts(CLM)} /><ProjectFilter value={project} onChange={setProject} /></>}
      rowActions={(r) => <ViewButton name={r.title} onClick={() => open(r.id)} />} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={c ? `Claim #${c.claim_no} · ${c.title}` : 'Claim'} subtitle={c?.employee_name} width="w-[min(100vw,680px)]"
      footer={c && (c.status === 'PENDING_ADMIN' || c.status === 'PENDING_SUPERVISOR' ? <Button onClick={() => setDlg('decide')}>Review</Button> : c.status === 'APPROVED' ? <Button onClick={() => setDlg('pay')}>Mark reimbursed</Button> : null)}>
      {c && <div className="space-y-4"><dl className="grid grid-cols-2 gap-3"><KV k="Status"><StatusBadge status={c.status} /></KV><KV k="Program advance">{c.program_name}</KV><KV k="Claimed">{fmtPaise(c.total_claimed_paise)}</KV><KV k="Approved">{fmtPaise(c.total_approved_paise)}</KV>
        <KV k="Adjusted from advance">{fmtPaise(c.advance_adjusted_paise)}</KV><KV k="Net payable to employee">{fmtPaise(c.net_payable_paise)}</KV>{c.payment_ref && <KV k="Payment reference">{c.payment_ref}</KV>}
        {c.supervisor_notes && <div className="col-span-2"><KV k="Supervisor notes">{c.supervisor_notes}</KV></div>}</dl>
        <ClaimLines claim={c} scope="admin" approved={dlg === 'decide' ? appr : undefined} /></div>}
    </Drawer>
    <ReviewDialog open={dlg === 'decide'} title="Final approval" onClose={() => setDlg(null)} loading={decide.isPending} onSubmit={(a, n) => decide.mutate({ approve: a, notes: n })}
      extra={<div className="space-y-2"><p className="text-small text-ink-muted">Lines are approved as claimed. Enter a lower amount to cut a line.</p>
        {(c?.lines ?? []).map((l) => <Input key={l.id} label={`${l.head_name} · ${fmtDate(l.expense_date)} (claimed ${fmtPaise(l.claimed_paise)})`} inputMode="decimal" value={appr[l.id] ?? paiseToRupees(l.approved_paise || l.claimed_paise)} onChange={(e) => setAppr({ ...appr, [l.id]: e.target.value })} />)}</div>} />
    <TextPrompt open={dlg === 'pay'} title="Mark reimbursed" field="Payment reference" submitLabel="Mark reimbursed" loading={pay.isPending} onClose={() => setDlg(null)} onSubmit={(v) => pay.mutate(v)} />
  </>)
}

export function ExpenseQueuePage() {
  return (<>
    <PageHeader title="Expenses & Travel" crumbs={[{ label: 'Finance' }]} subtitle="Final approval of program advances and expense claims; receipts open through short-lived links." />
    <Tabs tabs={[{ id: 'claims', label: 'Expense claims', content: <div className="pt-4"><Claims /></div> }, { id: 'adv', label: 'Program advances', content: <div className="pt-4"><Advances /></div> }]} />
  </>)
}
