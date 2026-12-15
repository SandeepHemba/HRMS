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
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { financeApi, type Advance, type Claim, type Loan } from '@/lib/api/finance'
import { fmtDate } from '@/lib/format'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { LoanSummary } from './LoanQueuePage'
import { ClaimLines, KV, ReviewDialog, ScheduleTable, ViewButton, label } from './shared'

const statusFilter = (v: string, set: (s: string) => void) => (
  <Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-52" value={v} onChange={(e) => set(e.target.value)} options={['PENDING_SUPERVISOR', 'PENDING_ADMIN', 'APPROVED', 'DISBURSED', 'REJECTED'].map((s) => ({ value: s, label: label(s) }))} />
)

function TeamLoans() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('PENDING_SUPERVISOR')
  const [sel, setSel] = useState<string | null>(null); const [dlg, setDlg] = useState(false)
  const q = useQuery({ queryKey: ['fin', 'loans', 'team', status], queryFn: () => financeApi.loans('team', status || undefined) })
  const one = useQuery({ queryKey: ['fin', 'loan', 'team', sel], queryFn: () => financeApi.loan('team', sel!), enabled: !!sel })
  const review = useMutation({ mutationFn: (v: { approve: boolean; notes: string }) => financeApi.reviewLoan(sel!, v), onSuccess: (l) => { toast.success(l.status === 'REJECTED' ? 'Rejected' : 'Forwarded to admin'); setDlg(false); setSel(null); void qc.invalidateQueries({ queryKey: ['fin'] }) }, onError: toast.error })
  const cols: ColumnDef<Loan, any>[] = [
    { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } }, { accessorKey: 'head_name', header: 'Type' },
    { accessorKey: 'requested_paise', header: 'Requested', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'tenure_months', header: 'Months' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const l = one.data
  return (<>
    <DataTable<Loan> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No team loans" toolbar={statusFilter(status, setStatus)} rowActions={(r) => <ViewButton name={r.employee_name} onClick={() => setSel(r.id)} />} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={l ? `${l.head_name} · ${l.employee_name}` : 'Loan'} width="w-[min(100vw,600px)]" footer={l?.status === 'PENDING_SUPERVISOR' && <Button onClick={() => setDlg(true)}>Review</Button>}>
      {l && <div className="space-y-5"><LoanSummary l={l} />{(l.schedule?.length ?? 0) > 0 && <ScheduleTable rows={l.schedule!} />}</div>}
    </Drawer>
    <ReviewDialog open={dlg} title="Recommend or reject" approveLabel="Forward to admin" onClose={() => setDlg(false)} loading={review.isPending} onSubmit={(approve, notes) => review.mutate({ approve, notes })} />
  </>)
}

function TeamAdvances() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('PENDING_SUPERVISOR')
  const [project, setProject] = useState('')
  const [sel, setSel] = useState<Advance | null>(null); const [dlg, setDlg] = useState(false)
  const q = useQuery({ queryKey: ['fin', 'advances', 'team', status, project], queryFn: () => financeApi.advances('team', status || undefined, project || undefined) })
  const review = useMutation({ mutationFn: (v: { approve: boolean; notes: string }) => financeApi.reviewAdvance(sel!.id, v), onSuccess: () => { toast.success('Saved'); setDlg(false); setSel(null); void qc.invalidateQueries({ queryKey: ['fin'] }) }, onError: toast.error })
  const cols: ColumnDef<Advance, any>[] = [
    { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } }, { accessorKey: 'program_name', header: 'Program' },
    { accessorKey: 'requested_paise', header: 'Requested', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'balance_paise', header: 'Balance', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <DataTable<Advance> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No program advances" toolbar={<>{statusFilter(status, setStatus)}<ProjectFilter value={project} onChange={setProject} /></>} rowActions={(r) => <ViewButton name={r.program_name} onClick={() => setSel(r)} />} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={sel?.program_name ?? ''} subtitle={sel?.employee_name} footer={sel?.status === 'PENDING_SUPERVISOR' && <Button onClick={() => setDlg(true)}>Review</Button>}>
      {sel && <dl className="grid grid-cols-2 gap-3"><KV k="Status"><StatusBadge status={sel.status} /></KV><KV k="Requested">{fmtPaise(sel.requested_paise)}</KV><div className="col-span-2"><KV k="Purpose">{sel.purpose}</KV></div></dl>}
    </Drawer>
    <ReviewDialog open={dlg} title="Recommend or reject" approveLabel="Forward to admin" onClose={() => setDlg(false)} loading={review.isPending} onSubmit={(approve, notes) => review.mutate({ approve, notes })} />
  </>)
}

