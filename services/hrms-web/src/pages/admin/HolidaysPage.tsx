import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { z } from 'zod'
import { Badge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { FormBuilder } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { leaveApi, orgApi } from '@/lib/api/endpoints'
import type { Holiday, Location } from '@/lib/api/types'
import { fmtDate } from '@/lib/format'

const schema = z.object({
  date: z.string().min(1, 'Pick a date'), name: z.string().trim().min(1, 'Required').max(120),
  kind: z.enum(['PUBLIC', 'OPTIONAL']), location_id: z.string().optional(),
})
type F = z.infer<typeof schema>

const columns: ColumnDef<Holiday, any>[] = [
  { accessorKey: 'date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.date } },
  { accessorKey: 'name', header: 'Holiday', meta: { filter: 'text' } },
  { accessorKey: 'kind', header: 'Type', cell: (c) => <Badge tone={c.getValue() === 'PUBLIC' ? 'primary' : 'neutral'}>{c.getValue<string>().toLowerCase()}</Badge>, meta: { exportValue: (r) => r.kind } },
  { accessorKey: 'location', header: 'Location', cell: (c) => c.getValue<string>() || 'All locations' },
]

export function HolidaysPage() {
  const qc = useQueryClient()
  const toast = useToast()
  const [year, setYear] = useState(new Date().getFullYear())
  const [adding, setAdding] = useState(false)
  const [del, setDel] = useState<Holiday | null>(null)
  const list = useQuery({ queryKey: ['holidays', year], queryFn: () => leaveApi.holidays(year) })
  const locs = useQuery({ queryKey: ['org', 'locations'], queryFn: () => orgApi.list<Location>('locations') })
  const inval = () => void qc.invalidateQueries({ queryKey: ['holidays'] })
  const add = useMutation({ mutationFn: (f: F) => leaveApi.addHoliday({ ...f, location_id: f.location_id || null }), onSuccess: () => { toast.success('Holiday added'); setAdding(false); inval() } })
  const rm = useMutation({ mutationFn: (h: Holiday) => leaveApi.deleteHoliday(h.id), onSuccess: () => { toast.success('Holiday removed'); setDel(null); inval() }, onError: toast.error })
  const years = [year - 1, year, year + 1]
  return (
    <>
      <PageHeader title="Holiday" crumbs={[{ label: 'Master Data' }]} />
      <DataTable<Holiday> columns={columns} data={list.data?.items ?? []} loading={list.isLoading} getRowId={(r) => r.id} onAdd={() => setAdding(true)} exportName={`Holidays ${year}`}
        toolbar={<Select label="Year" placeholder={null} value={String(year)} onChange={(e) => setYear(Number(e.target.value))} wrapperClassName="w-full sm:w-32" options={years.map((y) => ({ value: String(y), label: String(y) }))} />}
        rowActions={(r) => <IconButton label="Delete" onClick={() => setDel(r)}><Trash2 className="size-4 text-danger" /></IconButton>} />
      <Modal open={adding} onClose={() => setAdding(false)} title="Add holiday"
        footer={<><Button variant="text" onClick={() => setAdding(false)}>Cancel</Button><Button type="submit" form="holiday-form" loading={add.isPending}>Save</Button></>}>
        {adding && <FormBuilder<F> id="holiday-form" hideActions schema={schema} defaultValues={{ date: '', name: '', kind: 'PUBLIC', location_id: '' }} onSubmit={(f) => add.mutateAsync(f)}
          fields={[{ name: 'date', label: 'Date', kind: 'date', required: true }, { name: 'name', label: 'Name', required: true },
            { name: 'kind', label: 'Type', kind: 'select', options: [{ value: 'PUBLIC', label: 'Public' }, { value: 'OPTIONAL', label: 'Optional' }] },
            { name: 'location_id', label: 'Location', kind: 'select', hint: 'Empty applies to every location', options: (locs.data?.items ?? []).map((l) => ({ value: l.id, label: l.name })) }]} />}
      </Modal>
      <ConfirmDialog open={!!del} title="Remove holiday?" message={`${del?.name} on ${del ? fmtDate(del.date) : ''}`} confirmLabel="Remove" loading={rm.isPending} onCancel={() => setDel(null)} onConfirm={() => rm.mutate(del!)} />
    </>
  )
}
