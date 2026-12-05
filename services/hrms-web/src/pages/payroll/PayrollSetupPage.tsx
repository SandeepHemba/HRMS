import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Checkbox } from '@/components/ui/Checkbox'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type FormulaCheck, type Head, type HeadInput, type Settings, type Slab, type Statutory, type TaxParams } from '@/lib/api/payroll'
import { fmtDate } from '@/lib/format'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'

const opts = (a: string[]) => a.map((v) => ({ value: v, label: v.replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase()) }))

function SettingsTab() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['payroll', 'settings'], queryFn: payrollApi.settings })
  const cur = q.data?.items.find((s) => !s.location_id)
  const [f, setF] = useState<Partial<Settings>>({})
  useEffect(() => { if (cur) setF(cur) }, [cur])
  const save = useMutation({ mutationFn: () => payrollApi.putSettings({ days_basis: f.days_basis, rounding_mode: f.rounding_mode, attendance_cutoff_day: Number(f.attendance_cutoff_day), default_tax_regime: f.default_tax_regime, ot_multiplier_bp: Number(f.ot_multiplier_bp) }),
    onSuccess: () => { toast.success('Payroll settings saved'); void qc.invalidateQueries({ queryKey: ['payroll', 'settings'] }) }, onError: toast.error })
  return (
    <Card><CardHeader title="Pay cycle" subtitle="Applies to every location unless an employee has a location override." />
      <CardBody>
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <Select label="Days basis" placeholder={null} value={f.days_basis ?? ''} onChange={(e) => setF({ ...f, days_basis: e.target.value })} options={opts(['CALENDAR_DAYS', 'FIXED_30', 'FIXED_26'])} />
          <Select label="Rounding" placeholder={null} value={f.rounding_mode ?? ''} onChange={(e) => setF({ ...f, rounding_mode: e.target.value })} options={opts(['NEAREST_RUPEE', 'ROUND_UP', 'ROUND_DOWN', 'EXACT_2_DECIMALS'])} />
          <Input type="number" label="Attendance cut-off day" min={1} max={31} value={f.attendance_cutoff_day ?? ''} onChange={(e) => setF({ ...f, attendance_cutoff_day: Number(e.target.value) })} hint="Last attendance day counted in the month" />
          <Select label="Default tax regime" placeholder={null} value={f.default_tax_regime ?? ''} onChange={(e) => setF({ ...f, default_tax_regime: e.target.value as 'NEW' | 'OLD' })} options={opts(['NEW', 'OLD'])} />
          <Input type="number" label="Overtime multiplier (basis points)" step={5000} value={f.ot_multiplier_bp ?? ''} onChange={(e) => setF({ ...f, ot_multiplier_bp: Number(e.target.value) })} hint="20000 = 2x" />
        </div>
        <div className="mt-4 flex justify-end"><Button loading={save.isPending} onClick={() => save.mutate()}>Save settings</Button></div>
      </CardBody></Card>
  )
}