function TeamClaims() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('PENDING_SUPERVISOR')
  const [project, setProject] = useState('')
  const [sel, setSel] = useState<string | null>(null); const [dlg, setDlg] = useState(false); const [appr, setAppr] = useState<Record<string, string>>({})
  const q = useQuery({ queryKey: ['fin', 'claims', 'team', status, project], queryFn: () => financeApi.claims('team', status || undefined, project || undefined) })
  const one = useQuery({ queryKey: ['fin', 'claim', 'team', sel], queryFn: () => financeApi.claim('team', sel!), enabled: !!sel })
  const c = one.data
  const review = useMutation({ mutationFn: (v: { approve: boolean; notes: string }) => financeApi.reviewClaim(sel!, { approve: v.approve, notes: v.notes,
    lines: v.approve ? (c?.lines ?? []).map((l) => ({ id: l.id, approved_paise: appr[l.id] !== undefined && appr[l.id] !== '' ? rupeesToPaise(appr[l.id]!) : l.claimed_paise })) : undefined }),
    onSuccess: () => { toast.success('Saved'); setDlg(false); setSel(null); void qc.invalidateQueries({ queryKey: ['fin'] }) }, onError: toast.error })
  const cols: ColumnDef<Claim, any>[] = [
    { accessorKey: 'claim_no', header: 'Claim #' }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'project_code', header: 'Project', cell: (x) => x.getValue<string | undefined>() ?? '—', meta: { exportValue: (r: Claim) => r.project_code ?? '' } }, { accessorKey: 'title', header: 'Title' },
    { accessorKey: 'total_claimed_paise', header: 'Claimed', cell: (x) => fmtPaise(x.getValue<number>()) }, { accessorKey: 'status', header: 'Status', cell: (x) => <StatusBadge status={x.getValue<string>()} /> },
  ]
  return (<>
    <DataTable<Claim> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No team expense claims" toolbar={<>{statusFilter(status, setStatus)}<ProjectFilter value={project} onChange={setProject} /></>} rowActions={(r) => <ViewButton name={r.title} onClick={() => { setSel(r.id); setAppr({}) }} />} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={c ? `Claim #${c.claim_no} · ${c.title}` : 'Claim'} subtitle={c?.employee_name} width="w-[min(100vw,680px)]" footer={c?.status === 'PENDING_SUPERVISOR' && <Button onClick={() => setDlg(true)}>Review</Button>}>
      {c && <div className="space-y-4"><dl className="grid grid-cols-2 gap-3"><KV k="Status"><StatusBadge status={c.status} /></KV><KV k="Program advance">{c.program_name}</KV><KV k="Claimed">{fmtPaise(c.total_claimed_paise)}</KV></dl><ClaimLines claim={c} scope="team" /></div>}
    </Drawer>
    <ReviewDialog open={dlg} title="Recommend or reject" approveLabel="Forward to admin" onClose={() => setDlg(false)} loading={review.isPending} onSubmit={(approve, notes) => review.mutate({ approve, notes })}
      extra={<div className="space-y-2"><p className="text-small text-ink-muted">Lines are forwarded as claimed. Enter a lower amount to cut a line.</p>
        {(c?.lines ?? []).map((l) => <Input key={l.id} label={`${l.head_name} · ${fmtDate(l.expense_date)} (claimed ${fmtPaise(l.claimed_paise)})`} inputMode="decimal" value={appr[l.id] ?? paiseToRupees(l.claimed_paise)} onChange={(e) => setAppr({ ...appr, [l.id]: e.target.value })} />)}</div>} />
  </>)
}

export function TeamFinancePage() {
  return (<>
    <PageHeader title="Team Loans & Expenses" crumbs={[{ label: 'Approvals' }]} subtitle="Recommend or reject your team's requests; approved ones go to the administrator for final approval." />
    <Tabs tabs={[{ id: 'claims', label: 'Expense claims', content: <div className="pt-4"><TeamClaims /></div> }, { id: 'adv', label: 'Program advances', content: <div className="pt-4"><TeamAdvances /></div> }, { id: 'loans', label: 'Loans & advances', content: <div className="pt-4"><TeamLoans /></div> }]} />
  </>)
}
