import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileText } from 'lucide-react'
import { useEffect, useState } from 'react'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Checkbox } from '@/components/ui/Checkbox'
import { EmptyState } from '@/components/ui/EmptyState'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type DeclDoc, type Payslip } from '@/lib/api/payroll'
import { fmtDate } from '@/lib/format'
import { fmtPaise, monthLabel, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { LinesTable } from './SalaryFixationPage'
import { MyTaxProofs } from './MyTaxProofs'
import { SalaryRevision } from './SalaryRevision'
import { AnnualStatementPanel } from './AnnualStatement'
import { PayslipExtras } from './PayslipExtras'
import { Tabs } from '@/components/ui/Tabs'
import { useSearchParams } from 'react-router-dom'

export function MyPayslipsPage() {
  const [params] = useSearchParams()
  return (<>
    <PageHeader title="My Payslips" crumbs={[{ label: 'Payroll' }]} />
    <Tabs initial={params.get('tab') === 'annual' ? 'annual' : 'monthly'} tabs={[
      { id: 'monthly', label: 'Monthly payslips', content: <MonthlyPayslips /> },
      { id: 'annual', label: 'Annual statement & Form 16', content: <AnnualStatementPanel /> }]} />
  </>)
}

function MonthlyPayslips() {
  const toast = useToast()
  const q = useQuery({ queryKey: ['payroll', 'my-payslips'], queryFn: payrollApi.myPayslips })
  const [id, setId] = useState<string | null>(null)
  const d = useQuery({ queryKey: ['payroll', 'my-payslip', id], queryFn: () => payrollApi.myPayslip(id!), enabled: !!id })
  const pdf = useMutation({ mutationFn: (i: string) => payrollApi.myPayslipPdf(i), onSuccess: (r) => { window.open(r.url, '_blank', 'noopener,noreferrer') }, onError: toast.error })
  const items = q.data?.items ?? []
  return (<>
    {q.isLoading ? <PageLoader /> : items.length === 0 ? <EmptyState title="No payslips yet" description="Payslips appear here once a payroll run is locked." /> : (
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {items.map((p: Payslip) => (
          <Card key={p.id}><CardHeader title={monthLabel(p.pay_month, p.pay_year)} action={<Badge tone="success">Net {fmtPaise(p.net_paise)}</Badge>} />
            <CardBody className="space-y-3 text-small"><div className="flex justify-between"><span className="text-ink-muted">Gross</span><span className="tabular-nums">{fmtPaise(p.gross_paise)}</span></div>
              <div className="flex justify-between"><span className="text-ink-muted">Deductions</span><span className="tabular-nums">{fmtPaise(p.total_deductions_paise)}</span></div>
              <div className="flex gap-2"><Button size="sm" variant="outlined" onClick={() => setId(p.id)}>Breakup</Button>
                <Button size="sm" icon={<FileText className="size-4" />} disabled={!p.has_pdf} loading={pdf.isPending && pdf.variables === p.id} onClick={() => pdf.mutate(p.id)}>PDF</Button></div></CardBody></Card>))}
      </div>)}
    <Modal open={!!id} onClose={() => setId(null)} size="lg" title={d.data ? `Payslip · ${monthLabel(d.data.pay_month, d.data.pay_year)}` : 'Payslip'}>
      {d.data ? <><p className="mb-2 text-small text-ink-muted">Paid days {d.data.paid_days} · Loss of pay {d.data.lop_days}</p><SalaryRevision segments={d.data.segments} /><LinesTable lines={d.data.lines ?? []} /><p className="mt-3 text-right text-h6">Net pay {fmtPaise(d.data.net_paise)}</p><PayslipExtras own payments={d.data.payments} retro={d.data.retro_adjustments} /></> : <PageLoader />}
    </Modal>
  </>)
}

const empty: DeclDoc = { sec_80c_paise: 0, sec_80d_paise: 0, nps_80ccd1b_paise: 0, hra_rent_annual_paise: 0, hra_metro: false, other_paise: 0 }
const FIELDS: [keyof DeclDoc, string][] = [['sec_80c_paise', 'Section 80C (₹)'], ['sec_80d_paise', 'Section 80D (₹)'], ['nps_80ccd1b_paise', 'NPS 80CCD(1B) (₹)'], ['hra_rent_annual_paise', 'Annual rent paid (₹)'], ['other_paise', 'Other deductions (₹)']]

/** Above this annual rent the landlord's PAN must be declared (₹1,00,000). */
const LANDLORD_PAN_ABOVE_PAISE = 100_000_00

export function MySalaryPage() {
  const qc = useQueryClient(); const toast = useToast()
  const st = useQuery({ queryKey: ['payroll', 'my-structure'], queryFn: payrollApi.myStructure })
  const dc = useQuery({ queryKey: ['payroll', 'my-decl'], queryFn: payrollApi.myDecl, refetchInterval: 15_000 })
  const [regime, setRegime] = useState('NEW')
  const [txt, setTxt] = useState<Record<string, string>>({})
  const [metro, setMetro] = useState(false)
  const [pan, setPan] = useState('')
  useEffect(() => {
    const d = dc.data?.declaration
    if (d) { setRegime(d.regime); setMetro(d.declarations.hra_metro); setPan(d.declarations.landlord_pan ?? ''); setTxt(Object.fromEntries(FIELDS.map(([k]) => [k, paiseToRupees(Number(d.declarations[k]))]))) }
  }, [dc.data?.declaration?.id, dc.data?.declaration?.regime, JSON.stringify(dc.data?.declaration?.declarations)]) // eslint-disable-line react-hooks/exhaustive-deps
  const bad = FIELDS.some(([k]) => txt[k] && Number.isNaN(rupeesToPaise(txt[k]!)))
  const rent = txt.hra_rent_annual_paise ? rupeesToPaise(txt.hra_rent_annual_paise) : 0
  const panError = pan
    ? (/^[A-Z]{5}[0-9]{4}[A-Z]$/.test(pan) ? undefined : 'Use the format ABCDE1234F')
    : (rent > LANDLORD_PAN_ABOVE_PAISE ? 'Landlord PAN is required when annual rent is above ₹1,00,000' : undefined)
  const save = useMutation({ mutationFn: () => {
    const declarations = { ...empty, hra_metro: metro, landlord_pan: pan || undefined } as Record<string, number | boolean | string | undefined>
    FIELDS.forEach(([k]) => { declarations[k] = txt[k] ? rupeesToPaise(txt[k]!) : 0 })
    return payrollApi.submitDecl({ regime, declarations: declarations as unknown as DeclDoc }) },
    onSuccess: () => { toast.success('Declaration submitted for verification'); void qc.invalidateQueries({ queryKey: ['payroll', 'my-decl'] }) }, onError: toast.error })
  const cur = st.data?.current
  const d = dc.data?.declaration
  return (<>
    <PageHeader title="My Salary & Tax" crumbs={[{ label: 'Payroll' }]} />
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2 [&>*]:min-w-0">
      <Card><CardHeader title="Salary structure" subtitle={cur ? `Effective ${fmtDate(cur.effective_from)}` : undefined} /><CardBody>
        {st.isLoading ? <PageLoader /> : !cur ? <EmptyState title="Not assigned yet" description="HR has not fixed your salary structure." /> : <>
          <div className="mb-3 grid grid-cols-3 gap-3 text-small"><div><div className="text-caption text-ink-muted">Gross / month</div>{fmtPaise(cur.monthly_gross_paise)}</div><div><div className="text-caption text-ink-muted">Net / month</div>{fmtPaise(cur.monthly_net_paise)}</div><div><div className="text-caption text-ink-muted">Annual CTC</div>{fmtPaise(cur.annual_ctc_paise)}</div></div>
          <LinesTable lines={(cur.components ?? []).map((c) => ({ code: c.head_code, name: c.head_name ?? c.head_code, type: 'EARNING', amount_paise: c.amount_paise }))} /></>}</CardBody></Card>
      <Card><CardHeader title={`Tax declaration ${dc.data?.financial_year ?? ''}`} action={d && <Badge tone={d.verification_status === 'VERIFIED' ? 'success' : d.verification_status === 'REJECTED' ? 'danger' : 'warning'}>{d.verification_status.toLowerCase()}</Badge>} />
        <CardBody className="space-y-4">
          {d?.verification_status === 'REJECTED' && d.remarks && <p role="alert" className="text-small text-danger">Rejected: {d.remarks}</p>}
          <Select label="Tax regime" placeholder={null} value={regime} onChange={(e) => setRegime(e.target.value)} options={[{ value: 'NEW', label: 'New regime' }, { value: 'OLD', label: 'Old regime' }]} />
          <div className="grid gap-3 sm:grid-cols-2">{FIELDS.map(([k, l]) => (<Input key={k} label={l} inputMode="decimal" value={txt[k] ?? ''} onChange={(e) => setTxt({ ...txt, [k]: e.target.value })} error={txt[k] && Number.isNaN(rupeesToPaise(txt[k]!)) ? 'Enter a valid amount' : undefined} />))}</div>
          <Input label="Landlord PAN (for rent)" value={pan} maxLength={10} onChange={(e) => setPan(e.target.value.toUpperCase())} error={panError} hint="Required when annual rent is above ₹1,00,000" />
          <Checkbox label="Metro city (50% HRA exemption)" hint="Delhi, Mumbai, Kolkata or Chennai" aria-label="Metro city (50% HRA exemption)" checked={metro} onChange={(e) => setMetro(e.target.checked)} />
          <p className="text-caption text-ink-muted">Deductions apply only under the old regime. Upload a proof for each section below; HR approves the amounts used for tax.</p>
          <div className="flex justify-end"><Button disabled={bad || !!panError} loading={save.isPending} onClick={() => save.mutate()}>Submit declaration</Button></div>
          {(dc.data?.projection.length ?? 0) > 0 && (<div><h3 className="mb-1 text-small font-medium">Estimated tax by regime</h3><table className="w-full text-small"><caption className="sr-only">Regime comparison</caption>
            <thead><tr className="text-left text-ink-muted"><th className="font-medium">Regime</th><th className="text-right font-medium">Annual tax</th><th className="text-right font-medium">Monthly TDS</th></tr></thead>
            <tbody>{dc.data!.projection.map((p) => <tr key={p.regime}><td>{p.regime}</td><td className="text-right tabular-nums">{fmtPaise(p.annual_tax_paise)}</td><td className="text-right tabular-nums">{fmtPaise(p.monthly_tds_paise)}</td></tr>)}</tbody></table></div>)}
        </CardBody></Card>
      {dc.data && <div className="lg:col-span-2"><MyTaxProofs data={dc.data} /></div>}
    </div>
  </>)
}