function FormulaModal({ head, heads, onClose }: { head: Head | 'new'; heads: Head[]; onClose: () => void }) {
  const qc = useQueryClient(); const toast = useToast()
  const h = head === 'new' ? null : head
  const [f, setF] = useState<HeadInput>(() => h ? { name: h.name, head_type: h.head_type, calculation_type: h.calculation_type, formula_expression: h.formula_expression, is_taxable: h.is_taxable, is_pf_wage: h.is_pf_wage, is_esi_wage: h.is_esi_wage, is_pt_wage: h.is_pt_wage, rounding_mode: h.rounding_mode, display_order: h.display_order, is_active: h.is_active }
    : { code: '', name: '', head_type: 'EARNING', calculation_type: 'FIXED', formula_expression: '', is_taxable: true, is_pf_wage: false, is_esi_wage: true, is_pt_wage: true, display_order: 100, is_active: true })
  const [check, setCheck] = useState<FormulaCheck | null>(null)
  const [sample, setSample] = useState('10000')
  const isFormula = f.calculation_type === 'FORMULA' || f.calculation_type === 'PERCENTAGE_OF_HEAD'
  const system = h?.is_system ?? false
  const run = useMutation({ mutationFn: () => {
    const p = rupeesToPaise(sample) || 1000000
    const s: Record<string, number> = {}; heads.forEach((x) => { s[x.code] = p })
    return payrollApi.validate(f.formula_expression ?? '', s) }, onSuccess: setCheck, onError: toast.error })
  const save = useMutation({ mutationFn: () => h ? payrollApi.updateHead(h.id, f) : payrollApi.createHead(f),
    onSuccess: () => { toast.success('Salary head saved'); void qc.invalidateQueries({ queryKey: ['payroll', 'heads'] }); onClose() }, onError: toast.error })
  const set = (p: Partial<HeadInput>) => setF({ ...f, ...p })
  return (
    <Modal open onClose={onClose} title={h ? `Edit ${h.code}` : 'Add salary head'} size="lg"
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        {!h && <Input label="Code" required value={f.code ?? ''} onChange={(e) => set({ code: e.target.value.toUpperCase() })} maxLength={20} hint="Used in formulas, e.g. SPL_ALLOW" />}
        <Input label="Name" required value={f.name} onChange={(e) => set({ name: e.target.value })} maxLength={80} />
        <Select label="Head type" placeholder={null} disabled={system} value={f.head_type} onChange={(e) => set({ head_type: e.target.value })} options={opts(['EARNING', 'DEDUCTION', 'EMPLOYER_CONTRIBUTION'])} />
        <Select label="Calculation" placeholder={null} disabled={system} value={f.calculation_type} onChange={(e) => set({ calculation_type: e.target.value })} options={opts(['FIXED', 'PERCENTAGE_OF_HEAD', 'FORMULA', 'STATUTORY'])} />
        {isFormula && (
          <div className="sm:col-span-2 space-y-2">
            <Textarea label="Formula (amounts in rupees)" rows={2} value={f.formula_expression ?? ''} onChange={(e) => { set({ formula_expression: e.target.value }); setCheck(null) }}
              hint="Operators + - * / ( ), functions MIN MAX ROUND IF; reference other heads by code." />
            <div className="flex flex-wrap gap-1" aria-label="Insert head">
              {heads.filter((x) => x.id !== h?.id && x.head_type === 'EARNING').map((x) => (
                <button key={x.id} type="button" className="rounded border border-line px-2 py-0.5 text-caption hover:bg-primary/5" onClick={() => set({ formula_expression: `${f.formula_expression ?? ''}${x.code}` })}>{x.code}</button>))}
            </div>
            <div className="flex flex-wrap items-end gap-2">
              <Input label="Sample value per head (₹)" wrapperClassName="w-48" value={sample} onChange={(e) => setSample(e.target.value)} inputMode="decimal" />
              <Button variant="outlined" loading={run.isPending} onClick={() => run.mutate()} disabled={!f.formula_expression}>Validate</Button>
            </div>
            {check && (check.valid
              ? <p role="status" className="text-small text-success">Valid. Result with the sample: {fmtPaise(check.result_paise)}. Uses: {check.references.join(', ') || 'no heads'}.</p>
              : <p role="alert" className="text-small text-danger">{check.error ?? 'Invalid formula'}{check.unknown_heads.length > 0 && ` (unknown: ${check.unknown_heads.join(', ')})`}</p>)}
          </div>)}
        <Select label="Rounding" value={f.rounding_mode ?? ''} onChange={(e) => set({ rounding_mode: e.target.value || null })} placeholder="Company default" options={opts(['NEAREST_RUPEE', 'ROUND_UP', 'ROUND_DOWN', 'EXACT_2_DECIMALS'])} />
        <Input type="number" label="Display order" value={f.display_order ?? 0} onChange={(e) => set({ display_order: Number(e.target.value) })} />
        <div className="sm:col-span-2 grid gap-2 sm:grid-cols-2">
          <Checkbox label="Taxable" checked={!!f.is_taxable} onChange={(e) => set({ is_taxable: e.target.checked })} />
          <Checkbox label="Counts for PF wage" checked={!!f.is_pf_wage} onChange={(e) => set({ is_pf_wage: e.target.checked })} />
          <Checkbox label="Counts for ESIC wage" checked={!!f.is_esi_wage} onChange={(e) => set({ is_esi_wage: e.target.checked })} />
          <Checkbox label="Counts for PT wage" checked={!!f.is_pt_wage} onChange={(e) => set({ is_pt_wage: e.target.checked })} />
          <Checkbox variant="switch" label="Active" checked={!!f.is_active} onChange={(e) => set({ is_active: e.target.checked })} />
        </div>
      </div>
    </Modal>
  )
}

