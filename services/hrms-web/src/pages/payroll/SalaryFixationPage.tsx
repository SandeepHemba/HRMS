import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Plus, Trash2, Wallet } from 'lucide-react'
import { useEffect, useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Button, IconButton } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { employeeApi } from '@/lib/api/endpoints'
import { payrollApi, type Component, type Preview, type Profile } from '@/lib/api/payroll'
import type { Employee } from '@/lib/api/types'
import { fmtDate, fullName } from '@/lib/format'
import { SalaryTemplates } from './SalaryTemplates'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'

export function LinesTable({ lines }: { lines: { code: string; name: string; type: string; amount_paise: number }[] }) {
  return (
    <div className="overflow-x-auto"><table className="w-full text-small"><caption className="sr-only">Salary breakup</caption>
      <thead><tr className="border-b border-line-soft text-left text-ink-muted"><th className="py-1.5 pr-3 font-medium">Head</th><th className="py-1.5 pr-3 font-medium">Type</th><th className="py-1.5 text-right font-medium">Amount</th></tr></thead>
      <tbody>{lines.map((l) => (<tr key={l.code} className="border-b border-line-soft/60"><td className="py-1.5 pr-3">{l.name}</td><td className="py-1.5 pr-3 text-ink-muted">{l.type.replace('_', ' ').toLowerCase()}</td><td className="py-1.5 text-right tabular-nums">{fmtPaise(l.amount_paise)}</td></tr>))}</tbody></table></div>
  )
}

interface Row { head_code: string; rupees: string; formula: string }

/** A formula made of one number is an amount the admin typed over a calculated head. */
const PLAIN_NUMBER = /^\d+(\.\d{1,2})?$/

