import { DatePicker } from '@/components/ui/DatePicker'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PresignedFileViewer } from '@/components/data/PresignedFileViewer'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Drawer } from '@/components/ui/Drawer'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { peopleApi, type EncashmentRule, type Fnf, type FnfInput, type NoticePolicy } from '@/lib/api/people'
import { fmtDate } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import { RupeeInput } from '@/pages/finance/shared'
import { EmployeeSelect, KV, ViewButton } from './shared'

const blank = { employee: '', lwd: '', reason: '', served: '', basis: 'BASIC_26', adj: '', adjReason: '' }

/** Signed rupee text to paise: "-500" and "500.50" are valid; empty is 0. */
function signedPaise(s: string): number {
  const t = s.trim()
  if (!t) return 0
  if (!/^-?\d+(\.\d{0,2})?$/.test(t)) return NaN
  return Math.round(Number(t) * 100)
}

function Line({ k, v, strong, sub }: { k: string; v: string; strong?: boolean; sub?: string }) {
  return (
    <div className={`flex items-baseline justify-between gap-3 py-1.5 ${strong ? 'border-t border-line font-medium' : ''}`}>
      <span className="min-w-0 text-small">{k}{sub && <span className="block text-caption text-ink-muted">{sub}</span>}</span>
      <span className="shrink-0 tabular-nums text-small">{v}</span>
    </div>
  )
}

function Statement({ f }: { f: Fnf }) {
  const b = f.breakdown
  return (
    <div className="space-y-5">
      <dl className="grid grid-cols-2 gap-3">
        <KV k="Employee">{f.employee_name} ({f.emp_code})</KV><KV k="Designation">{f.designation || '—'}</KV>
        <KV k="Joined">{fmtDate(f.doj)}</KV><KV k="Last working day">{fmtDate(f.last_working_day)}</KV>
        <KV k="Gratuity service">{f.completed_years} year(s)</KV><KV k="Status"><StatusBadge status={f.status} /></KV>
        <KV k="Reason for exit">{f.exit_reason}</KV><KV k="Monthly gross">{fmtPaise(f.monthly_gross_paise)}</KV>
      </dl>
      <section aria-label="Payable">
        <h3 className="mb-1 text-small font-medium text-success">Payable to the employee</h3>
        <Line k="Gratuity" v={fmtPaise(f.gratuity_paise)} sub={f.gratuity_eligible ? `${f.completed_years} years (a final part year over 6 months counts) × 15/26 × (Basic + DA ${fmtPaise(f.monthly_basic_da_paise)})` : 'Not eligible — fewer than 5 completed years'} />
        <Line k="Leave encashment" v={fmtPaise(f.leave_encashment_paise)} sub={`${f.leave_encashment_days} day(s) · ${f.encashment_basis === 'GROSS_30' ? 'Gross ÷ 30' : 'Basic ÷ 26'}`} />
        {b.leave.map((l) => <p key={l.code} className="pl-3 text-caption text-ink-muted">{l.name}: balance {l.balance_days} · cap {l.max_encashable_days} · encashed {l.encashed_days}</p>)}
        {f.manual_adjustment_paise > 0 && <Line k="Manual adjustment" v={fmtPaise(f.manual_adjustment_paise)} sub={f.manual_adjustment_reason} />}
        <Line k="Total payable" v={fmtPaise(f.total_earnings_paise)} strong />
      </section>
      <section aria-label="Recoveries">
        <h3 className="mb-1 text-small font-medium text-danger">Recovered from the employee</h3>
        <Line k="Notice shortfall" v={fmtPaise(f.notice_recovery_paise)} sub={`${f.notice_served_days} of ${f.required_notice_days} notice days served (${f.notice_shortfall_days} short)`} />
        <Line k="Loans & salary advances" v={fmtPaise(f.loan_recovery_paise)} />{b.loans.map((l) => <p key={l.id} className="pl-3 text-caption text-ink-muted">{l.salary_advance ? 'Advance Recovery' : 'Loan Recovery'} · {l.head}: {fmtPaise(l.outstanding_paise)} (principal + interest to date{l.interest_waived_paise ? `; ${fmtPaise(l.interest_waived_paise)} unaccrued interest waived` : ''})</p>)}
        <Line k="Advances" v={fmtPaise(f.advance_recovery_paise)} />{b.advances.map((l, i) => <p key={i} className="pl-3 text-caption text-ink-muted">{l.label}: {fmtPaise(l.amount_paise)}</p>)}
        <Line k="Uniform" v={fmtPaise(f.uniform_recovery_paise)} />{b.uniform.map((l, i) => <p key={i} className="pl-3 text-caption text-ink-muted">{l.label}: {fmtPaise(l.amount_paise)}</p>)}
        {f.manual_adjustment_paise < 0 && <Line k="Manual adjustment" v={fmtPaise(-f.manual_adjustment_paise)} sub={f.manual_adjustment_reason} />}
        <Line k="Total recovered" v={fmtPaise(f.total_recoveries_paise)} strong />
      </section>
      <div className={`rounded p-4 text-center ${f.net_payable_paise >= 0 ? 'bg-success-soft' : 'bg-danger-soft'}`}>
        <p className="text-caption text-ink-muted">{f.net_payable_paise >= 0 ? 'Net payable to the employee' : 'Net recoverable from the employee'}</p>
        <p className="text-h5 tabular-nums">{fmtPaise(Math.abs(f.net_payable_paise))}</p>
      </div>
      <p className="text-caption text-ink-muted">The final month's salary is paid through the regular payroll run up to the last working day.</p>
    </div>
  )
}

