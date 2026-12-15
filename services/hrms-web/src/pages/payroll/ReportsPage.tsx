import { ProjectFilter } from '@/components/data/ProjectFilter'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Download, FileSpreadsheet, FileText } from 'lucide-react'
import { useMemo, useState } from 'react'
import { PageHeader } from '@/components/layout/PageHeader'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { EmptyState } from '@/components/ui/EmptyState'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { PageLoader } from '@/components/ui/Skeleton'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { payrollApi } from '@/lib/api/payroll'
import { financialYears, reportsApi, type FileFormat, type RunReport } from '@/lib/api/reports'
import { monthLabel } from '@/lib/money'
import { EmployeeSelect } from '@/pages/people/shared'
import { AnnualStatementPanel } from './AnnualStatement'

interface Report { type: RunReport; title: string; description: string; formats: FileFormat[] }
const REPORTS: Report[] = [
  { type: 'epf-ecr', title: 'EPF ECR', description: 'Electronic Challan-cum-Return members: wages, EE 12%, EPS 8.33%, ER difference and NCP days. The text file is the EPFO upload layout.', formats: ['csv', 'xlsx', 'txt'] },
  { type: 'esic', title: 'ESIC contribution', description: 'IP number, days paid, wages, employee 0.75% and employer 3.25%, with a reason code for zero-day and exited employees.', formats: ['csv', 'xlsx'] },
  { type: 'pt-lwf', title: 'State-wise PT & LWF', description: 'Headcount, wages, Professional Tax by slab and Labour Welfare Fund contributions for each work-location state.', formats: ['csv', 'xlsx'] },
  { type: 'tds-24q', title: 'Form 24Q (TDS)', description: 'Salary TDS per employee with year-to-date figures and projected annual tax, ready for the quarterly return.', formats: ['csv', 'xlsx'] },
  { type: 'statutory', title: 'Statutory bundle', description: 'EPF, ESIC, Professional Tax and LWF registers together in one file.', formats: ['csv', 'xlsx'] },
  { type: 'register', title: 'Payroll register', description: 'Every earning and deduction head per employee with bank details.', formats: ['csv', 'xlsx'] },
]
const FMT_LABEL: Record<string, string> = { csv: 'CSV', xlsx: 'Excel', txt: 'Text', pdf: 'PDF' }

function RunReports() {
  const toast = useToast()
  const runs = useQuery({ queryKey: ['payroll', 'runs'], queryFn: payrollApi.runs })
  const ready = useMemo(() => (runs.data?.items ?? []).filter((r) => r.status !== 'DRAFT'), [runs.data])
  const [runId, setRunId] = useState('')
  const sel = runId || ready[0]?.id || ''
  const [project, setProject] = useState('')
  const dl = useMutation({ mutationFn: (v: { type: RunReport; format: FileFormat }) => reportsApi.runReport(sel, v.type, v.format, project || undefined), onError: toast.error })
  if (runs.isLoading) return <PageLoader />
  if (ready.length === 0) return <EmptyState title="No processed payroll runs" description="Process a payroll run to download its statutory reports." />
  return (<>
    <div className="flex flex-wrap items-end gap-3"><div className="w-full max-w-sm"><Select label="Payroll run" placeholder={null} value={sel} onChange={(e) => setRunId(e.target.value)}
      options={ready.map((r) => ({ value: r.id, label: `${monthLabel(r.pay_month, r.pay_year)} · ${r.status.toLowerCase()}` }))} /></div>
      <ProjectFilter value={project} onChange={setProject} /></div>
    <div className="grid grid-cols-1 gap-4 pt-4 md:grid-cols-2 xl:grid-cols-3 [&>*]:min-w-0">
      {REPORTS.map((r) => (
        <Card key={r.type}><CardHeader title={r.title} /><CardBody className="space-y-3">
          <p className="text-small text-ink-muted">{r.description}</p>
          <div className="flex flex-wrap gap-2">{r.formats.map((f) => (
            <Button key={f} size="sm" variant={f === 'csv' ? 'contained' : 'outlined'} icon={f === 'xlsx' ? <FileSpreadsheet className="size-4" /> : <Download className="size-4" />}
              loading={dl.isPending && dl.variables?.type === r.type && dl.variables?.format === f} onClick={() => dl.mutate({ type: r.type, format: f })}>{FMT_LABEL[f]}</Button>))}</div>
        </CardBody></Card>))}
    </div></>)
}

function FinancialYear() {
  const toast = useToast()
  const [fy, setFy] = useState(financialYears()[0]!)
  const [emp, setEmp] = useState('')
  const [view, setView] = useState(false)
  const bonus = useMutation({ mutationFn: (f: 'csv' | 'xlsx') => reportsApi.bonus(fy, f), onError: toast.error })
  const one = useMutation({ mutationFn: (f: 'csv' | 'pdf') => reportsApi.annualFile(fy, f, emp), onError: toast.error })
  return (<>
    <div className="max-w-xs"><Select label="Financial year" placeholder={null} value={fy} onChange={(e) => setFy(e.target.value)} options={financialYears().map((v) => ({ value: v, label: `FY ${v}` }))} /></div>
    <div className="grid grid-cols-1 gap-4 pt-4 lg:grid-cols-2 [&>*]:min-w-0">
      <Card><CardHeader title="Statutory bonus register" /><CardBody className="space-y-3">
        <p className="text-small text-ink-muted">Bonus accrued by payroll against bonus paid, per employee, for the financial year.</p>
        <div className="flex flex-wrap gap-2"><Button size="sm" icon={<Download className="size-4" />} loading={bonus.isPending && bonus.variables === 'csv'} onClick={() => bonus.mutate('csv')}>CSV</Button>
          <Button size="sm" variant="outlined" icon={<FileSpreadsheet className="size-4" />} loading={bonus.isPending && bonus.variables === 'xlsx'} onClick={() => bonus.mutate('xlsx')}>Excel</Button></div></CardBody></Card>
      <Card><CardHeader title="Annual salary statement & Form 16 Part B" /><CardBody className="space-y-3">
        <p className="text-small text-ink-muted">Month-by-month earnings, deductions and TDS for one employee, with the Part B tax summary.</p>
        <EmployeeSelect value={emp} onChange={setEmp} />
        <div className="flex flex-wrap gap-2">
          <Button size="sm" variant="outlined" disabled={!emp} onClick={() => setView(true)}>View</Button>
          <Button size="sm" icon={<FileText className="size-4" />} disabled={!emp} loading={one.isPending && one.variables === 'pdf'} onClick={() => one.mutate('pdf')}>PDF</Button>
          <Button size="sm" variant="outlined" icon={<Download className="size-4" />} disabled={!emp} loading={one.isPending && one.variables === 'csv'} onClick={() => one.mutate('csv')}>CSV</Button></div></CardBody></Card>
    </div>
    <Modal open={view && !!emp} onClose={() => setView(false)} title="Annual statement" size="lg">{emp && <AnnualStatementPanel employeeId={emp} />}</Modal>
  </>)
}

export function StatutoryReportsPage() {
  return (<>
    <PageHeader title="Statutory & Tax Reports" subtitle="Download compliance files for a payroll run or a financial year. Every download is recorded in the audit log." crumbs={[{ label: 'Payroll' }]} />
    <Tabs tabs={[{ id: 'run', label: 'By payroll run', content: <RunReports /> }, { id: 'fy', label: 'By financial year', content: <FinancialYear /> }]} />
  </>)
}