function HeadsTab() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['payroll', 'heads'], queryFn: payrollApi.heads })
  const [edit, setEdit] = useState<Head | 'new' | null>(null)
  const [del, setDel] = useState<Head | null>(null)
  const rm = useMutation({ mutationFn: (x: Head) => payrollApi.deleteHead(x.id), onSuccess: () => { toast.success('Head removed'); setDel(null); void qc.invalidateQueries({ queryKey: ['payroll', 'heads'] }) }, onError: toast.error })
  const cols: ColumnDef<Head, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } },
    { accessorKey: 'head_type', header: 'Type', cell: (c) => <Badge tone={c.getValue() === 'EARNING' ? 'success' : c.getValue() === 'DEDUCTION' ? 'danger' : 'info'}>{String(c.getValue()).replace('_', ' ').toLowerCase()}</Badge> },
    { accessorKey: 'calculation_type', header: 'Calculation', cell: (c) => String(c.getValue()).replace(/_/g, ' ').toLowerCase() },
    { accessorKey: 'formula_expression', header: 'Formula', cell: (c) => <code className="text-caption">{c.getValue<string | null>() ?? '—'}</code> },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <Badge tone={c.getValue() ? 'success' : 'neutral'}>{c.getValue() ? 'Active' : 'Inactive'}</Badge>, meta: { exportValue: (r: Head) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <DataTable<Head> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} onAdd={() => setEdit('new')} exportName="Salary heads"
      rowActions={(r) => <><IconButton label={`Edit ${r.code}`} onClick={() => setEdit(r)}><Pencil className="size-4" /></IconButton>
        {!r.is_system && <IconButton label={`Delete ${r.code}`} onClick={() => setDel(r)}><Trash2 className="size-4 text-danger" /></IconButton>}</>} />
    {edit && <FormulaModal head={edit} heads={q.data?.items ?? []} onClose={() => setEdit(null)} />}
    <ConfirmDialog open={!!del} title="Remove salary head?" message={`${del?.code} will be removed (or deactivated if already used).`} confirmLabel="Remove" loading={rm.isPending} onCancel={() => setDel(null)} onConfirm={() => rm.mutate(del!)} />
  </>)
}

