import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PresignedFileViewer } from '@/components/data/PresignedFileViewer'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DatePicker } from '@/components/ui/DatePicker'
import { Drawer } from '@/components/ui/Drawer'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { downloadFnfCsv, FNF_PAY_MODES, FNF_STATUSES, peopleApi, type EncashmentRule, type Fnf, type FnfCandidate, type FnfInput, type NoticePolicy } from '@/lib/api/people'
import { fmtDate, fmtDateTime, todayIso } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import { RupeeInput } from '@/pages/finance/shared'
import { EmployeeSelect, KV, ViewButton } from './shared'

const blank = { employee: '', lwd: '', reason: '', served: '', buyout: '', basis: 'BASIC_26', grat: '', gratReason: '', leave: '', adj: '', adjReason: '' }
type Form = typeof blank

const title = (v: string) => v.split('_').map((w) => w.charAt(0) + w.slice(1).toLowerCase()).join(' ')
const modeLabel = (v: string) => (['NEFT', 'RTGS', 'IMPS', 'UPI'].includes(v) ? v : title(v))
const BASIS: Record<string, string> = { BASIC_26: 'Basic ÷ 26', BASIC_30: 'Basic ÷ 30', GROSS_30: 'Gross ÷ 30' }
const monthName = (m: number, y: number) => `${new Date(y, m - 1, 1).toLocaleString('en-IN', { month: 'long' })} ${y}`

/** Signed rupee text to paise: "-500" and "500.50" are valid; empty is 0. */
function signedPaise(s: string): number {
  const t = s.trim()
  if (!t) return 0
  if (!/^-?\d+(\.\d{0,2})?$/.test(t)) return NaN
  return Math.round(Number(t) * 100)
}
const wholeDays = (s: string) => s === '' || (Number.isInteger(Number(s)) && Number(s) >= 0 && Number(s) <= 365)

function toInput(f: Form): FnfInput {
  return { employee_id: f.employee, last_working_day: f.lwd, exit_reason: f.reason.trim(), notice_served_days: f.served === '' ? undefined : Number(f.served),
    notice_buyout_days: Number(f.buyout || 0), encashment_basis: f.basis, leave_days_override: f.leave === '' ? undefined : Number(f.leave),
    gratuity_override_paise: f.grat.trim() === '' ? undefined : signedPaise(f.grat), gratuity_override_reason: f.gratReason.trim(),
    manual_adjustment_paise: signedPaise(f.adj), manual_adjustment_reason: f.adjReason.trim() }
}

const fromRecord = (r: Fnf): Form => ({ employee: r.employee_id, lwd: r.last_working_day, reason: r.exit_reason, served: String(r.notice_served_days),
  buyout: r.notice_buyout_days ? String(r.notice_buyout_days) : '', basis: r.encashment_basis, grat: r.gratuity_override_paise === null ? '' : String(r.gratuity_override_paise / 100),
  gratReason: r.gratuity_override_reason, leave: r.leave_days_override === null ? '' : String(r.leave_days_override),
  adj: r.manual_adjustment_paise ? String(r.manual_adjustment_paise / 100) : '', adjReason: r.manual_adjustment_reason })

function Line({ k, v, strong, sub }: { k: string; v: string; strong?: boolean; sub?: string }) {
  return (
    <div className={`flex items-baseline justify-between gap-3 py-1.5 ${strong ? 'border-t border-line font-medium' : ''}`}>
      <span className="min-w-0 break-words text-small">{k}{sub && <span className="block text-caption text-ink-muted">{sub}</span>}</span>
      <span className="shrink-0 tabular-nums text-small">{v}</span>
    </div>
  )
}