function PoliciesTab() {
  const toast = useToast(); const qc = useQueryClient()
  const notice = useQuery({ queryKey: ['people', 'notice'], queryFn: peopleApi.noticePolicies })
  const enc = useQuery({ queryKey: ['people', 'encash'], queryFn: peopleApi.encashmentRules })
  const [edit, setEdit] = useState<{ kind: 'notice' | 'enc'; id: string; name: string; value: string } | null>(null)
  const save = useMutation({ mutationFn: async () => { if (edit!.kind === 'notice') await peopleApi.setNotice(edit!.id, Number(edit!.value)); else await peopleApi.setEncashment(edit!.id, Number(edit!.value)) },
    onSuccess: () => { toast.success('Saved'); setEdit(null); void qc.invalidateQueries({ queryKey: ['people'] }) }, onError: toast.error })
  const ncols: ColumnDef<NoticePolicy, any>[] = [{ accessorKey: 'code', header: 'Code' }, { accessorKey: 'name', header: 'Designation' },
    { accessorKey: 'required_notice_days', header: 'Notice days', cell: (c) => `${c.getValue<number>()}${c.row.original.is_default ? ' (default)' : ''}` }]
  const ecols: ColumnDef<EncashmentRule, any>[] = [{ accessorKey: 'code', header: 'Code' }, { accessorKey: 'name', header: 'Leave type' },
    { accessorKey: 'max_encashable_days', header: 'Max days encashed on exit', cell: (c) => (c.getValue<number>() > 0 ? c.getValue<number>() : 'Not encashable') }]
  const n = Number(edit?.value)
  return (<>
    <div className="grid gap-6 xl:grid-cols-2">
      <div><h2 className="mb-2 text-h6">Notice period by designation</h2>
        <DataTable<NoticePolicy> columns={ncols} data={notice.data?.items ?? []} loading={notice.isLoading} getRowId={(r) => r.designation_id} pageSizes={[10, 25]}
          rowActions={(r) => <Button size="sm" variant="text" onClick={() => setEdit({ kind: 'notice', id: r.designation_id, name: r.name, value: String(r.required_notice_days) })}>Edit</Button>} /></div>
      <div><h2 className="mb-2 text-h6">Leave encashment on exit</h2>
        <DataTable<EncashmentRule> columns={ecols} data={enc.data?.items ?? []} loading={enc.isLoading} getRowId={(r) => r.leave_type_id} pageSizes={[10, 25]}
          rowActions={(r) => <Button size="sm" variant="text" onClick={() => setEdit({ kind: 'enc', id: r.leave_type_id, name: r.name, value: String(r.max_encashable_days) })}>Edit</Button>} /></div>
    </div>
    <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.name ?? ''} size="sm"
      footer={<ModalActions onCancel={() => setEdit(null)} loading={save.isPending} disabled={!(n >= 0) || (edit?.kind === 'notice' && !Number.isInteger(n))} onSubmit={() => save.mutate()} />}>
      <Input label={edit?.kind === 'notice' ? 'Required notice (days)' : 'Maximum days encashed'} type="number" min={0} value={edit?.value ?? ''} data-autofocus
        hint={edit?.kind === 'enc' ? '0 makes the leave type not encashable' : undefined} onChange={(e) => setEdit(edit && { ...edit, value: e.target.value })} />
    </Modal>
  </>)
}

