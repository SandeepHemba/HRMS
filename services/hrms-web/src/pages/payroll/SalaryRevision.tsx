import type { PaySegment } from '@/lib/api/payroll'
import { fmtDate } from '@/lib/format'
import { fmtPaise } from '@/lib/money'

/** Shown on a payslip whose salary was revised part-way through the month: which salary paid which days. */
export function SalaryRevision({ segments }: { segments?: PaySegment[] }) {
  if (!segments || segments.length < 2) return null
  return (
    <section aria-label="Mid-month salary revision" className="mb-3 rounded border border-line-soft p-3">
      <h3 className="text-small font-medium">Salary revised mid-month, pro-rated</h3>
      <p className="text-caption text-ink-muted">Salary effective {fmtDate(segments[0].effective_from)} was revised on {segments.slice(1).map((s) => fmtDate(s.effective_from)).join(' and ')}.</p>
      <div className="mt-2 overflow-x-auto"><table className="w-full text-small"><caption className="sr-only">Pro-rated salary periods</caption>
        <thead><tr className="border-b border-line-soft text-left text-ink-muted"><th className="py-1 pr-3 font-medium">Period</th><th className="py-1 pr-3 font-medium">Salary effective</th><th className="py-1 pr-3 text-right font-medium">Monthly gross</th><th className="py-1 text-right font-medium">Paid days</th></tr></thead>
        <tbody>{segments.map((s, i) => (<tr key={s.from} className="border-b border-line-soft/60">
          <td className="py-1 pr-3">{fmtDate(s.from)} to {fmtDate(s.to)}</td>
          <td className="py-1 pr-3">{fmtDate(s.effective_from)} <span className="text-ink-muted">({i === 0 ? 'old' : 'revised'})</span></td>
          <td className="py-1 pr-3 text-right tabular-nums">{fmtPaise(s.monthly_gross_paise)}</td>
          <td className="py-1 text-right tabular-nums">{s.paid_days}</td></tr>))}</tbody></table></div>
    </section>
  )
}
