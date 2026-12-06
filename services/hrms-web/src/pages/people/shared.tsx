import { useQuery } from '@tanstack/react-query'
import { useMemo, type ReactNode } from 'react'
import { Select, type Option } from '@/components/ui/Select'
import { employeeApi } from '@/lib/api/endpoints'
import { fullName } from '@/lib/format'

import { label as baseLabel } from '@/pages/finance/shared'
export { KV, ViewButton } from '@/pages/finance/shared'

const ACRONYMS: Record<string, string> = { PAN: 'PAN', GOV_ID: 'Government ID', HR: 'HR', PF: 'PF' }
/** Sentence-case an enum code, keeping well-known acronyms intact. */
export const label = (s: string) => ACRONYMS[s] ?? baseLabel(s)

export const RATINGS: Option[] = [
  { value: '5', label: '5 – Outstanding' }, { value: '4', label: '4 – Exceeds expectations' }, { value: '3', label: '3 – Meets expectations' },
  { value: '2', label: '2 – Needs improvement' }, { value: '1', label: '1 – Unsatisfactory' },
]

/** Working employees (not exited) as dropdown options: "OPR2600001 – Ravi Test". */
export function useEmployeeOptions(includeExited = false) {
  const q = useQuery({ queryKey: ['employees', 'options'], queryFn: () => employeeApi.list({ page_size: 100 }) })
  const options = useMemo<Option[]>(() => (q.data?.items ?? []).filter((e) => includeExited || e.status !== 'EXITED').map((e) => ({ value: e.id, label: `${e.emp_code} – ${fullName(e)}` })), [q.data, includeExited])
  return { options, loading: q.isLoading }
}

export function EmployeeSelect({ value, onChange, labelText = 'Employee', error }: { value: string; onChange: (v: string) => void; labelText?: string; error?: string }) {
  const { options } = useEmployeeOptions()
  return <Select label={labelText} value={value} onChange={(e) => onChange(e.target.value)} options={options} error={error} />
}

export const PRIORITY_TONE: Record<string, string> = { URGENT: 'danger', HIGH: 'danger', NORMAL: 'neutral', LOW: 'neutral' }

/** Percentage bar used for goal progress. */
export function Progress({ pct, label: l }: { pct: number; label?: ReactNode }) {
  return (
    <div className="min-w-24">
      <div className="h-2 overflow-hidden rounded-full bg-black/10" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={typeof l === 'string' ? l : 'Progress'}>
        <div className="h-full rounded-full bg-primary transition-all" style={{ width: `${Math.min(100, Math.max(0, pct))}%` }} />
      </div>
      <p className="mt-0.5 text-caption text-ink-muted tabular-nums">{pct}%</p>
    </div>
  )
}

export function isoLocalToUtc(v: string): string | null { return v ? new Date(v).toISOString() : null }
