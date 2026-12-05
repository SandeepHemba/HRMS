import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge } from '@/components/ui/Badge'
import { IconButton } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { Input } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { financeApi, type ExpenseHead, type LoanHead } from '@/lib/api/finance'
import { fmtPaise, paiseToRupees } from '@/lib/money'
import { RupeeInput, label, pctBps } from './shared'

const active = (v: boolean) => <Badge tone={v ? 'success' : 'neutral'}>{v ? 'Active' : 'Inactive'}</Badge>

function LoanHeads() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['fin', 'loan-heads'], queryFn: () => financeApi.loanHeads('admin') })
  const [edit, setEdit] = useState<Partial<LoanHead> | null>(null)
  const [f, setF] = useState({ code: '', name: '', category: 'LOAN', max: '', tenure: '12', rate: '0', method: 'REDUCING', service: '0', active: true })
  const open = (h?: LoanHead) => {
    setEdit(h ?? {})
    setF(h ? { code: h.code, name: h.name, category: h.category, max: paiseToRupees(h.max_amount_paise), tenure: String(h.max_tenure_months), rate: String(h.annual_interest_rate_bps / 100), method: h.interest_method, service: String(h.min_service_months), active: h.is_active }
      : { code: '', name: '', category: 'LOAN', max: '', tenure: '12', rate: '0', method: 'REDUCING', service: '0', active: true })
  }
  const save = useMutation({
    mutationFn: () => financeApi.saveLoanHead(edit?.id, { code: edit?.id ? undefined : f.code.trim().toUpperCase(), name: f.name, category: f.category, max_amount_paise: Math.round(Number(f.max) * 100), max_tenure_months: Number(f.tenure),
      annual_interest_rate_bps: Math.round(Number(f.rate) * 100), interest_method: f.method, min_service_months: Number(f.service), is_active: f.active }),
    onSuccess: () => { toast.success('Saved'); setEdit(null); void qc.invalidateQueries({ queryKey: ['fin', 'loan-heads'] }) }, onError: toast.error,
  })
  const cols: ColumnDef<LoanHead, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } },
    { accessorKey: 'category', header: 'Type', cell: (c) => label(c.getValue<string>()) },
    { accessorKey: 'max_amount_paise', header: 'Max amount', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: LoanHead) => r.max_amount_paise / 100 } },
    { accessorKey: 'max_tenure_months', header: 'Max months' },
    { accessorKey: 'annual_interest_rate_bps', header: 'Interest', cell: (c) => `${pctBps(c.getValue<number>())} ${label(c.row.original.interest_method)}` },
    { accessorKey: 'min_service_months', header: 'Min service (mo)' }, { accessorKey: 'is_active', header: 'Status', cell: (c) => active(c.getValue<boolean>()) },
  ]
  return (<>
    <DataTable<LoanHead> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Loan heads" onAdd={() => open()} addLabel="Add loan / advance head"
      rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? 'Edit loan / advance head' : 'New loan / advance head'}
      footer={<ModalActions onCancel={() => setEdit(null)} loading={save.isPending} disabled={!f.name.trim() || (!edit?.id && !f.code.trim()) || !(Number(f.max) > 0)} onSubmit={() => save.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label="Code" value={f.code} disabled={!!edit?.id} maxLength={20} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} hint={edit?.id ? 'Codes cannot be changed' : 'Short unique code, e.g. PL'} />
        <Input label="Name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
        <Select label="Type" placeholder={null} value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} options={[{ value: 'LOAN', label: 'Loan' }, { value: 'SALARY_ADVANCE', label: 'Salary advance' }]} />
        <RupeeInput label="Max amount (₹)" value={f.max} onChange={(v) => setF({ ...f, max: v })} />
        <Input label="Max tenure (months)" type="number" min={1} value={f.tenure} onChange={(e) => setF({ ...f, tenure: e.target.value })} />
        <Input label="Annual interest (%)" inputMode="decimal" value={f.rate} onChange={(e) => setF({ ...f, rate: e.target.value })} />
        <Select label="Interest method" placeholder={null} value={f.method} onChange={(e) => setF({ ...f, method: e.target.value })} options={[{ value: 'REDUCING', label: 'Reducing balance' }, { value: 'FLAT', label: 'Flat' }]} />
        <Input label="Min service (months)" type="number" min={0} value={f.service} onChange={(e) => setF({ ...f, service: e.target.value })} />
        <Checkbox label="Active" variant="switch" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} />
      </div>
    </Modal>
  </>)
}

const TYPES = ['GENERAL_REIMBURSEMENT', 'TRAVEL_ACTUAL', 'TRAVEL_PER_KM', 'TRAVEL_FIXED_ALLOWANCE', 'FOOD', 'MATERIAL_PURCHASE']