function StatutoryTab() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['payroll', 'statutory'], queryFn: payrollApi.statutory })
  const [edit, setEdit] = useState<Statutory | null>(null)
  const [json, setJson] = useState('')
  const [bad, setBad] = useState('')
  const save = useMutation({ mutationFn: () => payrollApi.updateStatutory(edit!.id, { rules_json: JSON.parse(json) }),
    onSuccess: () => { toast.success('Statutory rule saved'); setEdit(null); void qc.invalidateQueries({ queryKey: ['payroll', 'statutory'] }) }, onError: toast.error })
  const cols: ColumnDef<Statutory, any>[] = [
    { accessorKey: 'config_type', header: 'Type', meta: { filter: 'text' } }, { accessorKey: 'state_code', header: 'State' },
    { accessorKey: 'effective_from', header: 'Effective from', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r: Statutory) => r.effective_from } },
    { id: 'rules', header: 'Rules', enableSorting: false, cell: (c) => <code className="line-clamp-1 max-w-xs text-caption">{JSON.stringify(c.row.original.rules_json)}</code>, meta: { exportValue: (r: Statutory) => JSON.stringify(r.rules_json) } },
  ]
  return (<>
    <p className="mb-3 text-small text-ink-muted">PF, ESIC, professional tax and labour welfare fund rules are effective-dated masters. Verify the seeded values with your CA before the first live run.</p>
    <DataTable<Statutory> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Statutory rules"
      rowActions={(r) => <IconButton label={`Edit ${r.config_type} ${r.state_code}`} onClick={() => { setEdit(r); setJson(JSON.stringify(r.rules_json, null, 2)); setBad('') }}><Pencil className="size-4" /></IconButton>} />
    <Modal open={!!edit} onClose={() => setEdit(null)} title={edit ? `${edit.config_type} · ${edit.state_code}` : ''} size="lg"
      footer={<><Button variant="text" onClick={() => setEdit(null)}>Cancel</Button><Button loading={save.isPending} onClick={() => { try { JSON.parse(json); setBad(''); save.mutate() } catch { setBad('Rules must be valid JSON') } }}>Save</Button></>}>
      <Textarea label="Rules (JSON, amounts in paise)" rows={14} value={json} onChange={(e) => setJson(e.target.value)} error={bad || undefined} className="font-mono text-caption" />
    </Modal>
  </>)
}