function StructureEditor({ emp }: { emp: Employee }) {
  const qc = useQueryClient(); const toast = useToast()
  const heads = useQuery({ queryKey: ['payroll', 'heads'], queryFn: payrollApi.heads })
  const doc = useQuery({ queryKey: ['payroll', 'structure', emp.id], queryFn: () => payrollApi.structure(emp.id) })
  const [rows, setRows] = useState<Row[]>([])
  const [from, setFrom] = useState('')
  const [note, setNote] = useState('')
  const [preview, setPreview] = useState<Preview | null>(null)
  const earnable = (heads.data?.items ?? []).filter((h) => h.is_active && h.head_type === 'EARNING')
  useEffect(() => {
    const comps = doc.data?.current?.components
    // calculated heads keep an empty amount, so that changing Basic recalculates them on the revision
    if (comps && heads.data) setRows(comps.map((c) => {
      const override = c.formula_override ?? ''
      if (PLAIN_NUMBER.test(override)) return { head_code: c.head_code, rupees: override, formula: '' }
      const fixed = !override && heads.data.items.find((h) => h.code === c.head_code)?.calculation_type === 'FIXED'
      return { head_code: c.head_code, rupees: fixed ? paiseToRupees(c.amount_paise) : '', formula: override }
    }))
  }, [doc.data?.current?.id, !heads.data]) // eslint-disable-line react-hooks/exhaustive-deps
  const calculated = (code: string) => { const t = heads.data?.items.find((h) => h.code === code)?.calculation_type; return !!t && t !== 'FIXED' }
  /** What is wrong with a row's amount, if anything; a mistyped amount must never be saved as zero. */
  const amountError = (r: Row) => {
    if (!r.head_code) return undefined
    if (r.rupees.trim() === '') return calculated(r.head_code) || r.formula.trim() ? undefined : 'Enter the amount'
    return Number.isNaN(rupeesToPaise(r.rupees)) ? 'Enter rupees, e.g. 12500 or 12500.50' : undefined
  }
  // an amount typed for a calculated head is sent as its override, which the server applies instead of the head's formula
  const component = (r: Row): Component => {
    const paise = r.rupees.trim() ? rupeesToPaise(r.rupees) : 0
    const override = r.formula.trim() || (calculated(r.head_code) && r.rupees.trim() ? paiseToRupees(paise) : '')
    return { head_code: r.head_code, amount_paise: paise, formula_override: override || null }
  }
  const body = () => ({ effective_from: from, note, components: rows.filter((r) => r.head_code).map(component) })
  const prev = useMutation({ mutationFn: () => payrollApi.previewStructure(emp.id, body()), onSuccess: (d) => setPreview(d.preview ?? null), onError: toast.error })
  const save = useMutation({ mutationFn: () => payrollApi.assignStructure(emp.id, body()), onSuccess: () => { toast.success('Salary structure saved'); void qc.invalidateQueries({ queryKey: ['payroll', 'structure', emp.id] }) }, onError: toast.error })
  const set = (i: number, p: Partial<Row>) => { setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r))); setPreview(null) }
  const ready = !!from && rows.some((r) => r.head_code) && !rows.some(amountError)
  return (
    <div className="space-y-4">
      {doc.data?.current && <p className="text-small text-ink-muted">Current: {fmtPaise(doc.data.current.monthly_gross_paise)} gross / month, annual CTC {fmtPaise(doc.data.current.annual_ctc_paise)}, effective {fmtDate(doc.data.current.effective_from)}.</p>}
      <div className="grid gap-3 sm:grid-cols-2"><DatePicker label="Effective from" required value={from} onChange={(e) => { setFrom(e.target.value); setPreview(null) }} hint="A date after the 1st pro-rates that month between the old and new salary" />
        <Input label="Note" value={note} onChange={(e) => setNote(e.target.value)} maxLength={200} /></div>
      <div className="space-y-2">
        {rows.map((r, i) => (
          <div key={i} className="grid grid-cols-2 items-start gap-2 rounded border border-line-soft p-2 sm:grid-cols-[1fr_9rem_1fr_auto] sm:border-0 sm:p-0">
            <Select wrapperClassName="col-span-2 sm:col-span-1" label="Head" placeholder="Select head" value={r.head_code} onChange={(e) => set(i, { head_code: e.target.value })} options={earnable.map((h) => ({ value: h.code, label: `${h.name} (${h.code})` }))} />
            <Input label="Amount (₹)" inputMode="decimal" value={r.rupees} onChange={(e) => set(i, { rupees: e.target.value })} error={amountError(r)}
              disabled={!!r.formula.trim()} hint={r.formula.trim() ? 'Set by the formula' : calculated(r.head_code) ? 'Empty: calculated' : undefined} />
            <Input wrapperClassName="col-span-2 sm:col-span-1" label="Formula override" value={r.formula} onChange={(e) => set(i, { formula: e.target.value })} hint="Optional" />
            <IconButton label="Remove row" className="mt-2 justify-self-end" onClick={() => { setRows(rows.filter((_, j) => j !== i)); setPreview(null) }}><Trash2 className="size-4 text-danger" /></IconButton>
          </div>))}
        <Button variant="text" icon={<Plus className="size-4" />} onClick={() => setRows([...rows, { head_code: '', rupees: '', formula: '' }])}>Add component</Button>
      </div>
      <div className="flex flex-wrap gap-2"><Button variant="outlined" disabled={!ready} loading={prev.isPending} onClick={() => prev.mutate()}>Preview</Button>
        <Button disabled={!ready} loading={save.isPending} onClick={() => save.mutate()}>Save structure</Button></div>
      {preview && (
        <Card><CardHeader title="Preview" subtitle="Not saved until you press Save structure" /><CardBody>
          <div className="mb-3 grid grid-cols-2 gap-3 sm:grid-cols-4">{([['Gross / month', preview.monthly_gross_paise], ['Deductions', preview.monthly_deductions_paise], ['Net / month', preview.monthly_net_paise], ['Annual CTC', preview.annual_ctc_paise]] as const).map(([l, v]) => (
            <div key={l}><div className="text-caption text-ink-muted">{l}</div><div className="text-h6 tabular-nums">{fmtPaise(v)}</div></div>))}</div>
          {preview.warnings.map((w) => <p key={w} role="alert" className="mb-1 text-small text-warning">{w}</p>)}
          <LinesTable lines={preview.lines} /></CardBody></Card>)}
      {(doc.data?.history.length ?? 0) > 0 && (<Card><CardHeader title="Revision history" /><CardBody>
        <ul className="space-y-1 text-small">{doc.data!.history.map((h) => <li key={h.id}>{fmtDate(h.effective_from)} to {h.effective_to ? fmtDate(h.effective_to) : 'now'}: {fmtPaise(h.monthly_gross_paise)} gross{h.note ? ` · ${h.note}` : ''}</li>)}</ul></CardBody></Card>)}
    </div>
  )
}

