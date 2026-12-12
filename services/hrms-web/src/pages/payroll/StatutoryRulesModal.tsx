import { useMutation } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button, IconButton } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type Statutory } from '@/lib/api/payroll'
import { fmtDate } from '@/lib/format'
import { MONTHS, paiseToRupees, rupeesToPaise } from '@/lib/money'

/** A number the server keeps as an integer: rupees as paise, a percentage as basis points. */
type Kind = 'rupees' | 'percent'
interface Field { key: string; label: string; kind: Kind; hint?: string }

const FIELDS: Record<string, Field[]> = {
  EPF: [
    { key: 'ee_bp', label: 'Employee contribution (%)', kind: 'percent' },
    { key: 'er_bp', label: 'Employer contribution (%)', kind: 'percent' },
    { key: 'eps_bp', label: 'Of which pension, EPS (%)', kind: 'percent', hint: 'Not above the employer rate' },
    { key: 'admin_bp', label: 'Admin charges (%)', kind: 'percent' },
    { key: 'edli_bp', label: 'EDLI (%)', kind: 'percent' },
    { key: 'wage_ceiling_paise', label: 'PF wage ceiling (₹ per month)', kind: 'rupees' },
  ],
  ESIC: [
    { key: 'ee_bp', label: 'Employee contribution (%)', kind: 'percent' },
    { key: 'er_bp', label: 'Employer contribution (%)', kind: 'percent' },
    { key: 'ceiling_paise', label: 'Wage threshold (₹ per month)', kind: 'rupees', hint: 'Covered up to and including this wage' },
  ],
  LWF: [
    { key: 'ee_paise', label: 'Employee amount (₹)', kind: 'rupees' },
    { key: 'er_paise', label: 'Employer amount (₹)', kind: 'rupees' },
  ],
  BONUS: [
    { key: 'pct_bp', label: 'Bonus rate (%)', kind: 'percent', hint: '8.33 to 20' },
    { key: 'calc_ceiling_paise', label: 'Calculation ceiling (₹)', kind: 'rupees', hint: '0 = none' },
    { key: 'eligible_ceiling_paise', label: 'Eligibility ceiling (₹)', kind: 'rupees', hint: '0 = everyone' },
  ],
  PT: [],
}

interface Slab { min: string; max: string; amount: string; gender: string; month: string }
type Rules = Record<string, unknown>

const show = (v: unknown, kind: Kind) => (typeof v !== 'number' ? '' : kind === 'rupees' ? paiseToRupees(v) : String(v / 100))
/** NaN when the text is not a number the field accepts. */
function parse(s: string, kind: Kind): number {
  if (kind === 'rupees') return rupeesToPaise(s)
  const t = s.trim()
  if (!/^\d+(\.\d{1,2})?$/.test(t) || Number(t) > 100) return NaN
  return Math.round(Number(t) * 100)
}

