import { useMutation, useQuery } from '@tanstack/react-query'
import { Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button, IconButton } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type ManualInput, type ManualLine, type RunDetail } from '@/lib/api/payroll'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'

const EMPTY = { line_type: 'EARNING' as ManualLine['line_type'], head_code: '', label: '', rupees: '', note: '' }

/** One-off earnings and deductions on one employee's payslip; editable only while the run is a draft. */
export function ManualLines({ runId, employeeId, lines, editable, onChanged }: { runId: string; employeeId: string; lines: ManualLine[]; editable: boolean; onChanged: (d: RunDetail) => void }) {
  const toast = useToast()
  const heads = useQuery({ queryKey: ['payroll', 'heads'], queryFn: payrollApi.heads, enabled: editable })
  const [f, setF] = useState(EMPTY)
  const [editing, setEditing] = useState<string | null>(null)
  const [tried, setTried] = useState(false)
  const reset = () => { setF(EMPTY); setEditing(null); setTried(false) }
  const amount = rupeesToPaise(f.rupees)
  const errors = {
    label: !f.head_code && !f.label.trim() ? 'Enter a label or choose a head' : undefined,
    rupees: !(amount > 0) ? 'Enter an amount above zero' : undefined,
    note: f.note.trim().length < 3 ? 'Give the reason (at least 3 characters)' : undefined,
  }
  const save = useMutation({
    mutationFn: () => {
      const body: ManualInput = { employee_id: employeeId, line_type: f.line_type, head_code: f.head_code, label: f.label, amount_paise: amount, note: f.note }
      return editing ? payrollApi.updateOverride(runId, editing, body) : payrollApi.addOverride(runId, body)
    },
    onSuccess: (d) => { toast.success(editing ? 'Line updated; pay recalculated' : 'Line added; pay recalculated'); reset(); onChanged(d) },
    onError: toast.error,
  })
  const remove = useMutation({ mutationFn: (id: string) => payrollApi.removeOverride(runId, id), onSuccess: (d) => { toast.success('Line removed; pay recalculated'); reset(); onChanged(d) }, onError: toast.error })
  const submit = () => { setTried(true); if (!errors.label && !errors.rupees && !errors.note) save.mutate() }
  if (!editable && lines.length === 0) return null
  return (
    <section aria-label="Manual lines" className="mt-4 border-t border-line-soft pt-3">
      <h3 className="text-small font-medium">Manual lines</h3>
      {lines.length === 0 && <p className="text-small text-ink-muted">None. Add a one-off earning or deduction for this month.</p>}
      <ul className="mt-1 space-y-1">
        {lines.map((l) => (
          <li key={l.id} className="flex items-center justify-between gap-2 rounded border border-line-soft px-2 py-1 text-small">
            <span className="min-w-0 break-words"><b>{l.label}</b> · {l.line_type === 'EARNING' ? 'earning' : 'deduction'} {fmtPaise(l.amount_paise)}<span className="block text-caption text-ink-muted">{l.note}</span></span>
            {editable && <span className="flex shrink-0">
              <IconButton label={`Edit ${l.label}`} onClick={() => { setEditing(l.id); setTried(false); setF({ line_type: l.line_type, head_code: l.head_code ?? '', label: l.label, rupees: paiseToRupees(l.amount_paise), note: l.note }) }}><Pencil className="size-4" /></IconButton>
              <IconButton label={`Remove ${l.label}`} disabled={remove.isPending} onClick={() => remove.mutate(l.id)}><Trash2 className="size-4 text-danger" /></IconButton>
            </span>}
          </li>))}
      </ul>
      {editable && (
        <div className="mt-3 grid gap-3 sm:grid-cols-2">
          <Select label="Type" placeholder={null} value={f.line_type} onChange={(e) => setF({ ...f, line_type: e.target.value as ManualLine['line_type'], head_code: '' })} options={[{ value: 'EARNING', label: 'Earning' }, { value: 'DEDUCTION', label: 'Deduction' }]} />
          <Select label="Salary head" placeholder="Custom label" value={f.head_code} onChange={(e) => setF({ ...f, head_code: e.target.value, label: heads.data?.items.find((h) => h.code === e.target.value)?.name ?? '' })}
            options={(heads.data?.items ?? []).filter((h) => h.is_active && h.head_type === f.line_type && h.calculation_type !== 'STATUTORY').map((h) => ({ value: h.code, label: `${h.name} (${h.code})` }))} />
          <Input label="Label" maxLength={80} value={f.label} onChange={(e) => setF({ ...f, label: e.target.value })} error={tried ? errors.label : undefined} />
          <Input label="Amount (₹)" inputMode="decimal" value={f.rupees} onChange={(e) => setF({ ...f, rupees: e.target.value })} error={tried ? errors.rupees : undefined} />
          <Input wrapperClassName="sm:col-span-2" label="Reason / note" maxLength={300} value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} error={tried ? errors.note : undefined} />
          <div className="flex justify-end gap-2 sm:col-span-2">
            {editing && <Button variant="text" onClick={reset}>Cancel edit</Button>}
            <Button variant="outlined" loading={save.isPending} onClick={submit}>{editing ? 'Save line' : 'Add line'}</Button>
          </div>
        </div>)}
    </section>
  )
}