function ProfileEditor({ emp }: { emp: Employee }) {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['payroll', 'profile', emp.id], queryFn: () => payrollApi.profile(emp.id) })
  const [f, setF] = useState({ pan: '', uan: '', esic_no: '', state_code: '', bank_name: '', bank_account: '', ifsc: '' })
  useEffect(() => { const p: Profile | undefined = q.data; if (p) setF({ pan: p.pan ?? '', uan: p.uan ?? '', esic_no: p.esic_no ?? '', state_code: p.state_code ?? '', bank_name: p.bank_name ?? '', bank_account: '', ifsc: p.ifsc ?? '' }) }, [q.data])
  const save = useMutation({ mutationFn: () => payrollApi.putProfile(emp.id, f), onSuccess: () => { toast.success('Payroll profile saved'); void qc.invalidateQueries({ queryKey: ['payroll', 'profile', emp.id] }) }, onError: toast.error })
  const s = (k: keyof typeof f) => ({ value: f[k], onChange: (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value }) })
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <Input label="PAN" maxLength={10} {...s('pan')} /><Input label="UAN" maxLength={12} {...s('uan')} /><Input label="ESIC number" maxLength={17} {...s('esic_no')} />
      <Input label="State code (for PT / LWF)" maxLength={2} hint="e.g. 29 for Karnataka" {...s('state_code')} />
      <Input label="Bank name" {...s('bank_name')} /><Input label="IFSC" maxLength={11} {...s('ifsc')} />
      <Input label="Bank account number" {...s('bank_account')} inputMode="numeric" hint={q.data?.bank_account_last4 ? `On file: ending ${q.data.bank_account_last4}. Leave empty to keep it.` : 'Stored encrypted'} />
      <div className="sm:col-span-2 flex justify-end"><Button loading={save.isPending} onClick={() => save.mutate()}>Save profile</Button></div>
    </div>
  )
}

function IndividualFixation() {
  const [sel, setSel] = useState<Employee | null>(null)
  const q = useQuery({ queryKey: ['employees', 'payroll-list'], queryFn: () => employeeApi.list({ status: 'ACTIVE', page_size: 100 }) })
  const cols: ColumnDef<Employee, any>[] = [
    { accessorKey: 'emp_code', header: 'Employee ID', meta: { filter: 'text' } },
    { id: 'name', header: 'Name', accessorFn: (r) => fullName(r), meta: { filter: 'text' } },
    { accessorKey: 'designation', header: 'Designation' }, { accessorKey: 'department', header: 'Department' },
  ]
  return (<>
    <DataTable<Employee> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Salary fixation"
      rowActions={(r) => <IconButton label={`Fix salary for ${fullName(r)}`} onClick={() => setSel(r)}><Wallet className="size-4" /></IconButton>} />
    <Modal open={!!sel} onClose={() => setSel(null)} size="lg" title={sel ? `${fullName(sel)} · ${sel.emp_code}` : ''}>
      {sel && <Tabs tabs={[{ id: 's', label: 'Salary structure', content: <StructureEditor emp={sel} /> }, { id: 'p', label: 'Payroll profile', content: <ProfileEditor emp={sel} /> }]} />}
    </Modal>
  </>)
}

export function SalaryFixationPage() {
  return (<>
    <PageHeader title="Salary Fixation" crumbs={[{ label: 'Payroll' }]} subtitle="Assign salary structures and payroll details to employees, one by one or for a whole group." />
    <Tabs tabs={[{ id: 'one', label: 'Individual', content: <div className="pt-4"><IndividualFixation /></div> }, { id: 'groups', label: 'Group templates', content: <div className="pt-4"><SalaryTemplates /></div> }]} />
  </>)
}
