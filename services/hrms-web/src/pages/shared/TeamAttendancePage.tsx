import { ProjectFilter } from '@/components/data/ProjectFilter'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { BadgeCheck, Clock, FileUp, Pencil, PencilLine, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { DatePicker } from '@/components/ui/DatePicker'
import { Select } from '@/components/ui/Select'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { useAuth } from '@/lib/auth/AuthContext'
import { attendanceApi, employeeApi } from '@/lib/api/endpoints'
import type { DayRow } from '@/lib/api/types'
import { fmtDate, fmtMinutes, fmtTime, isoDate } from '@/lib/format'
import { EntryDialog, SOURCE_LABEL, SourceBadge, sourceOf, VerifyDialog } from './AttendanceEntry'
import { AssignOvertimeDialog, OvertimeSlotList } from './OvertimeSlots'

const cols: ColumnDef<DayRow>[] = [
  { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } },
  { accessorKey: 'employee_name', header: 'Name', meta: { filter: 'text' } },
  { accessorKey: 'project_code', header: 'Project', cell: (c) => c.getValue<string | undefined>() ?? '—', meta: { exportValue: (r) => r.project_code ?? '' } },
  { accessorKey: 'business_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.business_date } },
  { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} />, meta: { filter: 'select', options: ['PRESENT', 'ABSENT', 'HALF_DAY', 'LEAVE', 'HOLIDAY', 'WEEK_OFF', 'AUTO_ABSENT'].map((v) => ({ value: v, label: v })) } },
  { accessorKey: 'first_in', header: 'In', cell: (c) => fmtTime(c.getValue<string>()), meta: { exportValue: (r) => fmtTime(r.first_in) } },
  { accessorKey: 'last_out', header: 'Out', cell: (c) => fmtTime(c.getValue<string>()), meta: { exportValue: (r) => fmtTime(r.last_out) } },
  { accessorKey: 'worked_min', header: 'Worked', cell: (c) => fmtMinutes(c.getValue<number>()), meta: { exportValue: (r) => fmtMinutes(r.worked_min) } },
  { accessorKey: 'late_min', header: 'Late (min)' },
  { id: 'ot', header: 'Approved OT', accessorFn: (r) => (r.approved_ot_minutes ? fmtMinutes(r.approved_ot_minutes) : '—') },
  { id: 'source', header: 'Source', accessorFn: (r) => { const s = sourceOf(r); return s ? SOURCE_LABEL[s] + (r.verified_at ? ' (verified)' : '') : '' }, cell: (c) => <SourceBadge row={c.row.original} />, meta: { filter: 'select', options: Object.values(SOURCE_LABEL).map((v) => ({ value: v, label: v })) } },
]

/** Days that cannot be verified or corrected by a person: approved leave and holidays are decided elsewhere. */
const FIXED = new Set(['LEAVE', 'HOLIDAY'])

export function TeamAttendancePage({ title = 'Team Attendance' }: { title?: string }) {
  const { user } = useAuth()
  const isSup = user?.role === 'SUPERVISOR'
  const isAdmin = user?.role === 'COMPANY_ADMIN'
  const today = isoDate(new Date())
  const [from, setFrom] = useState(today)
  const [to, setTo] = useState(today)
  const [view, setView] = useState('days')
  const [project, setProject] = useState('')
  const [verify, setVerify] = useState<DayRow | null>(null)
  const [entry, setEntry] = useState<{ row?: DayRow } | null>(null)
  const [overtime, setOvertime] = useState(false)
  const q = useQuery({ queryKey: ['attendance', 'team', from, to, project], queryFn: () => attendanceApi.team({ from, to, project_id: project || undefined }) })
  const auto = useQuery({ queryKey: ['attendance', 'auto-absent', from, to], queryFn: () => attendanceApi.autoAbsent(from, to), enabled: view === 'auto' })
  // A supervisor can only verify or enter their direct reports; the server enforces it, the UI just offers the action where it applies.
  const me = useQuery({ queryKey: ['employees', 'me'], queryFn: employeeApi.me, enabled: isSup })
  const direct = useQuery({ queryKey: ['employees', 'direct', me.data?.id], queryFn: () => employeeApi.list({ supervisor_id: me.data!.id, page_size: 100 }), enabled: isSup && !!me.data })
  const directIds = useMemo(() => new Set((direct.data?.items ?? []).map((e) => e.id)), [direct.data])
  const canAct = (r: DayRow) => !FIXED.has(r.status) && (isAdmin || (isSup && directIds.has(r.employee_id) && r.employee_id !== me.data?.id))
  return (
    <>
      <PageHeader title={title} crumbs={[{ label: 'Attendance' }]}
        actions={(isSup || isAdmin) ? <div className="flex flex-wrap gap-2">
          {isAdmin && <Link to="/admin/attendance/import"><Button variant="outlined" icon={<FileUp className="size-4" />}>Bulk import</Button></Link>}
          <Button variant="outlined" icon={<Clock className="size-4" />} onClick={() => setOvertime(true)}>Assign overtime</Button>
          <Button icon={isAdmin ? <PencilLine className="size-4" /> : <Plus className="size-4" />} onClick={() => setEntry({})}>{isAdmin ? 'Admin override' : 'Mark attendance'}</Button>
        </div> : undefined} />
      <DataTable<DayRow> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => `${r.employee_id}-${r.business_date}`} exportName={title}
        rowActions={(isSup || isAdmin) ? (r) => canAct(r) ? (
          <span className="inline-flex gap-1">
            {isSup && !r.verified_at && <IconButton label={`Verify ${r.employee_name} on ${fmtDate(r.business_date)}`} onClick={() => setVerify(r)}><BadgeCheck className="size-4 text-success" /></IconButton>}
            <IconButton label={`${isAdmin ? 'Override' : 'Correct'} ${r.employee_name} on ${fmtDate(r.business_date)}`} onClick={() => setEntry({ row: r })}><Pencil className="size-4" /></IconButton>
          </span>) : null : undefined}
        toolbar={<>
          <DatePicker label="From" value={from} onChange={(e) => setFrom(e.target.value)} wrapperClassName="w-full sm:w-44" />
          <DatePicker label="To" value={to} onChange={(e) => setTo(e.target.value)} wrapperClassName="w-full sm:w-44" />
          <ProjectFilter value={project} onChange={setProject} className="w-full sm:w-52" />
          <Select label="View" placeholder={null} value={view} onChange={(e) => setView(e.target.value)} wrapperClassName="w-full sm:w-44" options={[{ value: 'days', label: 'Daily status' }, { value: 'auto', label: 'Auto-absent log' }, { value: 'ot', label: 'Overtime slots' }]} />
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
      {view === 'ot' && <div className="mt-4"><OvertimeSlotList from={from} to={to} canCancel={isSup || isAdmin} /></div>}
      {overtime && <AssignOvertimeDialog mode={isAdmin ? 'admin' : 'team'} onClose={() => setOvertime(false)} />}
      {verify && <VerifyDialog row={verify} onClose={() => setVerify(null)} />}
      {entry && <EntryDialog mode={isAdmin ? 'admin' : 'team'} initial={entry.row} onClose={() => setEntry(null)} />}
    </>
  )
}
