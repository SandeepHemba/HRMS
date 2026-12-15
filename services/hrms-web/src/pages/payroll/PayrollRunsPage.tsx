import { ProjectFilter } from '@/components/data/ProjectFilter'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Download, Eye, PauseCircle, PlayCircle } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Card, CardBody } from '@/components/ui/Card'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DropdownMenu } from '@/components/ui/DropdownMenu'
import { EmptyState } from '@/components/ui/EmptyState'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { downloadExport, payrollApi, type PaidInput, type Run, type RunDetail, type RunItem } from '@/lib/api/payroll'
import { fmtDate, fmtDateTime } from '@/lib/format'
import { fmtPaise, MONTHS, monthLabel } from '@/lib/money'
import { LinesTable } from './SalaryFixationPage'
import { holdAction, HoldDialog, PayoutBadge } from './HoldSalary'
import { ManualLines } from './ManualLines'
import { PaymentDialog } from './PaymentDialog'
import { DispatchActions, DispatchBadge, dispatchLabel, useDispatch } from './PayslipDispatch'
import { PayslipExtras } from './PayslipExtras'
import { SalaryRevision } from './SalaryRevision'

const Stat = ({ l, v }: { l: string; v: string }) => (<div><div className="text-caption text-ink-muted">{l}</div><div className="text-h6 tabular-nums">{v}</div></div>)

function Wizard({ onClose }: { onClose: () => void }) {
  const nav = useNavigate(); const toast = useToast(); const qc = useQueryClient()
  const now = new Date()
  const [month, setMonth] = useState(now.getMonth() === 0 ? 12 : now.getMonth())
  const [year, setYear] = useState(now.getMonth() === 0 ? now.getFullYear() - 1 : now.getFullYear())
  const runs = useQuery({ queryKey: ['payroll', 'runs'], queryFn: payrollApi.runs })
  const touched = useRef(false)
  // Default to the first period that is not already locked/paid, so the wizard never opens on a finished month.
  useEffect(() => {
    if (!runs.data || touched.current) return
    const done = new Set(runs.data.items.filter((r) => r.status === 'LOCKED' || r.status === 'PAID').map((r) => `${r.pay_year}-${r.pay_month}`))
    let m = now.getMonth() === 0 ? 12 : now.getMonth(), y = now.getMonth() === 0 ? now.getFullYear() - 1 : now.getFullYear()
    const cur = now.getFullYear() * 12 + now.getMonth() // the API rejects future months, so never advance past the current one
    for (let i = 0; i < 24 && done.has(`${y}-${m}`) && y * 12 + m < cur + 1; i++) { m = m === 12 ? 1 : m + 1; y = m === 1 ? y + 1 : y }
    setMonth(m); setYear(y)
  }, [runs.data])
  const [step, setStep] = useState(1)
  const [pv, setPv] = useState<RunDetail | null>(null)
  const preview = useMutation({ mutationFn: () => payrollApi.previewRun(month, year), onSuccess: (d) => { setPv(d); setStep(2) }, onError: toast.error })
  const create = useMutation({ mutationFn: () => payrollApi.createRun(month, year), onSuccess: (d) => { toast.success('Draft run created'); void qc.invalidateQueries({ queryKey: ['payroll', 'runs'] }); nav(`/admin/payroll/runs/${d.run!.id}`) }, onError: toast.error })
  const warn = pv?.items.filter((i) => i.warnings.length > 0).length ?? 0
  return (
    <Modal open onClose={onClose} size="lg" title={`New payroll run · step ${step} of 2`}
      footer={step === 1 ? <><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={preview.isPending} onClick={() => preview.mutate()}>Preview</Button></>
        : <><Button variant="text" onClick={() => setStep(1)}>Back</Button><Button loading={create.isPending} disabled={!pv?.items.length} onClick={() => create.mutate()}>Create draft run</Button></>}>
      {step === 1 && (<div className="grid gap-4 sm:grid-cols-2">
        <Select label="Month" placeholder={null} value={String(month)} onChange={(e) => { touched.current = true; setMonth(Number(e.target.value)) }} options={MONTHS.map((m, i) => ({ value: String(i + 1), label: m }))} />
        <Select label="Year" placeholder={null} value={String(year)} onChange={(e) => setYear(Number(e.target.value))} options={[year - 1, year, year + 1].map((y) => ({ value: String(y), label: String(y) }))} />
        <p className="sm:col-span-2 text-small text-ink-muted">The preview calculates everyone but saves nothing. Attendance is read up to the company cut-off day.</p></div>)}
      {step === 2 && pv && (<div className="space-y-3">
        <p className="text-small">{monthLabel(month, year)} · attendance {fmtDate(pv.cutoff_start_date)} to {fmtDate(pv.cutoff_end_date)}</p>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4"><Stat l="Employees" v={String(pv.totals.employees)} /><Stat l="Gross" v={fmtPaise(pv.totals.gross_paise)} /><Stat l="Net pay" v={fmtPaise(pv.totals.net_paise)} /><Stat l="TDS" v={fmtPaise(pv.totals.tds_paise)} /></div>
        {warn > 0 && <p role="alert" className="text-small text-warning">{warn} employee(s) have warnings; review them in the run after creating it.</p>}
        {pv.skipped.length > 0 && (<div role="status" className="rounded border border-line-soft p-3 text-small"><strong>Skipped ({pv.skipped.length})</strong><ul className="mt-1 list-disc pl-5">{pv.skipped.map((s) => <li key={s.employee_id}>{s.emp_code} {s.employee_name}: {s.reason}</li>)}</ul></div>)}
      </div>)}
    </Modal>
  )
}

