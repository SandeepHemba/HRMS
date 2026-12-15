import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy } from 'lucide-react'
import { useEffect } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useState } from 'react'
import { z } from 'zod'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Modal } from '@/components/ui/Modal'
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { Form, FormField, applyServerErrors, useZodForm } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { employeeApi } from '@/lib/api/endpoints'
import type { EmployeeCreated, EmployeeInput } from '@/lib/api/types'
import { todayIso } from '@/lib/format'
import { useMasters, useProjects, useSupervisors } from '../shared/useMasters'

const schema = z.object({
  first_name: z.string().trim().min(1, 'Required').max(80), last_name: z.string().trim().max(80).optional(),
  gender: z.string().optional(), dob: z.string().optional(),
  email: z.union([z.literal(''), z.email('Enter a valid email')]).optional(), mobile: z.string().trim().regex(/^([+\d][\d\s-]{9,14})?$/, 'Enter a valid mobile number').optional(),
  role: z.enum(['EMPLOYEE', 'SUPERVISOR']), designation_id: z.string().min(1, 'Select a designation'),
  department_id: z.string().optional(), location_id: z.string().optional(), project_id: z.string().optional(), shift_id: z.string().optional(), supervisor_id: z.string().optional(),
  doj: z.string().min(1, 'Required'),
}).refine((v) => !!v.email || !!v.mobile, { path: ['email'], message: 'Provide an email or a mobile number to sign in with' })
type F = z.infer<typeof schema>

const nul = (s?: string) => (s ? s : null)

/** Shows the one-time temporary password after create / reset. */
export function TempPasswordModal({ result, onClose }: { result: EmployeeCreated | null; onClose: () => void }) {
  const toast = useToast()
  const copy = async () => { await navigator.clipboard.writeText(result!.temporary_password); toast.success('Copied to clipboard') }
  return (
    <Modal open={!!result} onClose={onClose} title="Temporary password" size="sm" dismissible={false}
      footer={<Button onClick={onClose}>Done</Button>}>
      {result && (
        <div className="space-y-3">
          <p className="text-body">Share this with <b>{result.first_name} {result.last_name}</b> ({result.emp_code}). It is shown only once and must be changed at first sign-in.</p>
          <div className="flex items-center justify-between gap-2 rounded border border-line bg-page px-3 py-2">
            <code className="select-all font-mono text-lg">{result.temporary_password}</code>
            <Button variant="outlined" size="sm" icon={<Copy className="size-4" />} onClick={() => void copy()}>Copy</Button>
          </div>
        </div>)}
    </Modal>
  )
}

