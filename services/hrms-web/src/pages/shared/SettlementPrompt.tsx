import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { attendanceApi } from '@/lib/api/endpoints'
import type { ClosedPeriod, SettleChoice, SettleOutcome } from '@/lib/api/types'
import { monthLabel } from '@/lib/money'

const OUTCOME: Record<SettleOutcome, string> = {
  QUEUED: 'queued for the next payroll run as Missed Attendance Pay',
  OFF_CYCLE: 'marked for off-cycle payout under Payroll → Missed Salary',
  RECOVERY_QUEUED: 'pay went down, so it will be recovered in the next payroll run',
  NO_PAY_CHANGE: 'no change to pay',
  NEEDS_REVIEW: 'could not be priced; an admin must review it under Payroll → Missed Salary',
}

/** Settles the edited days and returns one sentence saying what happened. */
export async function settle(choice: SettleChoice, items: { employee_id?: string; emp_code?: string; date: string }[]): Promise<string> {
  const r = await attendanceApi.settleRetro({ choice, items })
  const counts = new Map<SettleOutcome, number>()
  for (const i of r.items) counts.set(i.outcome, (counts.get(i.outcome) ?? 0) + 1)
  return [...counts].map(([o, n]) => (r.items.length > 1 ? `${n} day(s): ` : '') + OUTCOME[o]).join('; ')
}

const CHOICES: { value: SettleChoice; title: string; hint: string }[] = [
  { value: 'NEXT_RUN', title: 'Next payroll run', hint: 'Queued now and paid with the next run as Missed Attendance Pay.' },
  { value: 'OFF_CYCLE', title: 'Off-cycle', hint: 'Set aside for an immediate payout under Payroll → Missed Salary.' },
]

/** Asked before saving an attendance change in a month whose payroll is already processed. */
export function SettlementPrompt({ period, loading, onCancel, onConfirm }: { period: ClosedPeriod; loading?: boolean; onCancel: () => void; onConfirm: (c: SettleChoice) => void }) {
  const [choice, setChoice] = useState<SettleChoice>('NEXT_RUN')
  return (
    <Modal open onClose={onCancel} size="sm" title="Payroll for this month is closed"
      footer={<><Button variant="text" onClick={onCancel}>Back</Button><Button loading={loading} onClick={() => onConfirm(choice)}>Save and settle</Button></>}>
      <p className="mb-3 text-small">The payroll run for <strong>{monthLabel(period.month, period.year)}</strong> is <strong>{period.status.toLowerCase()}</strong>, so it will not be recalculated. How should the difference in pay be settled?</p>
      <fieldset className="space-y-2">
        <legend className="sr-only">Settlement</legend>
        {CHOICES.map((c) => (
          <label key={c.value} className="flex cursor-pointer items-start gap-2 rounded border border-line p-3 has-[:checked]:border-primary has-[:checked]:bg-primary-50">
            <input type="radio" name="settlement" className="mt-1" checked={choice === c.value} onChange={() => setChoice(c.value)} />
            <span><span className="block text-small font-medium">{c.title}</span><span className="block text-caption text-ink-muted">{c.hint}</span></span>
          </label>))}
      </fieldset>
      <p className="mt-3 text-caption text-ink-muted">A change that lowers pay is always recovered in the next payroll run.</p>
    </Modal>
  )
}
