import { fmtClock } from '@/lib/format'
import { z } from 'zod'
import { Badge } from '@/components/ui/Badge'
import type { Department, Designation, Location, Shift } from '@/lib/api/types'
import { MasterCrudPage } from './MasterCrudPage'

const code = z.string().trim().min(1, 'Required').max(20, 'Max 20 characters')
const name = z.string().trim().min(1, 'Required').max(120, 'Max 120 characters')
const DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']

const deptSchema = z.object({ code, name })
type DeptF = z.infer<typeof deptSchema>
export const DepartmentsPage = () => (
  <MasterCrudPage<Department, DeptF> cfg={{
    kind: 'departments', title: 'Department', schema: deptSchema,
    columns: [{ accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } }],
    fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }],
    blank: { code: '', name: '' }, toForm: (r) => ({ code: r.code, name: r.name }), toBody: (f) => ({ ...f, parent_id: null }),
  }} />
)

const desigSchema = z.object({ code, name, id_prefix: z.string().trim().toUpperCase().regex(/^[A-Z]{1,6}$/, '1-6 capital letters') })
type DesigF = z.infer<typeof desigSchema>
export const DesignationsPage = () => (
  <MasterCrudPage<Designation, DesigF> cfg={{
    kind: 'designations', title: 'Designation', schema: desigSchema,
    columns: [{ accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } }, { accessorKey: 'id_prefix', header: 'Employee ID prefix' }],
    fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true },
      { name: 'id_prefix', label: 'Employee ID prefix', required: true, maxLength: 6, hint: 'Employee IDs look like PREFIX + year + sequence' }],
    blank: { code: '', name: '', id_prefix: '' }, toForm: (r) => ({ code: r.code, name: r.name, id_prefix: r.id_prefix }), toBody: (f) => f,
  }} />
)

const locSchema = z.object({ code, name, address: z.string().trim().max(500).optional(), capture_gps: z.boolean() })
type LocF = z.infer<typeof locSchema>
export const LocationsPage = () => (
  <MasterCrudPage<Location, LocF> cfg={{
    kind: 'locations', title: 'Work Location', schema: locSchema,
    columns: [{ accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } }, { accessorKey: 'address', header: 'Address' },
      { accessorKey: 'capture_gps', header: 'GPS on check-in', cell: (c) => (c.getValue<boolean>() ? <Badge tone="info">Required</Badge> : <Badge>Off</Badge>), meta: { exportValue: (r) => (r.capture_gps ? 'Yes' : 'No') } }],
    fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true }, { name: 'address', label: 'Address', kind: 'textarea', full: true, rows: 2 },
      { name: 'capture_gps', label: 'Capture GPS coordinates on check-in / check-out', kind: 'switch', full: true }],
    blank: { code: '', name: '', address: '', capture_gps: false },
    toForm: (r) => ({ code: r.code, name: r.name, address: r.address, capture_gps: r.capture_gps }), toBody: (f) => f,
  }} />
)

const mins = (l: string) => z.number({ error: `${l} is required` }).int().min(0).max(1440)
const time = z.string().regex(/^\d{2}:\d{2}/, 'Pick a time')
const shiftSchema = z.object({
  code, name, start_time: time, end_time: time, grace_in_min: mins('Grace'), half_day_min: mins('Half-day'), full_day_min: mins('Full-day'),
  weekly_off: z.string().trim().regex(/^([0-6](\s*,\s*[0-6])*)?$/, 'Comma-separated digits 0-6'),
})
type ShiftF = z.infer<typeof shiftSchema>
export const ShiftsPage = () => (
  <MasterCrudPage<Shift, ShiftF> cfg={{
    kind: 'shifts', title: 'Shift', schema: shiftSchema,
    columns: [{ accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } },
      { accessorKey: 'start_time', header: 'Start', cell: (c) => fmtClock(c.getValue<string>()) },
      { accessorKey: 'end_time', header: 'End', cell: (c) => fmtClock(c.getValue<string>()) },
      { accessorKey: 'is_overnight', header: 'Overnight', cell: (c) => (c.getValue<boolean>() ? <Badge tone="primary">Overnight</Badge> : '—'), meta: { exportValue: (r) => (r.is_overnight ? 'Yes' : 'No') } },
      { accessorKey: 'weekly_off', header: 'Weekly off', cell: (c) => c.getValue<number[]>().map((d) => DAYS[d]).join(', '), meta: { exportValue: (r) => r.weekly_off.map((d) => DAYS[d]).join(', ') } }],
    fields: [{ name: 'code', label: 'Code', required: true }, { name: 'name', label: 'Name', required: true },
      { name: 'start_time', label: 'Start time', kind: 'time', required: true }, { name: 'end_time', label: 'End time', kind: 'time', required: true, hint: 'Earlier than start = overnight shift' },
      { name: 'grace_in_min', label: 'Grace (min)', kind: 'number' }, { name: 'half_day_min', label: 'Half-day after (min)', kind: 'number' },
      { name: 'full_day_min', label: 'Full-day after (min)', kind: 'number' }, { name: 'weekly_off', label: 'Weekly off (0=Sun … 6=Sat)', hint: 'e.g. 0 or 0,6' }],
    blank: { code: '', name: '', start_time: '09:00', end_time: '18:00', grace_in_min: 15, half_day_min: 240, full_day_min: 480, weekly_off: '0' },
    toForm: (r) => ({ code: r.code, name: r.name, start_time: r.start_time.slice(0, 5), end_time: r.end_time.slice(0, 5), grace_in_min: r.grace_in_min, half_day_min: r.half_day_min, full_day_min: r.full_day_min, weekly_off: r.weekly_off.join(',') }),
    toBody: (f) => ({ ...f, weekly_off: f.weekly_off ? f.weekly_off.split(',').map((s) => Number(s.trim())) : [] }),
  }} />
)
