import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { StatusBadge } from '@/components/ui/Badge'
import { DatePicker } from '@/components/ui/DatePicker'
import { Select } from '@/components/ui/Select'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { attendanceApi } from '@/lib/api/endpoints'
import type { DayRow } from '@/lib/api/types'
import { fmtDate, fmtMinutes, fmtTime, isoDate } from '@/lib/format'

const cols: ColumnDef<DayRow>[] = [
  { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } },
  { accessorKey: 'employee_name', header: 'Name', meta: { filter: 'text' } },
  { accessorKey: 'business_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.business_date } },
  { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} />, meta: { filter: 'select', options: ['PRESENT', 'ABSENT', 'HALF_DAY', 'LEAVE', 'HOLIDAY', 'WEEK_OFF', 'AUTO_ABSENT'].map((v) => ({ value: v, label: v })) } },
  { accessorKey: 'first_in', header: 'In', cell: (c) => fmtTime(c.getValue<string>()), meta: { exportValue: (r) => fmtTime(r.first_in) } },
  { accessorKey: 'last_out', header: 'Out', cell: (c) => fmtTime(c.getValue<string>()), meta: { exportValue: (r) => fmtTime(r.last_out) } },
  { accessorKey: 'worked_min', header: 'Worked', cell: (c) => fmtMinutes(c.getValue<number>()), meta: { exportValue: (r) => fmtMinutes(r.worked_min) } },
  { accessorKey: 'late_min', header: 'Late (min)' },
]

export function TeamAttendancePage({ title = 'Team Attendance' }: { title?: string }) {
  const today = isoDate(new Date())
  const [from, setFrom] = useState(today)
  const [to, setTo] = useState(today)
  const [view, setView] = useState('days')
  const q = useQuery({ queryKey: ['attendance', 'team', from, to], queryFn: () => attendanceApi.team({ from, to }) })
  const auto = useQuery({ queryKey: ['attendance', 'auto-absent', from, to], queryFn: () => attendanceApi.autoAbsent(from, to), enabled: view === 'auto' })
  return (
    <>
      <PageHeader title={title} crumbs={[{ label: 'Attendance' }]} />
      <DataTable<DayRow> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => `${r.employee_id}-${r.business_date}`} exportName={title}
        toolbar={<>
          <DatePicker label="From" value={from} onChange={(e) => setFrom(e.target.value)} wrapperClassName="w-full sm:w-44" />
          <DatePicker label="To" value={to} onChange={(e) => setTo(e.target.value)} wrapperClassName="w-full sm:w-44" />
          <Select label="View" placeholder={null} value={view} onChange={(e) => setView(e.target.value)} wrapperClassName="w-full sm:w-44" options={[{ value: 'days', label: 'Daily status' }, { value: 'auto', label: 'Auto-absent log' }]} />
        </>} />
      {view === 'auto' && (
        <div className="mt-4">
          <DataTable columns={[
            { accessorKey: 'emp_code', header: 'Emp ID' }, { accessorKey: 'employee_name', header: 'Name' },
            { accessorKey: 'business_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()) },
            { accessorKey: 'check_in_at', header: 'Checked in', cell: (c) => fmtTime(c.getValue<string>()) },
            { accessorKey: 'marked_at', header: 'Marked absent', cell: (c) => fmtTime(c.getValue<string>()) },
            { accessorKey: 'correction_reason', header: 'Correction' }]} data={auto.data?.items ?? []} loading={auto.isLoading} emptyTitle="No auto-absent records" />
        </div>)}
    </>
  )
}