export function PayrollRunsPage() {
  const q = useQuery({ queryKey: ['payroll', 'runs'], queryFn: payrollApi.runs })
  const [wiz, setWiz] = useState(false)
  const cols: ColumnDef<Run, any>[] = [
    { id: 'period', header: 'Period', accessorFn: (r) => monthLabel(r.pay_month, r.pay_year), cell: (c) => <Link className="text-primary underline" to={`/admin/payroll/runs/${c.row.original.id}`}>{c.getValue<string>()}</Link> },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'total_employees', header: 'Employees' },
    { accessorKey: 'total_gross_paise', header: 'Gross', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Run) => r.total_gross_paise / 100 } },
    { accessorKey: 'total_net_paise', header: 'Net', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Run) => r.total_net_paise / 100 } },
  ]
  return (<>
    <PageHeader title="Payroll Runs" crumbs={[{ label: 'Payroll' }]} actions={<Button onClick={() => setWiz(true)}>New run</Button>} />
    <DataTable<Run> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Payroll runs"
      rowActions={(r) => <Link to={`/admin/payroll/runs/${r.id}`} aria-label={`Open ${monthLabel(r.pay_month, r.pay_year)}`}><IconButton label="Open run"><Eye className="size-4" /></IconButton></Link>} />
    {wiz && <Wizard onClose={() => setWiz(false)} />}
  </>)
}

