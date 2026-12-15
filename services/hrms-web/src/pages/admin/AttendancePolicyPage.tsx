import { useQuery } from '@tanstack/react-query'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { EmptyState } from '@/components/ui/EmptyState'
import { PageHeader } from '@/components/layout/PageHeader'
import { Tabs } from '@/components/ui/Tabs'
import { orgApi } from '@/lib/api/endpoints'
import { NotificationLog, NotificationSettings } from './AttendanceNotifications'
import type { Shift } from '@/lib/api/types'

/** Policy values currently live on each shift; the notification rules and their delivery log have their own tabs. */
export function AttendancePolicyPage() {
  return (
    <>
      <PageHeader title="Attendance Policy" crumbs={[{ label: 'Master Data' }]} />
      <Tabs tabs={[
        { id: 'rules', label: 'Policy', content: <PolicyRules /> },
        { id: 'notify', label: 'Notification settings', content: <NotificationSettings /> },
        { id: 'log', label: 'Notification log', content: <NotificationLog /> },
      ]} />
    </>
  )
}

function PolicyRules() {
  const q = useQuery({ queryKey: ['org', 'shifts'], queryFn: () => orgApi.list<Shift>('shifts') })
  return (
    <>
      <Card>
        <CardHeader title="Rules applied today" />
        <CardBody>
          <ul className="list-disc space-y-1 pl-5 text-body">
            <li>A check-in session closes automatically 24 hours after check-in; an unclosed session is marked auto-absent.</li>
            <li>Lateness, half-day and full-day thresholds come from each employee's shift (edit them under Shift).</li>
            <li>Regularization requests are approved by the employee's supervisor or a company admin.</li>
          </ul>
          {q.data?.items.length ? (
            <div className="mt-4 overflow-x-auto"><table className="w-full whitespace-nowrap text-small [&_td]:pr-3 [&_th]:pr-3"><thead><tr className="text-left text-ink-muted"><th className="py-1">Shift</th><th>Grace (min)</th><th>Half-day (min)</th><th>Full-day (min)</th></tr></thead>
              <tbody>{q.data.items.map((s) => <tr key={s.id} className="border-t border-line"><td className="py-1">{s.name}</td><td>{s.grace_in_min}</td><td>{s.half_day_min}</td><td>{s.full_day_min}</td></tr>)}</tbody></table></div>
          ) : <EmptyState title="No shifts yet" className="py-6" />}
        </CardBody>
      </Card>
    </>
  )
}