export function EmployeeFormPage({ base = '/admin/employees' }: { base?: string }) {
  const { id } = useParams()
  const editing = !!id
  const nav = useNavigate()
  const qc = useQueryClient()
  const toast = useToast()
  const m = useMasters()
  const { projects } = useProjects()
  const sups = useSupervisors()
  const [created, setCreated] = useState<EmployeeCreated | null>(null)
  const emp = useQuery({ queryKey: ['employees', id], queryFn: () => employeeApi.get(id!), enabled: editing })
  const form = useZodForm<F>(schema, { first_name: '', last_name: '', gender: '', dob: '', email: '', mobile: '', role: 'EMPLOYEE', designation_id: '', department_id: '', location_id: '', project_id: '', shift_id: '', supervisor_id: '', doj: todayIso() })
  useEffect(() => {
    const e = emp.data
    if (e) form.reset({ first_name: e.first_name, last_name: e.last_name, gender: e.gender ?? '', dob: e.dob ?? '', email: e.email ?? '', mobile: e.mobile ?? '', role: e.role === 'SUPERVISOR' ? 'SUPERVISOR' : 'EMPLOYEE', designation_id: e.designation_id, department_id: e.department_id ?? '', location_id: e.location_id ?? '', project_id: e.project_id ?? '', shift_id: e.shift_id ?? '', supervisor_id: e.supervisor_id ?? '', doj: e.doj })
  }, [emp.data]) // eslint-disable-line react-hooks/exhaustive-deps

  const desig = m.designations.find((d) => d.id === form.watch('designation_id'))
  const save = useMutation({
    mutationFn: (v: F) => {
      const body: EmployeeInput = { first_name: v.first_name, last_name: v.last_name || undefined, gender: v.gender || undefined, dob: v.dob || undefined, email: v.email || undefined, mobile: v.mobile || undefined,
        designation_id: v.designation_id, department_id: nul(v.department_id), location_id: nul(v.location_id), project_id: nul(v.project_id), shift_id: nul(v.shift_id), supervisor_id: nul(v.supervisor_id), doj: emp.data?.doj_locked ? emp.data.doj : v.doj, role: v.role }
      return editing ? employeeApi.update(id!, body) : employeeApi.create(body)
    },
    onSuccess: (r) => { void qc.invalidateQueries({ queryKey: ['employees'] }); if (editing) { toast.success('Employee updated'); nav(`${base}/${id}`) } else setCreated(r as EmployeeCreated) },
    onError: (e) => { if (!applyServerErrors(form, e)) toast.error(e) },
  })

  if (editing && emp.isLoading) return <PageLoader />
  const opts = <T extends { id: string; name: string }>(l: T[]) => l.map((x) => ({ value: x.id, label: x.name }))
  return (
    <>
      <PageHeader title={editing ? 'Edit employee' : 'Onboard employee'} crumbs={[{ label: 'Employees', to: base }]} />
      <Card>
        <CardHeader title="Employee details" />
        <CardBody>
          <Form form={form} onSubmit={(v) => save.mutate(v)}>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <FormField<F> name="first_name" label="First name" required />
              <FormField<F> name="last_name" label="Last name" />
              <FormField<F> name="gender" label="Gender" kind="select" options={[{ value: 'MALE', label: 'Male' }, { value: 'FEMALE', label: 'Female' }, { value: 'OTHER', label: 'Other' }]} />
              <FormField<F> name="dob" label="Date of birth" kind="date" />
              <FormField<F> name="email" label="Email" kind="email" />
              <FormField<F> name="mobile" label="Mobile" kind="tel" />
              <FormField<F> name="designation_id" label="Designation" kind="select" required options={opts(m.designations)} />
              <FormField<F> name="department_id" label="Department" kind="select" options={opts(m.departments)} />
              <FormField<F> name="location_id" label="Work location" kind="select" options={opts(m.locations)} />
              <FormField<F> name="project_id" label="Project" kind="select" options={projects.map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` }))} />
              <FormField<F> name="shift_id" label="Shift" kind="select" options={opts(m.shifts)} />
              <FormField<F> name="role" label="Role" kind="select" required options={[{ value: 'EMPLOYEE', label: 'Employee' }, { value: 'SUPERVISOR', label: 'Supervisor' }]} />
              <FormField<F> name="supervisor_id" label="Reports to" kind="select" options={(sups.data ?? []).filter((s) => s.id !== id).map((s) => ({ value: s.id, label: `${s.first_name} ${s.last_name} (${s.emp_code})` }))} />
              <FormField<F> name="doj" label="Date of joining" kind="date" required disabled={!!emp.data?.doj_locked}
                hint={emp.data?.doj_locked ? 'Locked: attendance, leave, salary or loan records already depend on this date' : undefined} />
            </div>
            {!editing && (
              <p className="mt-4 rounded border border-line bg-primary-50 px-3 py-2 text-small" aria-live="polite">
                Employee ID preview: <b className="font-mono">{desig ? `${desig.id_prefix}${String(new Date(form.watch('doj') || Date.now()).getFullYear()).slice(2)}…` : 'select a designation'}</b>
                <span className="text-ink-muted"> — the final ID with its sequence is assigned on save.</span>
              </p>)}
            <div className="mt-6 flex justify-end gap-2">
              <Button variant="text" onClick={() => nav(base)}>Cancel</Button>
              <Button type="submit" loading={save.isPending}>{editing ? 'Save changes' : 'Create employee'}</Button>
            </div>
          </Form>
        </CardBody>
      </Card>
      <TempPasswordModal result={created} onClose={() => { const c = created; setCreated(null); if (c) nav(`${base}/${c.id}`) }} />
    </>
  )
}