export function RunDetailPage() {
  const { id = '' } = useParams()
  const nav = useNavigate(); const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['payroll', 'run', id], queryFn: () => payrollApi.run(id) })
  const [confirm, setConfirm] = useState<'process' | 'lock' | null>(null)
  const [paying, setPaying] = useState(false)
  const [picked, setItem] = useState<RunItem | null>(null)
  const [holding, setHolding] = useState<RunItem | null>(null)
  const [project, setProject] = useState('')
  // always the current figures of the picked employee: a manual line recalculates the run
  const item = picked && (q.data?.items.find((i) => i.employee_id === picked.employee_id) ?? picked)
  // The run grid carries the lines; the single-item read adds the payment history and any missed-attendance recovery.
  const detail = useQuery({ queryKey: ['payroll', 'run-item', id, item?.id], queryFn: () => payrollApi.runItem(id, item!.id!), enabled: !!item?.id && q.data?.run?.status !== 'DRAFT' })
  const mails = useDispatch(id, q.data?.run?.status === 'PAID')
  const act = useMutation({ mutationFn: (a: 'process' | 'lock') => payrollApi.action(id, a),
    onSuccess: () => { toast.success('Run updated'); setConfirm(null); void qc.invalidateQueries({ queryKey: ['payroll'] }) }, onError: (e) => { toast.error(e); setConfirm(null) } })
  const markPaid = useMutation({ mutationFn: (b: PaidInput) => payrollApi.markPaid(id, b),
    onSuccess: () => { toast.success('Run marked as paid'); setPaying(false); void qc.invalidateQueries({ queryKey: ['payroll'] }) } })
  const dl = (t: 'register' | 'bank-advice' | 'statutory' | 'tds-24q', f: 'csv' | 'xlsx') => downloadExport(id, t, f, project || undefined).catch(toast.error)
  if (q.isLoading) return <PageLoader />
  if (!q.data?.run) return (<>
    <PageHeader title="Payroll run" crumbs={[{ label: 'Payroll' }, { label: 'Runs', to: '/admin/payroll/runs' }]} />
    <Card><EmptyState title="Payroll run not found or access denied" description="The run does not exist, or your role cannot open it."
      action={<Button variant="outlined" onClick={() => nav('/admin/payroll/runs')}>Back to the list</Button>} /></Card>
  </>)
  const { run, items: all, totals } = q.data
  const items = project ? all.filter((i) => i.project_id === project) : all
  const sub = items.reduce((a, i) => ({ gross: a.gross + i.gross_paise, net: a.net + i.net_paise }), { gross: 0, net: 0 })
  const label = monthLabel(run.pay_month, run.pay_year)
  const text = { process: ['Process this run?', 'Recalculates everyone and freezes attendance for the period.', 'Process'], lock: ['Lock this run?', 'Payslips are generated, employees are told they are ready, and the figures can no longer change.', 'Lock'] } as const
  const cols: ColumnDef<RunItem, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Name', meta: { filter: 'text' } },
    { accessorKey: 'project_code', header: 'Project', cell: (c) => c.getValue<string | undefined>() ?? '—', meta: { exportValue: (r: RunItem) => r.project_code ?? '' } },
    { accessorKey: 'paid_days', header: 'Paid days' }, { accessorKey: 'lop_days', header: 'LOP' },
    ...(['gross_paise', 'total_deductions_paise', 'tds_paise', 'net_paise'] as const).map((k) => ({ accessorKey: k, header: { gross_paise: 'Gross', total_deductions_paise: 'Deductions', tds_paise: 'TDS', net_paise: 'Net' }[k], cell: (c: any) => fmtPaise(c.getValue()), meta: { exportValue: (r: RunItem) => r[k] / 100 } })),
    { id: 'payout', header: 'Payout', accessorFn: (r) => ({ PAYABLE: 'Payable', ON_HOLD: 'On Hold', RELEASED: 'Released' })[r.payout_status] ?? 'Payable', cell: (c) => c.row.original.payout_status === 'PAYABLE' ? 'Payable' : <PayoutBadge item={c.row.original} /> },
    { id: 'warn', header: 'Warnings', accessorFn: (r) => r.warnings.join('; ') || '—' },
  ]
  if (run.status === 'PAID') {
    const mail = (r: RunItem) => mails.data?.items.find((i) => i.employee_id === r.employee_id)
    cols.splice(cols.length - 1, 0, { id: 'email', header: 'Email', accessorFn: (r) => dispatchLabel(mail(r)), cell: (c) => <DispatchBadge item={mail(c.row.original)} /> })
  }
  return (<>
    <PageHeader title={`Payroll · ${label}`} crumbs={[{ label: 'Payroll' }, { label: 'Runs', to: '/admin/payroll/runs' }]}
      actions={<div className="flex flex-wrap gap-2">
        <DropdownMenu trigger={({ toggle }) => <Button variant="outlined" icon={<Download className="size-4" />} onClick={toggle}>Reports</Button>} items={(['register', 'bank-advice', 'statutory', 'tds-24q'] as const).flatMap((t) => (['csv', 'xlsx'] as const).map((f) => ({ label: `${t} (.${f})`, onSelect: () => void dl(t, f) })))} />
        {run.status === 'DRAFT' && <Button onClick={() => setConfirm('process')}>Process</Button>}
        {run.status === 'PROCESSED' && <><Button variant="outlined" onClick={() => setConfirm('process')}>Re-process</Button><Button onClick={() => setConfirm('lock')}>Lock</Button></>}
        {run.status === 'LOCKED' && <Button onClick={() => setPaying(true)}>Mark paid</Button>}
        {run.status === 'PAID' && <DispatchActions runId={id} view={mails.data} />}</div>} />
    <Card className="mb-4"><CardBody className="grid grid-cols-2 gap-4 sm:grid-cols-5"><div><div className="text-caption text-ink-muted">Status</div><StatusBadge status={run.status} /></div>
      <Stat l="Employees" v={String(totals.employees)} /><Stat l="Gross" v={fmtPaise(totals.gross_paise)} /><Stat l="Net pay" v={fmtPaise(totals.net_paise)} /><Stat l="Employer cost" v={fmtPaise(totals.employer_cost_paise)} />
      {!!totals.held_employees && <Stat l={`On hold (${totals.held_employees})`} v={fmtPaise(totals.held_net_paise ?? 0)} />}</CardBody></Card>
    <p className="mb-3 text-small text-ink-muted">Attendance {fmtDate(q.data.cutoff_start_date)} to {fmtDate(q.data.cutoff_end_date)}{run.processed_at && ` · processed ${fmtDateTime(run.processed_at)}`}{run.locked_at && ` · locked ${fmtDateTime(run.locked_at)}`}</p>
    {project && <p className="mb-3 text-small text-ink-muted" role="status">Project filter: {items.length} of {all.length} employees · gross {fmtPaise(sub.gross)} · net pay {fmtPaise(sub.net)}. Report downloads are limited to this project.</p>}
    <DataTable<RunItem> columns={cols} data={items} getRowId={(r) => r.employee_id} exportName={`Payroll ${label}`} toolbar={<ProjectFilter value={project} onChange={setProject} />}
      rowActions={(r) => <span className="inline-flex">
        <IconButton label={`View breakup for ${r.employee_name}`} onClick={() => setItem(r)}><Eye className="size-4" /></IconButton>
        {holdAction(run, r) && <IconButton label={`${holdAction(run, r)} for ${r.employee_name}`} onClick={() => setHolding(r)}>{holdAction(run, r) === 'Hold Salary' ? <PauseCircle className="size-4" /> : <PlayCircle className="size-4" />}</IconButton>}</span>} />
    <Modal open={!!item} onClose={() => setItem(null)} size="lg" title={item ? `${item.employee_name} · ${item.emp_code}` : ''}>
      {item && <><p className="mb-2 text-small text-ink-muted">Paid {item.paid_days} of {item.basis_days} days · LOP {item.lop_days}{item.overtime_minutes > 0 && ` · OT ${Math.floor(item.overtime_minutes / 60)}h ${item.overtime_minutes % 60}m`}</p>
        {item.warnings.map((w) => <p key={w} role="alert" className="text-small text-warning">{w}</p>)}<SalaryRevision segments={item.segments} /><LinesTable lines={item.lines ?? []} />
        <p className="mt-3 text-right text-h6">Net pay {fmtPaise(item.net_paise)}</p>
        {(item.payout_status !== 'PAYABLE' || holdAction(run, item)) && <section aria-label="Payout" className="mt-3 flex flex-wrap items-center justify-between gap-2 border-t border-line-soft pt-3 text-small">
          <span className="min-w-0 break-words"><PayoutBadge item={item} />{item.hold_reason ? <span className="ml-2 text-ink-muted">Reason: {item.hold_reason}</span> : <span className="text-ink-muted">This salary will be paid with the run.</span>}</span>
          {holdAction(run, item) && <Button variant="outlined" onClick={() => setHolding(item)}>{holdAction(run, item)}</Button>}
        </section>}
        <ManualLines key={item.employee_id} runId={id} employeeId={item.employee_id} editable={run.status === 'DRAFT'}
          lines={(q.data.overrides ?? []).filter((o) => o.employee_id === item.employee_id)} onChanged={(d) => qc.setQueryData(['payroll', 'run', id], d)} />
        <PayslipExtras own={false} payments={detail.data?.payments} retro={detail.data?.retro_adjustments} /></>}
    </Modal>
    {holding && <HoldDialog run={run} item={items.find((x) => x.employee_id === holding.employee_id) ?? holding} onClose={() => setHolding(null)} />}
    {paying && <PaymentDialog title={`Mark ${label} as paid`} required={false} submitLabel="Mark paid" loading={markPaid.isPending} onClose={() => setPaying(false)} onSubmit={(b) => markPaid.mutateAsync(b)}
      intro="Confirms the salaries have been disbursed. All fields are optional; leave them blank to record a bank transfer dated today." />}
    {confirm && <ConfirmDialog open title={text[confirm][0]} message={text[confirm][1]} confirmLabel={text[confirm][2]} loading={act.isPending} onCancel={() => setConfirm(null)} onConfirm={() => act.mutate(confirm)} />}
  </>)
}