export function StatutoryRulesModal({ row, onClose }: { row: Statutory; onClose: () => void }) {
  const toast = useToast()
  const type = row.config_type
  const rules = (row.rules_json ?? {}) as Rules
  const fields = FIELDS[type] ?? []
  const [vals, setVals] = useState<Record<string, string>>(() => Object.fromEntries(fields.map((f) => [f.key, show(rules[f.key], f.kind)])))
  const [cap, setCap] = useState(rules.cap_on_ceiling !== false)
  const [months, setMonths] = useState<number[]>((rules.months as number[] | undefined) ?? [])
  const [slabs, setSlabs] = useState<Slab[]>(() => ((rules.slabs as Rules[] | undefined) ?? []).map((s) => ({
    min: show(s.min_paise, 'rupees'), max: s.max_paise ? show(s.max_paise, 'rupees') : '', amount: show(s.amount_paise, 'rupees'),
    gender: (s.gender as string) ?? '', month: s.month ? String(s.month) : '',
  })))
  const [tried, setTried] = useState(false)
  const hasMonths = type === 'PT' || type === 'LWF'

  const errors: Record<string, string> = {}
  for (const f of fields) if (Number.isNaN(parse(vals[f.key] ?? '', f.kind))) errors[f.key] = f.kind === 'percent' ? 'A percentage from 0 to 100, up to 2 decimals' : 'An amount in rupees'
  if (type === 'EPF' && parse(vals.eps_bp ?? '', 'percent') > parse(vals.er_bp ?? '', 'percent')) errors.eps_bp = 'Cannot exceed the employer contribution'
  if ((type === 'EPF' && parse(vals.wage_ceiling_paise ?? '', 'rupees') <= 0) || (type === 'ESIC' && parse(vals.ceiling_paise ?? '', 'rupees') <= 0)) errors[type === 'EPF' ? 'wage_ceiling_paise' : 'ceiling_paise'] = 'Must be more than zero'
  if (type === 'BONUS') { const p = parse(vals.pct_bp ?? '', 'percent'); if (p < 833 || p > 2000) errors.pct_bp = 'Statutory bonus is 8.33% to 20%' }
  if (type === 'LWF' && months.length === 0) errors.months = 'Pick at least one month'
  const slabError = (s: Slab) => {
    const min = rupeesToPaise(s.min), max = s.max.trim() ? rupeesToPaise(s.max) : 0, amount = rupeesToPaise(s.amount)
    if (Number.isNaN(min) || Number.isNaN(max) || Number.isNaN(amount)) return 'Enter amounts in rupees'
    return max !== 0 && max < min ? '“Up to” is below “From”' : ''
  }
  if (type === 'PT' && (slabs.length === 0 || slabs.some(slabError))) errors.slabs = slabs.length === 0 ? 'Add at least one slab' : 'Correct the slabs marked below'

  const build = (): Rules => {
    const out: Rules = Object.fromEntries(fields.map((f) => [f.key, parse(vals[f.key] ?? '', f.kind)]))
    if (type === 'EPF') out.cap_on_ceiling = cap
    if (hasMonths) out.months = months
    if (type === 'PT') out.slabs = slabs.map((s) => ({ min_paise: rupeesToPaise(s.min), max_paise: s.max.trim() ? rupeesToPaise(s.max) : 0, amount_paise: rupeesToPaise(s.amount), gender: s.gender, month: s.month ? Number(s.month) : 0 }))
    return out
  }
  // effective_to is sent back as it is: leaving it out would reopen a superseded rule
  const save = useMutation({ mutationFn: () => payrollApi.updateStatutory(row.id, { rules_json: build(), effective_to: row.effective_to }),
    onSuccess: () => { toast.success('Statutory rule saved'); onClose() }, onError: toast.error })
  const submit = () => { setTried(true); if (Object.keys(errors).length === 0) save.mutate() }
  const setSlab = (i: number, p: Partial<Slab>) => setSlabs(slabs.map((s, j) => (j === i ? { ...s, ...p } : s)))

  return (
    <Modal open onClose={onClose} size="lg" title={`${type} · ${row.state_code === 'ALL' ? 'all states' : `state ${row.state_code}`} · from ${fmtDate(row.effective_from)}`}
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={save.isPending} onClick={submit}>Save</Button></>}>
      <div className="space-y-4">
        {fields.length > 0 && <div className="grid gap-4 sm:grid-cols-2">
          {fields.map((f) => <Input key={f.key} label={f.label} inputMode="decimal" value={vals[f.key] ?? ''} onChange={(e) => setVals({ ...vals, [f.key]: e.target.value })} error={tried ? errors[f.key] : undefined} hint={f.hint} />)}
          {type === 'EPF' && <Checkbox variant="switch" label="Restrict contributions to the wage ceiling" checked={cap} onChange={(e) => setCap(e.target.checked)} />}
        </div>}
        {hasMonths && (
          <fieldset>
            <legend className="mb-1 text-small font-medium">Months deducted{type === 'PT' && ' (none ticked = every month)'}</legend>
            <div className="grid grid-cols-3 sm:grid-cols-4">{MONTHS.map((m, i) => (
              <Checkbox key={m} label={m} checked={months.includes(i + 1)} onChange={(e) => setMonths(e.target.checked ? [...months, i + 1].sort((a, b) => a - b) : months.filter((x) => x !== i + 1))} />))}</div>
            {tried && errors.months && <p role="alert" className="text-small text-danger">{errors.months}</p>}
          </fieldset>)}
        {type === 'PT' && (
          <div className="space-y-3">
            <p className="text-small text-ink-muted">Monthly gross wage bands. A row for a particular month (February, say) overrides the everyday row in that month.</p>
            {slabs.map((s, i) => (
              <div key={i} role="group" aria-label={`Slab ${i + 1}`} className="grid grid-cols-2 items-start gap-2 rounded border border-line-soft p-2 sm:grid-cols-[1fr_1fr_1fr_7rem_8rem_auto]">
                <Input label="From (₹)" inputMode="decimal" value={s.min} onChange={(e) => setSlab(i, { min: e.target.value })} />
                <Input label="Up to (₹)" inputMode="decimal" value={s.max} onChange={(e) => setSlab(i, { max: e.target.value })} hint="Empty = and above" />
                <Input label="Tax (₹)" inputMode="decimal" value={s.amount} onChange={(e) => setSlab(i, { amount: e.target.value })} />
                <Select label="Gender" placeholder="Any" value={s.gender} onChange={(e) => setSlab(i, { gender: e.target.value })} options={[{ value: 'MALE', label: 'Male' }, { value: 'FEMALE', label: 'Female' }, { value: 'OTHER', label: 'Other' }]} />
                <Select label="Month" placeholder="Every month" value={s.month} onChange={(e) => setSlab(i, { month: e.target.value })} options={MONTHS.map((m, n) => ({ value: String(n + 1), label: m }))} />
                <IconButton label={`Remove slab ${i + 1}`} className="mt-2 justify-self-end" onClick={() => setSlabs(slabs.filter((_, j) => j !== i))}><Trash2 className="size-4 text-danger" /></IconButton>
                {slabError(s) && tried && <p role="alert" className="col-span-full text-small text-danger">{slabError(s)}</p>}
              </div>))}
            <Button variant="text" icon={<Plus className="size-4" />} onClick={() => setSlabs([...slabs, { min: '', max: '', amount: '', gender: '', month: '' }])}>Add slab</Button>
            {tried && errors.slabs && <p role="alert" className="text-small text-danger">{errors.slabs}</p>}
          </div>)}
      </div>
    </Modal>
  )
}

/** The rule in words, for the list. */
export function describeRules(r: Statutory): string {
  const rules = (r.rules_json ?? {}) as Rules
  const parts = (FIELDS[r.config_type] ?? []).map((f) => `${f.label.replace(/ \(.*\)/, '')} ${f.kind === 'rupees' ? '₹' : ''}${show(rules[f.key], f.kind)}${f.kind === 'percent' ? '%' : ''}`)
  if (r.config_type === 'PT') parts.push(...((rules.slabs as Rules[] | undefined) ?? []).map((s) =>
    `₹${show(s.min_paise, 'rupees')}${s.max_paise ? `–${show(s.max_paise, 'rupees')}` : '+'}: ₹${show(s.amount_paise, 'rupees')}${s.month ? ` (${MONTHS[(s.month as number) - 1]})` : ''}`))
  const months = (rules.months as number[] | undefined) ?? []
  if (months.length) parts.push(`in ${months.map((m) => MONTHS[m - 1]?.slice(0, 3)).join(', ')}`)
  return parts.join(' · ')
}
