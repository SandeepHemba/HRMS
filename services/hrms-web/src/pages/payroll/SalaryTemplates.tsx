import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { ChevronDown, ChevronRight, Pencil, Play, Plus, Trash2 } from 'lucide-react'
import { Fragment, useEffect, useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type BulkPreview, type BulkResult, type BulkRow, type Component, type SalaryTemplate } from '@/lib/api/payroll'
import { fmtDate, fmtDateTime, todayIso } from '@/lib/format'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { useMasters, useProjects } from '../shared/useMasters'
import { LinesTable } from './SalaryFixationPage'

const PLAIN_NUMBER = /^\d+(\.\d{1,2})?$/
interface Row { head_code: string; rupees: string; formula: string }
const SKIP_TEXT: Record<string, string> = {
  HAS_STRUCTURE: 'Already has a salary structure', BEFORE_JOINING: 'Date is before joining', NOT_AFTER_CURRENT: 'Must start after the current structure',
  EXCLUDED: 'Left out by you', CALC_ERROR: 'Could not be calculated',
}

function scopeText(t: SalaryTemplate): string {
  const parts = [t.project && `Project ${t.project}`, t.location && `Location ${t.location}`, t.department && `Dept ${t.department}`, t.designation && `Designation ${t.designation}`, t.area_code && `Area ${t.area_code}`]
  return parts.filter(Boolean).join(' · ') || 'Everyone (global)'
}