function ExpenseHeads() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['fin', 'expense-heads'], queryFn: () => financeApi.expenseHeads('admin') })
  const [edit, setEdit] = useState<Partial<ExpenseHead> | null>(null)
  const [f, setF] = useState({ code: '', name: '', type: 'GENERAL_REIMBURSEMENT', rate: '', fixed: '', max: '', receipt: true, active: true })
  const open = (h?: ExpenseHead) => {
    setEdit(h ?? {})
    setF(h ? { code: h.code, name: h.name, type: h.expense_type, rate: h.rate_per_km_paise ? paiseToRupees(h.rate_per_km_paise) : '', fixed: h.fixed_allowance_paise ? paiseToRupees(h.fixed_allowance_paise) : '', max: h.max_limit_paise ? paiseToRupees(h.max_limit_paise) : '', receipt: h.requires_receipt, active: h.is_active }
      : { code: '', name: '', type: 'GENERAL_REIMBURSEMENT', rate: '', fixed: '', max: '', receipt: true, active: true })
  }
  const p = (s: string) => Math.round(Number(s || 0) * 100)
  const save = useMutation({
    mutationFn: () => financeApi.saveExpenseHead(edit?.id, { code: edit?.id ? undefined : f.code.trim().toUpperCase(), name: f.name, expense_type: f.type, rate_per_km_paise: f.type === 'TRAVEL_PER_KM' ? p(f.rate) : 0,
      fixed_allowance_paise: f.type === 'TRAVEL_FIXED_ALLOWANCE' ? p(f.fixed) : 0, max_limit_paise: p(f.max), requires_receipt: f.receipt, is_active: f.active }),
    onSuccess: () => { toast.success('Saved'); setEdit(null); void qc.invalidateQueries({ queryKey: ['fin', 'expense-heads'] }) }, onError: toast.error,
  })
  const cols: ColumnDef<ExpenseHead, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } },
    { accessorKey: 'expense_type', header: 'Type', cell: (c) => label(c.getValue<string>()) },
    { id: 'rate', header: 'Rate / allowance', cell: (c) => { const r = c.row.original; return r.rate_per_km_paise ? `${fmtPaise(r.rate_per_km_paise)} / km` : r.fixed_allowance_paise ? fmtPaise(r.fixed_allowance_paise) : '—' } },
    { accessorKey: 'max_limit_paise', header: 'Limit', cell: (c) => (c.getValue<number>() ? fmtPaise(c.getValue<number>()) : 'None') },
    { accessorKey: 'requires_receipt', header: 'Receipt', cell: (c) => (c.getValue<boolean>() ? 'Required' : 'Optional') },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => active(c.getValue<boolean>()) },
  ]
  return (<>
    <DataTable<ExpenseHead> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Expense heads" onAdd={() => open()} addLabel="Add expense / travel head"
      rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? 'Edit expense head' : 'New expense head'}
      footer={<ModalActions onCancel={() => setEdit(null)} loading={save.isPending} disabled={!f.name.trim() || (!edit?.id && !f.code.trim()) || (f.type === 'TRAVEL_PER_KM' && !(Number(f.rate) > 0)) || (f.type === 'TRAVEL_FIXED_ALLOWANCE' && !(Number(f.fixed) > 0))} onSubmit={() => save.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label="Code" value={f.code} disabled={!!edit?.id} maxLength={20} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} hint={edit?.id ? 'Codes cannot be changed' : 'Short unique code, e.g. KM'} />
        <Input label="Name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
        <Select label="Type" placeholder={null} value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} options={TYPES.map((t) => ({ value: t, label: label(t) }))} wrapperClassName="sm:col-span-2" />
        {f.type === 'TRAVEL_PER_KM' && <Input label="Rate per km (₹)" inputMode="decimal" value={f.rate} onChange={(e) => setF({ ...f, rate: e.target.value })} />}
        {f.type === 'TRAVEL_FIXED_ALLOWANCE' && <Input label="Fixed allowance (₹)" inputMode="decimal" value={f.fixed} onChange={(e) => setF({ ...f, fixed: e.target.value })} />}
        <Input label="Limit per line (₹)" inputMode="decimal" value={f.max} onChange={(e) => setF({ ...f, max: e.target.value })} hint="Leave empty for no limit" />
        <Checkbox label="Receipt required" variant="switch" checked={f.receipt} onChange={(e) => setF({ ...f, receipt: e.target.checked })} />
        <Checkbox label="Active" variant="switch" checked={f.active} onChange={(e) => setF({ ...f, active: e.target.checked })} />
      </div>
    </Modal>
  </>)
}

export function FinanceHeadsPage() {
  return (<>
    <PageHeader title="Loan & Expense Heads" crumbs={[{ label: 'Finance' }]} subtitle="Policies employees choose from when they apply for loans, advances or claim expenses." />
    <Tabs tabs={[{ id: 'loans', label: 'Loans & advances', content: <div className="pt-4"><LoanHeads /></div> }, { id: 'expenses', label: 'Expense & travel', content: <div className="pt-4"><ExpenseHeads /></div> }]} />
  </>)
}