function Statement({ f }: { f: Fnf }) {
  const b = f.breakdown
  // settlements closed before the final-salary workflow have no held or missed-salary lists
  const held = b.held_salaries ?? []; const retro = b.retro_adjustments ?? []
  const salary = f.salary_included ? b.salary : undefined
  const month = salary ? monthName(salary.month, salary.year) : ''
  return (
    <div className="space-y-5">
      <dl className="grid grid-cols-2 gap-3">
        <KV k="Employee">{f.employee_name} ({f.emp_code})</KV><KV k="Designation">{f.designation || '—'}</KV>
        <KV k="Joined">{fmtDate(f.doj)}</KV><KV k="Last working day">{fmtDate(f.last_working_day)}</KV>
        <KV k="Gratuity service">{f.completed_years} year(s)</KV><KV k="Status"><StatusBadge status={f.status} /></KV>
        <KV k="Reason for exit">{f.exit_reason}</KV><KV k="Monthly gross">{fmtPaise(f.monthly_gross_paise)}</KV>
        {f.processed_at && <KV k="Processed">{fmtDateTime(f.processed_at)}</KV>}
        {f.locked_at && <KV k="Locked">{fmtDateTime(f.locked_at)}</KV>}
        {f.paid_at && <KV k="Recorded as paid">{fmtDateTime(f.paid_at)}</KV>}
        {f.paid_on && <KV k="Paid on">{fmtDate(f.paid_on)} · {modeLabel(f.payment_mode ?? '')} · {f.payment_reference}</KV>}
      </dl>
      {b.warnings?.length > 0 && (
        <ul className="rounded bg-warning-soft p-3 text-caption" aria-label="Warnings">
          {b.warnings.map((w) => <li key={w}>{w}</li>)}
        </ul>
      )}
      <section aria-label="Payable">
        <h3 className="mb-1 text-small font-medium text-success">Payable to the employee</h3>
        {salary
          ? <Line k={`Final salary — ${month}`} v={fmtPaise(f.salary_gross_paise)} sub={`${salary.paid_days} paid day(s), ${salary.lop_days} unpaid`} />
          : <Line k="Final salary" v={fmtPaise(0)} sub={b.salary ? `Already in the ${monthName(b.salary.month, b.salary.year)} payroll run` : 'Not part of this settlement'} />}
        {salary?.lines.filter((l) => l.type !== 'DEDUCTION').map((l) => <p key={l.code} className="pl-3 text-caption text-ink-muted">{l.name}: {fmtPaise(l.amount_paise)}</p>)}
        <Line k="Gratuity" v={fmtPaise(f.gratuity_paise)} sub={f.gratuity_override_paise !== null ? `Set by HR: ${f.gratuity_override_reason}`
          : f.gratuity_eligible ? `${f.completed_years} years (a final part year over 6 months counts) × 15/26 × (Basic + DA ${fmtPaise(f.monthly_basic_da_paise)})` : 'Not eligible — fewer than 5 completed years'} />
        {f.gratuity_paise > 0 && <p className="pl-3 text-caption text-ink-muted">Tax exempt {fmtPaise(f.gratuity_exempt_paise)} · taxable {fmtPaise(f.gratuity_taxable_paise)}</p>}
        <Line k="Leave encashment" v={fmtPaise(f.leave_encashment_paise)} sub={`${f.leave_encashment_days} day(s) · ${BASIS[f.encashment_basis]}`} />
        {b.leave.map((l) => <p key={l.code} className="pl-3 text-caption text-ink-muted">{l.name}: {f.leave_days_override === null ? `balance ${l.balance_days} · cap ${l.max_encashable_days} · ` : ''}encashed {l.encashed_days}</p>)}
        <Line k="Notice buyout" v={fmtPaise(f.notice_buyout_paise)} sub={f.notice_buyout_days ? `${f.notice_buyout_days} day(s) of gross pay` : undefined} />
        {held.map((d) => <Line key={d.id} k={d.label} v={fmtPaise(d.amount_paise ?? 0)} />)}
        {retro.filter((d) => (d.amount_paise ?? 0) >= 0).map((d) => <Line key={d.id} k={d.label} v={d.amount_paise === null ? 'Not priced' : fmtPaise(d.amount_paise)} />)}
        {f.manual_adjustment_paise > 0 && <Line k="Manual adjustment" v={fmtPaise(f.manual_adjustment_paise)} sub={f.manual_adjustment_reason} />}
        <Line k="Total payable" v={fmtPaise(f.total_earnings_paise)} strong />
      </section>
      <section aria-label="Recoveries">
        <h3 className="mb-1 text-small font-medium text-danger">Recovered from the employee</h3>
        {salary?.lines.filter((l) => l.type === 'DEDUCTION').map((l) => <Line key={l.code} k={l.name} v={fmtPaise(l.amount_paise)} sub={`Final salary, ${month}`} />)}
        <Line k="Notice shortfall" v={fmtPaise(f.notice_recovery_paise)} sub={`${f.notice_served_days} of ${f.required_notice_days} notice days served (${f.notice_shortfall_days} short)`} />
        <Line k="Loans & salary advances" v={fmtPaise(f.loan_recovery_paise)} />{b.loans.map((l) => <p key={l.id} className="pl-3 text-caption text-ink-muted">{l.salary_advance ? 'Advance Recovery' : 'Loan Recovery'} · {l.head}: {fmtPaise(l.outstanding_paise)} (principal + interest to date{l.interest_waived_paise ? `; ${fmtPaise(l.interest_waived_paise)} unaccrued interest waived` : ''})</p>)}
        <Line k="Advances" v={fmtPaise(f.advance_recovery_paise)} />{b.advances.map((l, i) => <p key={i} className="pl-3 text-caption text-ink-muted">{l.label}: {fmtPaise(l.amount_paise)}</p>)}
        <Line k="Uniform" v={fmtPaise(f.uniform_recovery_paise)} />{b.uniform.map((l, i) => <p key={i} className="pl-3 text-caption text-ink-muted">{l.label}: {fmtPaise(l.amount_paise)}</p>)}
        {retro.filter((d) => (d.amount_paise ?? 0) < 0).map((d) => <Line key={d.id} k={d.label} v={fmtPaise(-(d.amount_paise ?? 0))} />)}
        {f.manual_adjustment_paise < 0 && <Line k="Manual adjustment" v={fmtPaise(-f.manual_adjustment_paise)} sub={f.manual_adjustment_reason} />}
        <Line k="Total recovered" v={fmtPaise(f.total_recoveries_paise)} strong />
      </section>
      <div className={`rounded p-4 text-center ${f.net_payable_paise >= 0 ? 'bg-success-soft' : 'bg-danger-soft'}`} aria-label="Net settlement">
        <p className="text-caption text-ink-muted">{f.net_payable_paise >= 0 ? 'Net payable to the employee' : 'Net recoverable from the employee'}</p>
        <p className="text-h5 tabular-nums">{fmtPaise(Math.abs(f.net_payable_paise))}</p>
      </div>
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

function FormModal({ edit, onClose, onSaved }: { edit: { id?: string; name?: string; start: Form }; onClose: () => void; onSaved: (r: Fnf) => void }) {
  const toast = useToast()
  const [f, setF] = useState(edit.start)
  const [preview, setPreview] = useState<Fnf | null>(null)
  const set = (patch: Partial<Form>) => { setF({ ...f, ...patch }); setPreview(null) }
  const adj = signedPaise(f.adj); const grat = signedPaise(f.grat)
  const valid = !!f.employee && !!f.lwd && f.reason.trim().length >= 5 && wholeDays(f.served) && wholeDays(f.buyout)
    && !Number.isNaN(adj) && (adj === 0 || f.adjReason.trim().length >= 5)
    && (f.grat.trim() === '' || (!Number.isNaN(grat) && grat >= 0 && f.gratReason.trim().length >= 5))
    && (f.leave === '' || (Number(f.leave) >= 0 && Number(f.leave) <= 366))
  const see = useMutation({ mutationFn: () => peopleApi.fnfPreview(toInput(f)), onSuccess: setPreview, onError: toast.error })
  const save = useMutation({ mutationFn: () => (edit.id ? peopleApi.fnfRecalc(edit.id, toInput(f)) : peopleApi.fnfCreate(toInput(f))),
    onSuccess: (r) => { toast.success('Settlement saved as a draft'); onSaved(r) }, onError: toast.error })
  return (
    <Modal open onClose={onClose} title={edit.id ? 'Edit settlement' : 'New full & final settlement'} size="lg"
      footer={<>
        <Button variant="outlined" loading={see.isPending} disabled={!valid} onClick={() => see.mutate()}>Preview</Button>
        <ModalActions onCancel={onClose} submitLabel="Save draft" loading={save.isPending} disabled={!valid} onSubmit={() => save.mutate()} />
      </>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="sm:col-span-2">{edit.name ? <Input label="Employee" value={edit.name} readOnly /> : <EmployeeSelect value={f.employee} onChange={(v) => set({ employee: v })} />}</div>
        <DatePicker label="Last working day" value={f.lwd} onChange={(e) => set({ lwd: e.target.value })} />
        <Select label="Leave encashment basis" placeholder={null} value={f.basis} onChange={(e) => set({ basis: e.target.value })} options={Object.entries(BASIS).map(([value, label]) => ({ value, label }))} />
        <Textarea label="Reason for exit" rows={2} value={f.reason} wrapperClassName="sm:col-span-2" onChange={(e) => set({ reason: e.target.value })} />
        <Input label="Notice days served" type="number" min={0} value={f.served} onChange={(e) => set({ served: e.target.value })} hint="Leave empty if the full notice was served" />
        <Input label="Notice days bought out" type="number" min={0} value={f.buyout} onChange={(e) => set({ buyout: e.target.value })} hint="Paid to an employee released early" />
        <Input label="Leave days to encash" type="number" min={0} step="0.5" value={f.leave} onChange={(e) => set({ leave: e.target.value })} hint="Leave empty to use the Earned Leave balance" />
        <RupeeInput label="Gratuity override (₹)" value={f.grat} onChange={(v) => set({ grat: v })} hint="Leave empty to calculate it" error={Number.isNaN(grat) || grat < 0 ? 'Enter an amount like 50000' : undefined} />
        {f.grat.trim() !== '' && <Textarea label="Gratuity override reason" rows={2} value={f.gratReason} wrapperClassName="sm:col-span-2" onChange={(e) => set({ gratReason: e.target.value })} />}
        <RupeeInput label="Manual adjustment (₹)" value={f.adj} onChange={(v) => set({ adj: v })} hint="Negative to recover, positive to pay; needs a reason" error={Number.isNaN(adj) ? 'Enter an amount like 500 or -500.50' : undefined} />
        {adj !== 0 && !Number.isNaN(adj) && <Textarea label="Adjustment reason" rows={2} value={f.adjReason} wrapperClassName="sm:col-span-2" onChange={(e) => set({ adjReason: e.target.value })} />}
      </div>
      {preview && <div className="mt-6 border-t border-line pt-4" aria-label="Preview"><h3 className="mb-3 text-h6">Preview (not saved)</h3><Statement f={preview} /></div>}
    </Modal>
  )
}

function PayModal({ f, onClose, onPaid }: { f: Fnf; onClose: () => void; onPaid: () => void }) {
  const toast = useToast()
  const [mode, setMode] = useState('BANK_TRANSFER'); const [ref, setRef] = useState(''); const [on, setOn] = useState(todayIso())
  const pay = useMutation({ mutationFn: () => peopleApi.fnfPay(f.id, { payment_mode: mode, payment_reference: ref.trim(), paid_on: on }),
    onSuccess: () => { toast.success('Settlement paid — the employee has exited'); onPaid() }, onError: toast.error })
  return (
    <Modal open onClose={onClose} title="Mark settlement paid" size="sm"
      footer={<ModalActions onCancel={onClose} submitLabel="Mark paid" loading={pay.isPending} disabled={!ref.trim() || !on || on > todayIso()} onSubmit={() => pay.mutate()} />}>
      <div className="space-y-4">
        <p className="text-small">{f.net_payable_paise >= 0 ? 'Pay' : 'Recover'} {fmtPaise(Math.abs(f.net_payable_paise))} for {f.employee_name}. This closes their loans, advances, held salaries and uniform recoveries, marks them exited and disables their account. It cannot be undone.</p>
        <Select label="Payment mode" placeholder={null} value={mode} onChange={(e) => setMode(e.target.value)} options={FNF_PAY_MODES.map((v) => ({ value: v, label: modeLabel(v) }))} />
        <Input label="Payment reference" value={ref} maxLength={100} onChange={(e) => setRef(e.target.value)} />
        <DatePicker label="Paid on" value={on} onChange={(e) => setOn(e.target.value)} />
      </div>
    </Modal>
  )
}

type Step = 'process' | 'reopen' | 'lock' | 'delete'
const STEPS: Record<Step, { title: string; confirm: string; done: string; message: string }> = {
  process: { title: 'Process this settlement?', confirm: 'Process', done: 'Settlement processed', message: 'The figures are recalculated once more and kept for review.' },
  lock: { title: 'Lock this settlement?', confirm: 'Lock', done: 'Settlement locked — the statement is ready', message: 'The figures become final and the statement PDF is produced. It can still be reopened until it is paid.' },
  reopen: { title: 'Reopen this settlement?', confirm: 'Reopen', done: 'Settlement is a draft again', message: 'It returns to draft so that it can be edited or recalculated.' },
  delete: { title: 'Delete this settlement?', confirm: 'Delete', done: 'Settlement deleted', message: 'The employee returns to the open payroll drafts.' },
}

function SettlementsTab() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('')
  const q = useQuery({ queryKey: ['people', 'fnf', status], queryFn: () => peopleApi.fnfList(status || undefined) })
  const leaving = useQuery({ queryKey: ['people', 'fnf-candidates'], queryFn: peopleApi.fnfCandidates })
  const [form, setForm] = useState<{ id?: string; name?: string; start: Form } | null>(null)
  const [sel, setSel] = useState<string | null>(null)
  const [step, setStep] = useState<Step | null>(null)
  const [paying, setPaying] = useState(false)
  const one = useQuery({ queryKey: ['people', 'fnf-one', sel], queryFn: () => peopleApi.fnf(sel!), enabled: !!sel })
  const d = one.data
  const refresh = () => { void qc.invalidateQueries({ queryKey: ['people'] }) }
  const act = useMutation({ mutationFn: async (s: Step) => { if (s === 'delete') await peopleApi.fnfDelete(sel!); else await peopleApi.fnfStep(sel!, s) },
    onSuccess: (_, s) => { toast.success(STEPS[s].done); setStep(null); if (s === 'delete') setSel(null); refresh() }, onError: (e) => { setStep(null); toast.error(e) } })
  const csv = useMutation({ mutationFn: (r: Fnf) => downloadFnfCsv(r.id, r.emp_code), onError: toast.error })
  const cols: ColumnDef<Fnf, any>[] = [
    { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'last_working_day', header: 'Last day', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'total_earnings_paise', header: 'Payable', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'total_recoveries_paise', header: 'Recovered', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'net_payable_paise', header: 'Net', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const lcols: ColumnDef<FnfCandidate, any>[] = [
    { accessorKey: 'emp_code', header: 'Emp ID' }, { accessorKey: 'employee_name', header: 'Employee' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'exit_date', header: 'Exit date', cell: (c) => (c.getValue<string | null>() ? fmtDate(c.getValue<string>()) : '—') },
  ]
  const open = d && (d.status === 'DRAFT' || d.status === 'PROCESSED')
  return (<>
    {!!leaving.data?.items.length && (
      <section className="mb-6" aria-label="Awaiting settlement">
        <h2 className="mb-2 text-h6">Awaiting settlement</h2>
        <DataTable<FnfCandidate> columns={lcols} data={leaving.data.items} getRowId={(r) => r.employee_id} pageSizes={[5, 25]}
          rowActions={(r) => <Button size="sm" variant="text" aria-label={`Start settlement for ${r.employee_name}`}
            onClick={() => setForm({ name: `${r.emp_code} – ${r.employee_name}`, start: { ...blank, employee: r.employee_id, lwd: r.exit_date ?? '', reason: r.exit_reason } })}>Start</Button>} />
      </section>
    )}
    <div className="mb-4 max-w-xs"><Select label="Status" placeholder="All settlements" value={status} onChange={(e) => setStatus(e.target.value)} options={FNF_STATUSES.map((v) => ({ value: v, label: title(v) }))} /></div>
    <DataTable<Fnf> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No settlements yet" addLabel="New settlement"
      onAdd={() => setForm({ start: blank })} rowActions={(r) => <ViewButton name={r.employee_name} onClick={() => setSel(r.id)} />} />
    {form && <FormModal edit={form} onClose={() => setForm(null)} onSaved={(r) => { setForm(null); setSel(r.id); refresh() }} />}
    <Drawer open={!!sel} onClose={() => setSel(null)} title="Full & final settlement" subtitle={d ? `${d.employee_name} · ${d.emp_code}` : undefined} width="w-[min(100vw,640px)]"
      footer={d && (
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Button variant="text" icon={<Download className="size-4" />} loading={csv.isPending} onClick={() => csv.mutate(d)}>CSV</Button>
          {d.has_pdf && <PresignedFileViewer queryKey={['people', 'fnf-pdf', d.id, d.status]} fetchUrl={() => peopleApi.fnfPdf(d.id)} title="F&F statement" label="Statement (PDF)" />}
          {open && <Button variant="text" onClick={() => setStep('delete')}>Delete</Button>}
          {open && <Button variant="outlined" onClick={() => setForm({ id: d.id, name: `${d.emp_code} – ${d.employee_name}`, start: fromRecord(d) })}>Edit</Button>}
          {(d.status === 'PROCESSED' || d.status === 'LOCKED') && <Button variant="outlined" onClick={() => setStep('reopen')}>Reopen</Button>}
          {d.status === 'DRAFT' && <Button onClick={() => setStep('process')}>Process</Button>}
          {d.status === 'PROCESSED' && <Button onClick={() => setStep('lock')}>Lock</Button>}
          {d.status === 'LOCKED' && <Button onClick={() => setPaying(true)}>Mark paid</Button>}
        </div>
      )}>
      {d && <Statement f={d} />}
    </Drawer>
    {paying && d && <PayModal f={d} onClose={() => setPaying(false)} onPaid={() => { setPaying(false); refresh() }} />}
    <ConfirmDialog open={!!step} onCancel={() => setStep(null)} loading={act.isPending} onConfirm={() => step && act.mutate(step)}
      confirmLabel={step ? STEPS[step].confirm : ''} title={step ? STEPS[step].title : ''} message={step ? STEPS[step].message : ''} />
  </>)
}

export function FnfPage() {
  return (<>
    <PageHeader title="Full & Final Settlement" subtitle="Settle an exit: final salary, leave, gratuity, notice and recoveries, then process, lock and pay." />
    <Tabs tabs={[{ id: 'settlements', label: 'Settlements', content: <SettlementsTab /> }, { id: 'policies', label: 'Policies', content: <PoliciesTab /> }]} />
  </>)
}