function SettlementsTab() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('')
  const q = useQuery({ queryKey: ['people', 'fnf', status], queryFn: () => peopleApi.fnfList(status || undefined) })
  const [form, setForm] = useState<{ id?: string } | null>(null)
  const [f, setF] = useState(blank)
  const [sel, setSel] = useState<string | null>(null)
  const [confirm, setConfirm] = useState<'approve' | 'settle' | null>(null)
  const one = useQuery({ queryKey: ['people', 'fnf-one', sel], queryFn: () => peopleApi.fnf(sel!), enabled: !!sel })
  const adj = signedPaise(f.adj)
  const input = (): FnfInput => ({ employee_id: f.employee, last_working_day: f.lwd, exit_reason: f.reason.trim(), notice_served_days: f.served === '' ? undefined : Number(f.served),
    encashment_basis: f.basis, manual_adjustment_paise: adj, manual_adjustment_reason: f.adjReason.trim() })
  const refresh = () => { void qc.invalidateQueries({ queryKey: ['people'] }) }
  const calc = useMutation({ mutationFn: () => (form?.id ? peopleApi.fnfRecalc(form.id, input()) : peopleApi.fnfCreate(input())),
    onSuccess: (r) => { toast.success('Settlement calculated'); setForm(null); setSel(r.id); refresh() }, onError: toast.error })
  const act = useMutation({ mutationFn: (a: 'approve' | 'settle') => (a === 'approve' ? peopleApi.fnfApprove(sel!) : peopleApi.fnfSettle(sel!)),
    onSuccess: (_, a) => { toast.success(a === 'approve' ? 'Settlement approved' : 'Settled — the employee has exited and the statement is ready'); setConfirm(null); refresh() }, onError: (e) => { setConfirm(null); toast.error(e) } })
  const d = one.data
  const edit = (r: Fnf) => { setF({ employee: r.employee_id, lwd: r.last_working_day, reason: r.exit_reason, served: String(r.notice_served_days), basis: r.encashment_basis, adj: r.manual_adjustment_paise ? String(r.manual_adjustment_paise / 100) : '', adjReason: r.manual_adjustment_reason }); setForm({ id: r.id }) }
  const cols: ColumnDef<Fnf, any>[] = [
    { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'last_working_day', header: 'Last day', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'total_earnings_paise', header: 'Payable', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'total_recoveries_paise', header: 'Recovered', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'net_payable_paise', header: 'Net', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const valid = f.employee && f.lwd && f.reason.trim().length >= 5 && !Number.isNaN(adj) && (adj === 0 || f.adjReason.trim().length >= 5) && (f.served === '' || (Number.isInteger(Number(f.served)) && Number(f.served) >= 0))
  return (<>
    <div className="mb-4 max-w-xs"><Select label="Status" placeholder="All settlements" value={status} onChange={(e) => setStatus(e.target.value)} options={['DRAFT', 'APPROVED', 'SETTLED'].map((v) => ({ value: v, label: v.charAt(0) + v.slice(1).toLowerCase() }))} /></div>
    <DataTable<Fnf> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No settlements yet" addLabel="Calculate"
      onAdd={() => { setF(blank); setForm({}) }} rowActions={(r) => <ViewButton name={r.employee_name} onClick={() => setSel(r.id)} />} />
    <Modal open={!!form} onClose={() => setForm(null)} title={form?.id ? 'Recalculate settlement' : 'Calculate full & final'} size="lg"
      footer={<ModalActions onCancel={() => setForm(null)} submitLabel="Calculate" loading={calc.isPending} disabled={!valid} onSubmit={() => calc.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="sm:col-span-2">{form?.id ? <Input label="Employee" value={d ? `${d.emp_code} – ${d.employee_name}` : ''} readOnly /> : <EmployeeSelect value={f.employee} onChange={(v) => setF({ ...f, employee: v })} />}</div>
        <DatePicker label="Last working day" value={f.lwd} onChange={(e) => setF({ ...f, lwd: e.target.value })} />
        <Input label="Notice days served" type="number" min={0} value={f.served} onChange={(e) => setF({ ...f, served: e.target.value })} hint="Leave empty if the full notice was served" />
        <Textarea label="Reason for exit" rows={2} value={f.reason} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, reason: e.target.value })} />
        <Select label="Leave encashment basis" placeholder={null} value={f.basis} onChange={(e) => setF({ ...f, basis: e.target.value })} options={[{ value: 'BASIC_26', label: 'Basic ÷ 26' }, { value: 'GROSS_30', label: 'Gross ÷ 30' }]} />
        <RupeeInput label="Manual adjustment (₹)" value={f.adj} onChange={(v) => setF({ ...f, adj: v })} hint="Negative to recover, positive to pay; needs a reason"
          error={Number.isNaN(adj) ? 'Enter an amount like 500 or -500.50' : undefined} />
        {adj !== 0 && !Number.isNaN(adj) && <Textarea label="Adjustment reason" rows={2} value={f.adjReason} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, adjReason: e.target.value })} />}
      </div>
    </Modal>
    <Drawer open={!!sel} onClose={() => setSel(null)} title="Full & final settlement" subtitle={d ? `${d.employee_name} · ${d.emp_code}` : undefined} width="w-[min(100vw,640px)]"
      footer={d && d.status !== 'SETTLED' ? (<>
        <Button variant="outlined" onClick={() => edit(d)}>Recalculate</Button>
        {d.status === 'DRAFT' ? <Button onClick={() => setConfirm('approve')}>Approve</Button> : <Button variant="danger" onClick={() => setConfirm('settle')}>Settle & exit employee</Button>}
      </>) : d?.has_pdf ? <PresignedFileViewer queryKey={['people', 'fnf-pdf', d.id]} fetchUrl={() => peopleApi.fnfPdf(d.id)} title="F&F statement" label="Statement (PDF)" /> : undefined}>
      {d && <Statement f={d} />}
    </Drawer>
    <ConfirmDialog open={!!confirm} onCancel={() => setConfirm(null)} loading={act.isPending} onConfirm={() => confirm && act.mutate(confirm)}
      confirmLabel={confirm === 'approve' ? 'Approve' : 'Settle'} title={confirm === 'approve' ? 'Approve this settlement?' : 'Settle and exit the employee?'}
      message={confirm === 'approve' ? 'Figures are locked for review; you can still recalculate before settling.' : `This marks ${d?.employee_name ?? 'the employee'} as exited, disables their account, closes their loans, advances and uniform recoveries, and generates the PDF statement. It cannot be undone.`} />
  </>)
}

export function FnfPage() {
  return (<>
    <PageHeader title="Full & Final Settlement" subtitle="Calculate notice, gratuity, leave encashment and recoveries, then approve and settle the exit." />
    <Tabs tabs={[{ id: 'settlements', label: 'Settlements', content: <SettlementsTab /> }, { id: 'policies', label: 'Policies', content: <PoliciesTab /> }]} />
  </>)
}
