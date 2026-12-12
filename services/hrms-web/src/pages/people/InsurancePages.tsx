import { DatePicker } from '@/components/ui/DatePicker'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil, ShieldCheck, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Card } from '@/components/ui/Card'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { EmptyState } from '@/components/ui/EmptyState'
import { Input } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { peopleApi, type Dependent, type Enrollment, type Policy } from '@/lib/api/people'
import { fmtDate } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import { EmployeeSelect, KV, label } from './shared'
import { RupeeInput } from '@/pages/finance/shared'

const TYPES = ['GROUP_HEALTH', 'GROUP_ACCIDENT', 'TERM_LIFE', 'CUSTOM'].map((v) => ({ value: v, label: label(v) }))
const blank = { policy_number: '', provider_name: '', policy_type: 'GROUP_HEALTH', sum: '', ee: '', er: '', valid_from: '', valid_to: '', is_active: true }

function PoliciesTab() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'policies'], queryFn: peopleApi.policies })
  const [edit, setEdit] = useState<{ id?: string } | null>(null)
  const [f, setF] = useState(blank)
  const paise = (s: string) => (s.trim() === '' ? 0 : Math.round(Number(s.replace(/,/g, '')) * 100))
  const open = (p?: Policy) => {
    setF(p ? { policy_number: p.policy_number, provider_name: p.provider_name, policy_type: p.policy_type, sum: String(p.sum_insured_paise / 100), ee: String(p.employee_premium_paise / 100), er: String(p.employer_premium_paise / 100), valid_from: p.valid_from, valid_to: p.valid_to, is_active: p.is_active } : blank)
    setEdit({ id: p?.id })
  }
  const save = useMutation({
    mutationFn: () => peopleApi.savePolicy(edit?.id, { policy_number: f.policy_number, provider_name: f.provider_name, policy_type: f.policy_type, sum_insured_paise: paise(f.sum), employee_premium_paise: paise(f.ee), employer_premium_paise: paise(f.er), valid_from: f.valid_from, valid_to: f.valid_to, is_active: f.is_active }),
    onSuccess: () => { toast.success('Policy saved'); setEdit(null); void qc.invalidateQueries({ queryKey: ['people'] }) }, onError: toast.error })
  const cols: ColumnDef<Policy, any>[] = [
    { accessorKey: 'policy_number', header: 'Policy no.', meta: { filter: 'text' } }, { accessorKey: 'provider_name', header: 'Provider' },
    { accessorKey: 'policy_type', header: 'Type', cell: (c) => label(c.getValue<string>()) },
    { accessorKey: 'sum_insured_paise', header: 'Sum insured', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'employee_premium_paise', header: 'Employee premium / mo', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'employer_premium_paise', header: 'Employer premium / mo', cell: (c) => fmtPaise(c.getValue<number>()) },
    { id: 'valid', header: 'Valid', accessorFn: (p) => `${fmtDate(p.valid_from)} – ${fmtDate(p.valid_to)}` },
    { accessorKey: 'enrolled', header: 'Enrolled' },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'ACTIVE' : 'CANCELLED'} /> },
  ]
  const ok = f.policy_number.trim() && f.provider_name.trim() && f.valid_from && f.valid_to && !Number.isNaN(paise(f.sum)) && !Number.isNaN(paise(f.ee)) && !Number.isNaN(paise(f.er))
  return (<>
    <DataTable<Policy> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} onAdd={() => open()} emptyTitle="No insurance policies yet"
      rowActions={(r) => <IconButton label={`Edit ${r.policy_number}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? 'Edit policy' : 'New policy'}
      footer={<ModalActions onCancel={() => setEdit(null)} loading={save.isPending} disabled={!ok} onSubmit={() => save.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label="Policy number" value={f.policy_number} onChange={(e) => setF({ ...f, policy_number: e.target.value })} data-autofocus />
        <Input label="Provider" value={f.provider_name} onChange={(e) => setF({ ...f, provider_name: e.target.value })} />
        <Select label="Type" placeholder={null} value={f.policy_type} onChange={(e) => setF({ ...f, policy_type: e.target.value })} options={TYPES} />
        <RupeeInput label="Sum insured (₹)" value={f.sum} onChange={(v) => setF({ ...f, sum: v })} />
        <RupeeInput label="Employee premium / month (₹)" value={f.ee} onChange={(v) => setF({ ...f, ee: v })} hint="Deducted from salary" />
        <RupeeInput label="Employer premium / month (₹)" value={f.er} onChange={(v) => setF({ ...f, er: v })} />
        <DatePicker label="Valid from" value={f.valid_from} onChange={(e) => setF({ ...f, valid_from: e.target.value })} />
        <DatePicker label="Valid to" value={f.valid_to} onChange={(e) => setF({ ...f, valid_to: e.target.value })} />
        <label className="flex items-center gap-2 text-small sm:col-span-2"><input type="checkbox" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} /> Open for enrollment and premium deduction</label>
      </div>
    </Modal>
  </>)
}

function EnrollmentsTab() {
  const qc = useQueryClient(); const toast = useToast()
  const policies = useQuery({ queryKey: ['people', 'policies'], queryFn: peopleApi.policies })
  const [policy, setPolicy] = useState('')
  const q = useQuery({ queryKey: ['people', 'enrollments', policy], queryFn: () => peopleApi.enrollments(policy || undefined) })
  const [open, setOpen] = useState(false)
  const [f, setF] = useState({ policy_id: '', employee_id: '', member_card_number: '', nominee_name: '', nominee_relation: '' })
  const [cancel, setCancel] = useState<Enrollment | null>(null)
  const done = () => { void qc.invalidateQueries({ queryKey: ['people'] }) }
  const enroll = useMutation({ mutationFn: () => peopleApi.enroll(f), onSuccess: () => { toast.success('Employee enrolled'); setOpen(false); done() }, onError: toast.error })
  const stop = useMutation({ mutationFn: (id: string) => peopleApi.cancelEnrollment(id), onSuccess: () => { toast.success('Enrollment cancelled; the premium stops from the next payroll'); setCancel(null); done() }, onError: toast.error })
  const cols: ColumnDef<Enrollment, any>[] = [
    { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'policy_number', header: 'Policy' }, { accessorKey: 'member_card_number', header: 'Member card', cell: (c) => c.getValue<string>() || '—' },
    { accessorKey: 'nominee_name', header: 'Nominee', cell: (c) => c.getValue<string>() || '—' },
    { accessorKey: 'employee_premium_paise', header: 'Premium / mo', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const active = (policies.data?.items ?? []).filter((p) => p.is_active)
  return (<>
    <div className="mb-4 max-w-xs"><Select label="Policy" placeholder="All policies" value={policy} onChange={(e) => setPolicy(e.target.value)} options={(policies.data?.items ?? []).map((p) => ({ value: p.id, label: `${p.policy_number} – ${p.provider_name}` }))} /></div>
    <DataTable<Enrollment> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No enrollments" onAdd={() => { setF({ policy_id: policy || '', employee_id: '', member_card_number: '', nominee_name: '', nominee_relation: '' }); setOpen(true) }} addLabel="Enroll"
      rowActions={(r) => r.status === 'ACTIVE' ? <IconButton label={`Cancel enrollment of ${r.employee_name}`} onClick={() => setCancel(r)}><Trash2 className="size-4" /></IconButton> : null} />
    <Modal open={open} onClose={() => setOpen(false)} title="Enroll an employee"
      footer={<ModalActions onCancel={() => setOpen(false)} submitLabel="Enroll" loading={enroll.isPending} disabled={!f.policy_id || !f.employee_id} onSubmit={() => enroll.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Policy" value={f.policy_id} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, policy_id: e.target.value })} options={active.map((p) => ({ value: p.id, label: `${p.policy_number} – ${p.provider_name}` }))} />
        <div className="sm:col-span-2"><EmployeeSelect value={f.employee_id} onChange={(v) => setF({ ...f, employee_id: v })} /></div>
        <Input label="Member card number" value={f.member_card_number} onChange={(e) => setF({ ...f, member_card_number: e.target.value })} wrapperClassName="sm:col-span-2" />
        <Input label="Nominee" value={f.nominee_name} onChange={(e) => setF({ ...f, nominee_name: e.target.value })} />
        <Input label="Relation" value={f.nominee_relation} onChange={(e) => setF({ ...f, nominee_relation: e.target.value })} />
      </div>
    </Modal>
    <ConfirmDialog open={!!cancel} onCancel={() => setCancel(null)} loading={stop.isPending} confirmLabel="Cancel enrollment" title="Cancel this enrollment?"
      message={cancel ? `${cancel.employee_name} will no longer be covered under ${cancel.policy_number} and the premium stops from the next payroll.` : ''} onConfirm={() => cancel && stop.mutate(cancel.id)} />
  </>)
}

export function InsuranceAdminPage() {
  return (<>
    <PageHeader title="Group Insurance" subtitle="Policies and employee enrollments. The employee share is deducted in payroll as Insurance Premium." />
    <Tabs tabs={[{ id: 'policies', label: 'Policies', content: <PoliciesTab /> }, { id: 'enrollments', label: 'Enrollments', content: <EnrollmentsTab /> }]} />
  </>)
}

/** Employee: insurance cards, nominee and dependents. */
export function MyInsurancePage() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'my-insurance'], queryFn: peopleApi.myInsurance })
  const [sel, setSel] = useState<Enrollment | null>(null)
  const [f, setF] = useState({ name: '', relation: '', deps: [] as Dependent[] })
  const save = useMutation({ mutationFn: () => peopleApi.saveNominee(sel!.id, { nominee_name: f.name, nominee_relation: f.relation, dependents: f.deps.filter((d) => d.name.trim() && d.relation.trim()).map((d) => ({ ...d, dob: d.dob || undefined })) }),
    onSuccess: () => { toast.success('Nominee details saved'); setSel(null); void qc.invalidateQueries({ queryKey: ['people'] }) }, onError: toast.error })
  const setDep = (i: number, p: Partial<Dependent>) => setF({ ...f, deps: f.deps.map((d, j) => (j === i ? { ...d, ...p } : d)) })
  const items = q.data?.items ?? []
  return (<>
    <PageHeader title="My Insurance" subtitle="Your cover, member card, nominee and dependents." />
    {q.isLoading ? null : items.length === 0 ? <EmptyState title="You are not enrolled in any policy" description="HR enrolls you in the company's group policies." /> : (
      <div className="grid gap-4 lg:grid-cols-2">
        {items.map((e) => (
          <Card key={e.id} className="space-y-3 p-4">
            <div className="flex items-start justify-between gap-3">
              <div className="flex items-center gap-3"><span className="grid size-10 place-items-center rounded-full bg-primary-100 text-primary"><ShieldCheck className="size-5" aria-hidden /></span>
                <div><h2 className="text-body font-medium">{label(e.policy_type)}</h2><p className="text-small text-ink-muted">{e.provider_name} · {e.policy_number}</p></div></div>
              <StatusBadge status={e.status} />
            </div>
            <dl className="grid grid-cols-2 gap-3">
              <KV k="Sum insured">{fmtPaise(e.sum_insured_paise)}</KV><KV k="Your premium">{e.employee_premium_paise ? `${fmtPaise(e.employee_premium_paise)} / month` : 'Paid by company'}</KV>
              <KV k="Member card"><span className="font-mono">{e.member_card_number || '—'}</span></KV><KV k="Valid">{fmtDate(e.valid_from)} – {fmtDate(e.valid_to)}</KV>
              <KV k="Nominee">{e.nominee_name ? `${e.nominee_name} (${e.nominee_relation})` : '—'}</KV>
              <KV k="Dependents">{e.dependents?.length ? e.dependents.map((d) => `${d.name} (${d.relation})`).join(', ') : '—'}</KV>
            </dl>
            {e.status === 'ACTIVE' && <Button variant="outlined" size="sm" onClick={() => { setF({ name: e.nominee_name, relation: e.nominee_relation, deps: (e.dependents ?? []).map((d) => ({ ...d })) }); setSel(e) }}>Edit nominee & dependents</Button>}
          </Card>))}
      </div>)}
    <Modal open={!!sel} onClose={() => setSel(null)} title="Nominee & dependents"
      footer={<ModalActions onCancel={() => setSel(null)} loading={save.isPending} disabled={!f.name.trim() || !f.relation.trim()} onSubmit={() => save.mutate()} />}>
      <div className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-2"><Input label="Nominee name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} data-autofocus /><Input label="Relation" value={f.relation} onChange={(e) => setF({ ...f, relation: e.target.value })} /></div>
        <div>
          <div className="mb-2 flex items-center justify-between"><h3 className="text-small font-medium">Dependents</h3>{f.deps.length < 10 && <Button size="sm" variant="text" onClick={() => setF({ ...f, deps: [...f.deps, { name: '', relation: '', dob: '' }] })}>Add</Button>}</div>
          {f.deps.length === 0 && <p className="text-small text-ink-muted">No dependents added.</p>}
          <div className="space-y-3">
            {f.deps.map((d, i) => (
              <div key={i} className="grid gap-3 rounded border border-line-soft p-3 sm:grid-cols-3">
                <Input label="Name" value={d.name} onChange={(e) => setDep(i, { name: e.target.value })} /><Input label="Relation" value={d.relation} onChange={(e) => setDep(i, { relation: e.target.value })} />
                <div className="flex items-start gap-2"><DatePicker label="Date of birth" value={d.dob ?? ''} onChange={(e) => setDep(i, { dob: e.target.value })} /><IconButton label="Remove dependent" onClick={() => setF({ ...f, deps: f.deps.filter((_, j) => j !== i) })}><Trash2 className="size-4" /></IconButton></div>
              </div>))}
          </div>
        </div>
      </div>
    </Modal>
  </>)
}