/** The "Group templates" tab of Salary Fixation: reusable salary structures applied to many employees at once. */
export function SalaryTemplates() {
  const [editing, setEditing] = useState<SalaryTemplate | 'new' | null>(null)
  const [applying, setApplying] = useState<SalaryTemplate | null>(null)
  const q = useQuery({ queryKey: ['payroll', 'templates'], queryFn: payrollApi.templates })
  const cols: ColumnDef<SalaryTemplate, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } },
    { accessorKey: 'name', header: 'Template', meta: { filter: 'text' } },
    { id: 'scope', header: 'Applies to', accessorFn: scopeText },
    { accessorKey: 'monthly_gross_paise', header: 'Gross / month', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: SalaryTemplate) => r.monthly_gross_paise / 100 } },
    { accessorKey: 'annual_ctc_paise', header: 'Annual CTC', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: SalaryTemplate) => r.annual_ctc_paise / 100 } },
    { accessorKey: 'updated_at', header: 'Updated', cell: (c) => fmtDateTime(c.getValue<string>()), meta: { exportValue: (r: SalaryTemplate) => fmtDateTime(r.updated_at) } },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'ACTIVE' : 'INACTIVE'} />, meta: { exportValue: (r: SalaryTemplate) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <p className="mb-3 text-small text-ink-muted">A template is a standard salary structure for a group: everyone, or only a project, location, department, designation or area. Apply it to the matching employees in one step; each gets their own dated structure, so individual changes still work afterwards.</p>
    <DataTable<SalaryTemplate> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Salary templates" onAdd={() => setEditing('new')} emptyTitle="No salary templates yet"
      rowActions={(r) => (<span className="inline-flex">
        <IconButton label={`Edit ${r.name}`} onClick={() => setEditing(r)}><Pencil className="size-4" /></IconButton>
        {r.is_active && <IconButton label={`Apply ${r.name}`} onClick={() => setApplying(r)}><Play className="size-4 text-primary" /></IconButton>}</span>)} />
    {editing && <TemplateEditor template={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    {applying && <ApplyTemplate template={applying} onClose={() => setApplying(null)} />}
  </>)
}

function TemplateEditor({ template, onClose }: { template: SalaryTemplate | null; onClose: () => void }) {
  const qc = useQueryClient(); const toast = useToast()
  const m = useMasters(); const { projects } = useProjects()
  const heads = useQuery({ queryKey: ['payroll', 'heads'], queryFn: payrollApi.heads })
  const full = useQuery({ queryKey: ['payroll', 'template', template?.id], queryFn: () => payrollApi.template(template!.id), enabled: !!template })
  const [f, setF] = useState({ code: '', name: '', description: '', project_id: '', location_id: '', department_id: '', designation_id: '', area_code: '', is_active: true })
  const [rows, setRows] = useState<Row[]>([{ head_code: '', rupees: '', formula: '' }])
  useEffect(() => {
    const t = full.data
    if (!t || !heads.data) return
    setF({ code: t.code, name: t.name, description: t.description, project_id: t.project_id ?? '', location_id: t.location_id ?? '', department_id: t.department_id ?? '', designation_id: t.designation_id ?? '', area_code: t.area_code, is_active: t.is_active })
    setRows((t.components ?? []).map((c) => {
      const override = c.formula_override ?? ''
      if (PLAIN_NUMBER.test(override)) return { head_code: c.head_code, rupees: override, formula: '' }
      const fixed = !override && heads.data!.items.find((h) => h.code === c.head_code)?.calculation_type === 'FIXED'
      return { head_code: c.head_code, rupees: fixed ? paiseToRupees(c.amount_paise) : '', formula: override }
    }))
  }, [full.data?.id, !heads.data]) // eslint-disable-line react-hooks/exhaustive-deps
  const earnable = (heads.data?.items ?? []).filter((h) => h.is_active && h.head_type === 'EARNING')
  const calculated = (code: string) => { const t = heads.data?.items.find((h) => h.code === code)?.calculation_type; return !!t && t !== 'FIXED' }
  const amountError = (r: Row) => {
    if (!r.head_code) return undefined
    if (r.rupees.trim() === '') return calculated(r.head_code) || r.formula.trim() ? undefined : 'Enter the amount'
    return Number.isNaN(rupeesToPaise(r.rupees)) ? 'Enter rupees, e.g. 12500' : undefined
  }
  const component = (r: Row): Component => {
    const paise = r.rupees.trim() ? rupeesToPaise(r.rupees) : 0
    const override = r.formula.trim() || (calculated(r.head_code) && r.rupees.trim() ? paiseToRupees(paise) : '')
    return { head_code: r.head_code, amount_paise: paise, formula_override: override || null }
  }
  const set = (i: number, p: Partial<Row>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  const nul = (v: string) => v || null
  const save = useMutation({
    mutationFn: () => {
      const body = { name: f.name, description: f.description, project_id: nul(f.project_id), location_id: nul(f.location_id), department_id: nul(f.department_id), designation_id: nul(f.designation_id),
        area_code: f.area_code, components: rows.filter((r) => r.head_code).map(component) }
      return template ? payrollApi.updateTemplate(template.id, { ...body, is_active: f.is_active }) : payrollApi.createTemplate({ ...body, code: f.code })
    },
    onSuccess: () => { toast.success('Template saved'); void qc.invalidateQueries({ queryKey: ['payroll', 'templates'] }); void qc.invalidateQueries({ queryKey: ['payroll', 'template'] }); onClose() },
    onError: toast.error,
  })
  const ready = (template || f.code.trim()) && f.name.trim() && rows.some((r) => r.head_code) && !rows.some(amountError)
  const opt = <T extends { id: string; name: string }>(l: T[]) => l.map((x) => ({ value: x.id, label: x.name }))
  return (
    <Modal open onClose={onClose} size="lg" title={template ? `Edit template · ${template.code}` : 'New salary template'}
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button disabled={!ready} loading={save.isPending} onClick={() => save.mutate()}>Save template</Button></>}>
      <div className="space-y-4">
        <div className="grid gap-3 sm:grid-cols-2">
          <Input label="Code" required disabled={!!template} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} maxLength={20} hint={template ? 'The code cannot change' : 'Capital letters, digits, - or _'} />
          <Input label="Name" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} maxLength={120} />
          <div className="sm:col-span-2"><Input label="Description" value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} maxLength={300} /></div>
        </div>
        <fieldset className="rounded border border-line-soft p-3"><legend className="px-1 text-small font-medium">Applies to (leave all empty for everyone)</legend>
          <div className="grid gap-3 sm:grid-cols-2">
            <Select label="Project" placeholder="Any project" value={f.project_id} onChange={(e) => setF({ ...f, project_id: e.target.value })} options={projects.map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` }))} />
            <Select label="Work location" placeholder="Any location" value={f.location_id} onChange={(e) => setF({ ...f, location_id: e.target.value })} options={opt(m.locations)} />
            <Select label="Department" placeholder="Any department" value={f.department_id} onChange={(e) => setF({ ...f, department_id: e.target.value })} options={opt(m.departments)} />
            <Select label="Designation" placeholder="Any designation" value={f.designation_id} onChange={(e) => setF({ ...f, designation_id: e.target.value })} options={opt(m.designations)} />
            <Input label="Area (payroll state code)" value={f.area_code} maxLength={2} inputMode="numeric" onChange={(e) => setF({ ...f, area_code: e.target.value })} hint="e.g. 29; the state in the employee's payroll profile" />
            {template && <div className="flex items-center"><Checkbox variant="switch" label="Template is active" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} /></div>}
          </div>
        </fieldset>
        <div className="space-y-2">
          <div className="text-small font-medium">Salary components (monthly)</div>
          {rows.map((r, i) => (
            <div key={i} className="grid grid-cols-2 items-start gap-2 rounded border border-line-soft p-2 sm:grid-cols-[1fr_9rem_1fr_auto] sm:border-0 sm:p-0">
              <Select wrapperClassName="col-span-2 sm:col-span-1" label="Head" placeholder="Select head" value={r.head_code} onChange={(e) => set(i, { head_code: e.target.value })} options={earnable.map((h) => ({ value: h.code, label: `${h.name} (${h.code})` }))} />
              <Input label="Amount (₹)" inputMode="decimal" value={r.rupees} onChange={(e) => set(i, { rupees: e.target.value })} error={amountError(r)} disabled={!!r.formula.trim()}
                hint={r.formula.trim() ? 'Set by the formula' : calculated(r.head_code) ? 'Empty: calculated' : undefined} />
              <Input wrapperClassName="col-span-2 sm:col-span-1" label="Formula override" value={r.formula} onChange={(e) => set(i, { formula: e.target.value })} hint="Optional" />
              <IconButton label="Remove row" className="mt-2 justify-self-end" onClick={() => setRows(rows.filter((_, j) => j !== i))}><Trash2 className="size-4 text-danger" /></IconButton>
            </div>))}
          <Button variant="text" icon={<Plus className="size-4" />} onClick={() => setRows([...rows, { head_code: '', rupees: '', formula: '' }])}>Add component</Button>
          <p className="text-caption text-ink-muted">Statutory deductions (PF, ESI, PT, TDS) are worked out per employee from their own state, gender and the effective date.</p>
        </div>
      </div>
    </Modal>
  )
}

/** Preview, review and bulk-apply a template. Nothing is written until "Apply" is confirmed. */
function ApplyTemplate({ template, onClose }: { template: SalaryTemplate; onClose: () => void }) {
  const qc = useQueryClient(); const toast = useToast()
  const m = useMasters(); const { projects } = useProjects(true)
  const [from, setFrom] = useState(todayIso())
  const [flt, setFlt] = useState({ project_id: '', location_id: '', department_id: '', designation_id: '', area_code: '' })
  const [overwrite, setOverwrite] = useState(false)
  const [note, setNote] = useState('')
  const [skip, setSkip] = useState<Set<string>>(new Set())
  const [open, setOpen] = useState<string | null>(null)
  const [pv, setPv] = useState<BulkPreview | null>(null)
  const [done, setDone] = useState<BulkResult | null>(null)
  const [confirm, setConfirm] = useState(false)
  const apps = useQuery({ queryKey: ['payroll', 'template-apps', template.id], queryFn: () => payrollApi.templateApplications(template.id) })
  const body = () => ({ effective_from: from, overwrite_existing: overwrite, exclude_employee_ids: [...skip], note,
    ...(flt.project_id && { project_id: flt.project_id }), ...(flt.location_id && { location_id: flt.location_id }), ...(flt.department_id && { department_id: flt.department_id }),
    ...(flt.designation_id && { designation_id: flt.designation_id }), ...(flt.area_code && { area_code: flt.area_code }) })
  const invalidate = () => setPv(null)
  const preview = useMutation({ mutationFn: () => payrollApi.previewTemplate(template.id, body()), onSuccess: setPv, onError: toast.error })
  const apply = useMutation({
    mutationFn: () => payrollApi.applyTemplate(template.id, body()),
    onSuccess: (r) => { setDone(r); setPv(null); setConfirm(false); toast.success(`Salary fixed for ${r.applied} employees`); void qc.invalidateQueries({ queryKey: ['payroll'] }) },
    onError: (e) => { setConfirm(false); toast.error(e) },
  })
  const toggle = (id: string) => { const n = new Set(skip); if (n.has(id)) n.delete(id); else n.add(id); setSkip(n); invalidate() }
  const opt = <T extends { id: string; name: string }>(l: T[]) => l.map((x) => ({ value: x.id, label: x.name }))
  const willApply = pv ? pv.rows.filter((r) => r.action === 'APPLY').length : 0
  return (
    <Modal open onClose={onClose} size="lg" title={`Apply template · ${template.code}`}
      footer={<><Button variant="text" onClick={onClose}>Close</Button>
        {pv && <Button disabled={willApply === 0} onClick={() => setConfirm(true)}>Apply to {willApply} employee{willApply === 1 ? '' : 's'}</Button>}</>}>
      <div className="space-y-4">
        <p className="text-small text-ink-muted">{template.name} · {scopeText(template)} · {fmtPaise(template.monthly_gross_paise)} gross / month. Filters below narrow the template's own scope.</p>
        <div className="grid gap-3 sm:grid-cols-3">
          <DatePicker label="Effective from" required value={from} onChange={(e) => { setFrom(e.target.value); invalidate() }} hint="A date after the 1st pro-rates that month" />
          <Select label="Project" placeholder="Any" value={flt.project_id} onChange={(e) => { setFlt({ ...flt, project_id: e.target.value }); invalidate() }} options={projects.map((p) => ({ value: p.id, label: p.code }))} />
          <Select label="Work location" placeholder="Any" value={flt.location_id} onChange={(e) => { setFlt({ ...flt, location_id: e.target.value }); invalidate() }} options={opt(m.locations)} />
          <Select label="Department" placeholder="Any" value={flt.department_id} onChange={(e) => { setFlt({ ...flt, department_id: e.target.value }); invalidate() }} options={opt(m.departments)} />
          <Select label="Designation" placeholder="Any" value={flt.designation_id} onChange={(e) => { setFlt({ ...flt, designation_id: e.target.value }); invalidate() }} options={opt(m.designations)} />
          <Input label="Area (state code)" maxLength={2} inputMode="numeric" value={flt.area_code} onChange={(e) => { setFlt({ ...flt, area_code: e.target.value }); invalidate() }} />
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <Input label="Note" value={note} onChange={(e) => setNote(e.target.value)} maxLength={200} />
          <div className="flex items-center"><Checkbox label="Also revise employees who already have a salary structure" hint="Their current structure ends the day before the effective date"
            checked={overwrite} onChange={(e) => { setOverwrite(e.target.checked); invalidate() }} /></div>
        </div>
        <Button variant="outlined" disabled={!from} loading={preview.isPending} onClick={() => preview.mutate()}>Preview matching employees</Button>

        {pv && (<div className="space-y-2" aria-label="Preview">
          <p role="status" className="text-small">{pv.total} matching · <strong>{pv.will_apply} will be applied</strong> · {pv.skipped} skipped{pv.in_draft_run > 0 && <> · <span className="text-warning">{pv.in_draft_run} in an open draft payroll run</span></>}. Effective {fmtDate(pv.effective_from)}.</p>
          {pv.rows.length === 0 ? <p className="text-small text-ink-muted">No active employee matches this scope.</p> : (
            <div className="overflow-x-auto rounded border border-line-soft"><table className="w-full text-small">
              <caption className="sr-only">Employees matching the template</caption>
              <thead><tr className="border-b border-line-soft text-left text-ink-muted"><th className="p-2 font-medium">Apply</th><th className="p-2 font-medium">Employee</th><th className="p-2 font-medium">Group</th>
                <th className="p-2 text-right font-medium">Current CTC</th><th className="p-2 text-right font-medium">Proposed CTC</th><th className="p-2 font-medium">Notes</th><th className="p-2" /></tr></thead>
              <tbody>{pv.rows.map((r) => <PreviewRow key={r.employee_id} r={r} skipped={skip.has(r.employee_id)} open={open === r.employee_id} onToggle={() => toggle(r.employee_id)} onOpen={() => setOpen(open === r.employee_id ? null : r.employee_id)} />)}</tbody>
            </table></div>)}
        </div>)}

        {done && (<div role="status" className="rounded border border-success/40 bg-success/5 p-3 text-small">
          <strong>Done.</strong> Salary fixed for {done.applied} employee{done.applied === 1 ? '' : 's'} effective {fmtDate(done.effective_from)}{done.skipped > 0 && `; ${done.skipped} skipped`}. Open an employee's Salary structure tab to see their new structure.</div>)}

        {(apps.data?.items.length ?? 0) > 0 && (<div><div className="mb-1 text-small font-medium">Earlier applications</div>
          <ul className="space-y-1 text-small text-ink-muted">{apps.data!.items.map((a) => (
            <li key={a.id}>{fmtDateTime(a.created_at)} · {a.applied_by || 'system'} · effective {fmtDate(a.effective_from)} · {a.applied_count} applied, {a.skipped_count} skipped{a.note ? ` · ${a.note}` : ''}</li>))}</ul></div>)}
      </div>
      <ConfirmDialog open={confirm} title={`Fix salary for ${willApply} employees?`} confirmLabel="Apply" loading={apply.isPending} onCancel={() => setConfirm(false)} onConfirm={() => apply.mutate()}
        message={`Each employee gets their own salary structure from ${fmtDate(from)}. Nothing is lost: earlier structures stay in their history and can be revised individually.`} />
    </Modal>
  )
}

function PreviewRow({ r, skipped, open, onToggle, onOpen }: { r: BulkRow; skipped: boolean; open: boolean; onToggle: () => void; onOpen: () => void }) {
  const blocked = r.action === 'SKIP' && r.skip_reason !== 'EXCLUDED'
  return (<Fragment>
    <tr className="border-b border-line-soft/60 align-top" data-testid="bulk-row">
      <td className="p-2"><Checkbox label={<span className="sr-only">Apply to {r.name}</span>} checked={!blocked && !skipped} disabled={blocked} onChange={onToggle} /></td>
      <td className="p-2"><div className="font-medium">{r.name}</div><div className="text-caption text-ink-muted">{r.emp_code}</div></td>
      <td className="p-2 text-ink-muted">{[r.project, r.designation, r.department].filter(Boolean).join(' · ') || '—'}</td>
      <td className="p-2 text-right tabular-nums">{r.current_ctc_paise != null ? <>{fmtPaise(r.current_ctc_paise)}<div className="text-caption text-ink-muted">from {fmtDate(r.current_from)}</div></> : <span className="text-ink-muted">None yet</span>}</td>
      <td className="p-2 text-right tabular-nums">{fmtPaise(r.proposed_ctc_paise)}<div className={`text-caption ${r.delta_ctc_paise < 0 ? 'text-danger' : 'text-success'}`}>{r.delta_ctc_paise >= 0 ? '+' : ''}{fmtPaise(r.delta_ctc_paise)}</div></td>
      <td className="p-2"><div className="flex flex-wrap gap-1">
        {r.action === 'SKIP' && <Badge tone={r.skip_reason === 'EXCLUDED' ? 'neutral' : 'warning'}>{SKIP_TEXT[r.skip_reason ?? ''] ?? 'Skipped'}</Badge>}
        {r.action === 'APPLY' && r.has_structure && <Badge tone="info">Revises current</Badge>}
        {r.in_draft_run && <Badge tone="warning">In draft payroll run</Badge>}
        {r.arrears_periods > 0 && <Badge tone="info">Arrears for {r.arrears_periods} period{r.arrears_periods === 1 ? '' : 's'}</Badge>}</div></td>
      <td className="p-2"><IconButton label={`${open ? 'Hide' : 'Show'} salary breakup for ${r.name}`} onClick={onOpen}>{open ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}</IconButton></td>
    </tr>
    {open && <tr className="border-b border-line-soft/60"><td colSpan={7} className="bg-black/[0.02] p-3">
      {r.warnings.map((w) => <p key={w} className="mb-1 text-small text-warning">{w}</p>)}
      <div className="mb-2 text-small text-ink-muted">Gross {fmtPaise(r.proposed_gross_paise)} · net {fmtPaise(r.proposed_net_paise)} · annual CTC {fmtPaise(r.proposed_ctc_paise)}</div>
      <LinesTable lines={r.lines ?? []} /></td></tr>}
  </Fragment>)
}