function TaxTab() {
  const qc = useQueryClient(); const toast = useToast()
  const [fy, setFy] = useState('2026-27')
  const q = useQuery({ queryKey: ['payroll', 'tax', fy], queryFn: () => payrollApi.taxSlabs(fy) })
  const [slab, setSlab] = useState<Slab | null>(null)
  const [vals, setVals] = useState({ from: '', to: '', rate: '' })
  const [param, setParam] = useState<TaxParams | null>(null)
  const inv = () => void qc.invalidateQueries({ queryKey: ['payroll', 'tax'] })
  const saveSlab = useMutation({ mutationFn: () => payrollApi.updateSlab(slab!.id, { from_paise: rupeesToPaise(vals.from), to_paise: vals.to ? rupeesToPaise(vals.to) : null, rate_bp: Math.round(Number(vals.rate) * 100) }),
    onSuccess: () => { toast.success('Slab saved'); setSlab(null); inv() }, onError: toast.error })
  const saveParam = useMutation({ mutationFn: () => payrollApi.putParams(param!), onSuccess: () => { toast.success('Parameters saved'); setParam(null); inv() }, onError: toast.error })
  const cols: ColumnDef<Slab, any>[] = [
    { accessorKey: 'regime', header: 'Regime' },
    { accessorKey: 'from_paise', header: 'From', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Slab) => r.from_paise / 100 } },
    { accessorKey: 'to_paise', header: 'To', cell: (c) => (c.getValue<number | null>() === null ? 'No limit' : fmtPaise(c.getValue<number>())), meta: { exportValue: (r: Slab) => (r.to_paise === null ? '' : r.to_paise / 100) } },
    { accessorKey: 'rate_bp', header: 'Rate', cell: (c) => `${c.getValue<number>() / 100}%`, meta: { exportValue: (r: Slab) => `${r.rate_bp / 100}%` } },
  ]
  return (<>
    <div className="mb-4 flex items-end gap-3"><Select label="Financial year" placeholder={null} wrapperClassName="w-40" value={fy} onChange={(e) => setFy(e.target.value)} options={['2025-26', '2026-27', '2027-28'].map((v) => ({ value: v, label: v }))} /></div>
    <div className="mb-4 grid gap-3 sm:grid-cols-2">
      {(q.data?.params ?? []).map((p) => (
        <Card key={p.regime}><CardHeader title={`${p.regime === 'NEW' ? 'New' : 'Old'} regime parameters`} action={<Button size="sm" variant="outlined" onClick={() => setParam(p)}>Edit</Button>} />
          <CardBody className="grid grid-cols-2 gap-1 text-small"><span className="text-ink-muted">Standard deduction</span><span>{fmtPaise(p.std_deduction_paise)}</span>
            <span className="text-ink-muted">Rebate 87A limit</span><span>{fmtPaise(p.rebate_limit_paise)}</span><span className="text-ink-muted">Rebate max</span><span>{fmtPaise(p.rebate_max_paise)}</span>
            <span className="text-ink-muted">Marginal relief</span><span>{p.marginal_relief ? 'Yes' : 'No'}</span><span className="text-ink-muted">Cess</span><span>{p.cess_bp / 100}%</span></CardBody></Card>))}
    </div>
    <DataTable<Slab> columns={cols} data={q.data?.slabs ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName={`Tax slabs ${fy}`}
      rowActions={(r) => <IconButton label="Edit slab" onClick={() => { setSlab(r); setVals({ from: paiseToRupees(r.from_paise), to: r.to_paise === null ? '' : paiseToRupees(r.to_paise), rate: String(r.rate_bp / 100) }) }}><Pencil className="size-4" /></IconButton>} />
    <Modal open={!!slab} onClose={() => setSlab(null)} title="Edit tax slab" footer={<><Button variant="text" onClick={() => setSlab(null)}>Cancel</Button><Button loading={saveSlab.isPending} onClick={() => saveSlab.mutate()}>Save</Button></>}>
      <div className="grid gap-4 sm:grid-cols-3"><Input label="From (₹)" value={vals.from} onChange={(e) => setVals({ ...vals, from: e.target.value })} inputMode="decimal" />
        <Input label="To (₹)" value={vals.to} onChange={(e) => setVals({ ...vals, to: e.target.value })} inputMode="decimal" hint="Empty = no limit" /><Input label="Rate (%)" value={vals.rate} onChange={(e) => setVals({ ...vals, rate: e.target.value })} inputMode="decimal" /></div>
    </Modal>
    <Modal open={!!param} onClose={() => setParam(null)} title="Edit regime parameters" footer={<><Button variant="text" onClick={() => setParam(null)}>Cancel</Button><Button loading={saveParam.isPending} onClick={() => saveParam.mutate()}>Save</Button></>}>
      {param && <div className="grid gap-4 sm:grid-cols-2">
        {([['std_deduction_paise', 'Standard deduction (₹)'], ['rebate_limit_paise', 'Rebate limit (₹)'], ['rebate_max_paise', 'Rebate maximum (₹)']] as const).map(([k, l]) => (
          <Input key={k} label={l} defaultValue={paiseToRupees(param[k])} inputMode="decimal" onChange={(e) => { const v = rupeesToPaise(e.target.value); if (!Number.isNaN(v)) setParam({ ...param, [k]: v }) }} />))}
        <Input label="Cess (%)" type="number" step="0.5" defaultValue={param.cess_bp / 100} onChange={(e) => setParam({ ...param, cess_bp: Math.round(Number(e.target.value) * 100) })} />
        <Checkbox label="Marginal relief" checked={param.marginal_relief} onChange={(e) => setParam({ ...param, marginal_relief: e.target.checked })} />
      </div>}
    </Modal>
  </>)
}

export function PayrollSetupPage() {
  return (<>
    <PageHeader title="Payroll Setup" crumbs={[{ label: 'Payroll' }]} subtitle="Settings, salary heads, statutory rules and tax slabs. Edits are blocked while a run is open." />
    <Tabs tabs={[{ id: 'settings', label: 'Settings', content: <SettingsTab /> }, { id: 'heads', label: 'Salary heads', content: <HeadsTab /> },
      { id: 'statutory', label: 'Statutory', content: <StatutoryTab /> }, { id: 'tax', label: 'Tax slabs', content: <TaxTab /> }]} />
  </>)
}
