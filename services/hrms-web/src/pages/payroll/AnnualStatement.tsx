import { useMutation, useQuery } from '@tanstack/react-query'
import { Download, FileText } from 'lucide-react'
import { useState } from 'react'
import { StatCard } from '@/components/data/StatCard'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { EmptyState } from '@/components/ui/EmptyState'
import { Select } from '@/components/ui/Select'
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { financialYears, reportsApi, type AnnualStatement } from '@/lib/api/reports'
import { fmtPaise, monthLabel } from '@/lib/money'

const fyOptions = () => financialYears().map((v) => ({ value: v, label: `FY ${v}` }))

function Row({ k, v, strong }: { k: string; v: string; strong?: boolean }) {
  return <div className={`flex items-baseline justify-between gap-3 border-b border-line-soft py-1.5 text-small ${strong ? 'font-medium' : ''}`}><span className="text-ink-muted">{k}</span><span className="tabular-nums">{v}</span></div>
}

/** The month-by-month table and Form 16 Part B summary for one statement. */
export function StatementBody({ s }: { s: AnnualStatement }) {
  const f = s.form16_part_b
  if (s.months.length === 0) return <EmptyState title="No finalised payslips" description={`Nothing has been locked for FY ${s.financial_year} yet.`} />
  return (
    <div className="space-y-5">
      <div className="grid grid-cols-1 gap-x-4 gap-y-8 pt-4 sm:grid-cols-3">
        <StatCard label="Gross salary" value={fmtPaise(s.totals.gross_paise)} hint={`${s.months.length} month(s)`} />
        <StatCard label="Net pay" value={fmtPaise(s.totals.net_paise)} tone="success" />
        <StatCard label="TDS deducted" value={fmtPaise(s.totals.tds_paise)} tone="info" />
      </div>
      <div className="overflow-x-auto">
        <table className="w-full min-w-[34rem] text-small"><caption className="sr-only">Month-by-month salary for the financial year</caption>
          <thead><tr className="border-b border-line-soft text-left text-ink-muted">
            <th className="py-1.5 pr-3 font-medium">Month</th><th className="py-1.5 pr-3 text-right font-medium">Paid days</th><th className="py-1.5 pr-3 text-right font-medium">Gross</th>
            <th className="py-1.5 pr-3 text-right font-medium">Deductions</th><th className="py-1.5 pr-3 text-right font-medium">Net pay</th><th className="py-1.5 text-right font-medium">TDS</th></tr></thead>
          <tbody>{s.months.map((m) => (
            <tr key={`${m.pay_year}-${m.pay_month}`} className="border-b border-line-soft/60"><td className="py-1.5 pr-3">{monthLabel(m.pay_month, m.pay_year)}</td>
              <td className="py-1.5 pr-3 text-right tabular-nums">{m.paid_days}</td><td className="py-1.5 pr-3 text-right tabular-nums">{fmtPaise(m.gross_paise)}</td>
              <td className="py-1.5 pr-3 text-right tabular-nums">{fmtPaise(m.total_deductions_paise)}</td><td className="py-1.5 pr-3 text-right tabular-nums">{fmtPaise(m.net_paise)}</td>
              <td className="py-1.5 text-right tabular-nums">{fmtPaise(m.tds_paise)}</td></tr>))}</tbody>
          <tfoot><tr className="font-medium"><td className="py-2 pr-3">Total</td><td className="py-2 pr-3 text-right tabular-nums">{s.totals.paid_days}</td><td className="py-2 pr-3 text-right tabular-nums">{fmtPaise(s.totals.gross_paise)}</td>
            <td className="py-2 pr-3 text-right tabular-nums">{fmtPaise(s.totals.total_deductions_paise)}</td><td className="py-2 pr-3 text-right tabular-nums">{fmtPaise(s.totals.net_paise)}</td><td className="py-2 text-right tabular-nums">{fmtPaise(s.totals.tds_paise)}</td></tr></tfoot>
        </table>
      </div>
      <div className="grid gap-6 md:grid-cols-2 [&>*]:min-w-0">
        <section aria-label="By head"><h3 className="mb-1 text-small font-medium">Totals by salary head</h3>
          {s.heads.map((h) => <Row key={h.code} k={`${h.name} (${h.type === 'EARNING' ? 'earning' : 'deduction'})`} v={fmtPaise(s.head_totals_paise[h.code])} />)}</section>
        <section aria-label="Form 16 Part B"><h3 className="mb-1 text-small font-medium">Form 16 Part B summary{f.regime ? ` · ${f.regime.toLowerCase()} regime` : ''}</h3>
          <Row k="Gross salary (actual)" v={fmtPaise(f.gross_salary_paise)} /><Row k="Taxable gross salary" v={fmtPaise(f.taxable_gross_paise)} />
          <Row k="Projected annual gross" v={fmtPaise(f.projected_annual_gross_paise)} /><Row k="Taxable income" v={fmtPaise(f.taxable_income_paise)} />
          <Row k="Tax payable incl. cess" v={fmtPaise(f.tax_payable_paise)} /><Row k="TDS deducted" v={fmtPaise(f.tds_deducted_paise)} />
          <Row k="Balance tax" v={fmtPaise(f.balance_tax_paise)} strong />
          <p className="mt-2 text-caption text-ink-muted">Computed by payroll after {f.computed_after_month || '—'}. A summary of payroll figures, not the TRACES-issued Form 16.</p></section>
      </div>
    </div>
  )
}

/** Employee tab, and the admin per-employee view when `employeeId` is given. */
export function AnnualStatementPanel({ employeeId }: { employeeId?: string }) {
  const toast = useToast()
  const [fy, setFy] = useState(financialYears()[0]!)
  const q = useQuery({ queryKey: ['payroll', 'annual', employeeId ?? 'me', fy], queryFn: () => (employeeId ? reportsApi.annualFor(employeeId, fy) : reportsApi.annual(fy)), enabled: employeeId !== '' })
  const dl = useMutation({ mutationFn: (f: 'csv' | 'pdf') => reportsApi.annualFile(fy, f, employeeId), onError: toast.error })
  return (
    <Card><CardHeader title="Annual salary statement & Form 16" subtitle={q.data ? `${q.data.employee_name} (${q.data.emp_code})` : undefined}
      action={<div className="flex flex-wrap gap-2">
        <Button size="sm" variant="outlined" icon={<Download className="size-4" />} disabled={!q.data} loading={dl.isPending && dl.variables === 'csv'} onClick={() => dl.mutate('csv')}>CSV</Button>
        <Button size="sm" icon={<FileText className="size-4" />} disabled={!q.data} loading={dl.isPending && dl.variables === 'pdf'} onClick={() => dl.mutate('pdf')}>PDF</Button></div>} />
      <CardBody>
        <div className="max-w-xs"><Select label="Financial year" placeholder={null} value={fy} onChange={(e) => setFy(e.target.value)} options={fyOptions()} /></div>
        {q.isLoading ? <PageLoader /> : q.data ? <StatementBody s={q.data} /> : null}
      </CardBody></Card>
  )
}
