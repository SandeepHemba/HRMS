import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { KeyRound, LockOpen, ShieldOff, UserCog } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { IconButton } from '@/components/ui/Button'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Input } from '@/components/ui/Input'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { adminApi, type AdminUser } from '@/lib/api/admin'
import { fmtDateTime } from '@/lib/format'
import { useAuth } from '@/lib/auth/AuthContext'
import { TextPrompt, label } from '../finance/shared'

const ROLES = ['EMPLOYEE', 'SUPERVISOR', 'COMPANY_ADMIN']

function Users() {
  const qc = useQueryClient(); const toast = useToast(); const { user: me } = useAuth()
  const [role, setRole] = useState(''); const [locked, setLocked] = useState(''); const [text, setText] = useState('')
  const [dlg, setDlg] = useState<{ kind: 'role' | 'reset' | 'totp'; u: AdminUser } | null>(null)
  const [newRole, setNewRole] = useState('EMPLOYEE'); const [temp, setTemp] = useState<string | null>(null)
  const q = useQuery({ queryKey: ['admin', 'users', role, locked, text], queryFn: () => adminApi.users({ role: role || undefined, locked: locked === 'yes' || undefined, q: text || undefined, page_size: 100 }) })
  const done = (m: string) => { toast.success(m); void qc.invalidateQueries({ queryKey: ['admin'] }) }
  const setRoleM = useMutation({ mutationFn: () => adminApi.setRole(dlg!.u.id, newRole), onSuccess: () => { done('Role updated; the user was signed out'); setDlg(null) }, onError: toast.error })
  const unlock = useMutation({ mutationFn: (id: string) => adminApi.unlock(id), onSuccess: () => done('Account unlocked'), onError: toast.error })
  const reset = useMutation({ mutationFn: () => adminApi.resetPassword(dlg!.u.id), onSuccess: (r) => { setTemp(r.temporary_password); done('Password reset') }, onError: toast.error })
  const totp = useMutation({ mutationFn: (reason: string) => adminApi.disableTotp(dlg!.u.id, reason), onSuccess: () => { done('Two-factor removed'); setDlg(null) }, onError: toast.error })
  const cols: ColumnDef<AdminUser, any>[] = [
    { accessorKey: 'full_name', header: 'Name', meta: { filter: 'text' } }, { accessorKey: 'employee_code', header: 'Login ID', cell: (c) => c.getValue<string | null>() ?? c.row.original.email ?? '—' },
    { accessorKey: 'role', header: 'Role', cell: (c) => <Badge tone={c.getValue<string>() === 'COMPANY_ADMIN' ? 'primary' : 'neutral'}>{label(c.getValue<string>())}</Badge> },
    { accessorKey: 'status', header: 'Account', cell: (c) => (c.row.original.locked ? <Badge tone="danger" dot>Locked</Badge> : <StatusBadge status={c.getValue<string>()} />) },
    { accessorKey: 'totp_enabled', header: '2FA', cell: (c) => (c.getValue<boolean>() ? 'On' : 'Off') },
    { accessorKey: 'last_login_at', header: 'Last sign-in', cell: (c) => (c.getValue<string | null>() ? fmtDateTime(c.getValue<string>()) : 'Never'), meta: { exportValue: (r: AdminUser) => r.last_login_at ?? '' } },
  ]
  return (<>
    <DataTable<AdminUser> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Users" emptyTitle="No users match"
      toolbar={<div className="flex w-full flex-col gap-3 sm:w-auto sm:flex-row">
        <Input label="Search" value={text} onChange={(e) => setText(e.target.value)} wrapperClassName="sm:w-56" />
        <Select label="Role" placeholder="All roles" wrapperClassName="sm:w-44" value={role} onChange={(e) => setRole(e.target.value)} options={ROLES.map((r) => ({ value: r, label: label(r) }))} />
        <Select label="Lock state" placeholder="All" wrapperClassName="sm:w-36" value={locked} onChange={(e) => setLocked(e.target.value)} options={[{ value: 'yes', label: 'Locked only' }]} /></div>}
      rowActions={(r) => <div className="flex">
        {r.id !== me?.id && <IconButton label={`Change role of ${r.full_name}`} onClick={() => { setNewRole(r.role === 'EMPLOYEE' ? 'SUPERVISOR' : 'EMPLOYEE'); setDlg({ kind: 'role', u: r }) }}><UserCog className="size-4" /></IconButton>}
        <IconButton label={`Reset password of ${r.full_name}`} onClick={() => { setTemp(null); setDlg({ kind: 'reset', u: r }) }}><KeyRound className="size-4" /></IconButton>
        {r.locked && <IconButton label={`Unlock ${r.full_name}`} onClick={() => unlock.mutate(r.id)}><LockOpen className="size-4" /></IconButton>}
        {r.totp_enabled && r.id !== me?.id && <IconButton label={`Remove two-factor of ${r.full_name}`} onClick={() => setDlg({ kind: 'totp', u: r })}><ShieldOff className="size-4" /></IconButton>}</div>} />
    <Modal open={dlg?.kind === 'role'} onClose={() => setDlg(null)} title={`Change role · ${dlg?.u.full_name ?? ''}`} size="sm" footer={<ModalActions onCancel={() => setDlg(null)} submitLabel="Change role" loading={setRoleM.isPending} disabled={newRole === dlg?.u.role} onSubmit={() => setRoleM.mutate()} />}>
      <div className="space-y-3"><Select label="New role" placeholder={null} value={newRole} onChange={(e) => setNewRole(e.target.value)} options={ROLES.map((r) => ({ value: r, label: label(r) }))} />
        <p className="text-small text-ink-muted">Current role: {dlg ? label(dlg.u.role) : ''}. The user is signed out and gets the new permissions at the next sign-in. A supervisor with direct reports cannot be demoted until they are reassigned.</p></div>
    </Modal>
    <Modal open={dlg?.kind === 'reset'} onClose={() => { setDlg(null); setTemp(null) }} title={`Reset password · ${dlg?.u.full_name ?? ''}`} size="sm"
      footer={temp ? <ModalActions onCancel={() => { setDlg(null); setTemp(null) }} cancelLabel="Close" submitLabel="Done" onSubmit={() => { setDlg(null); setTemp(null) }} /> : <ModalActions onCancel={() => setDlg(null)} submitLabel="Reset password" loading={reset.isPending} onSubmit={() => reset.mutate()} />}>
      {temp ? <div className="space-y-2"><p className="text-small">Share this temporary password securely. It is shown only once and must be changed at the next sign-in.</p><p className="rounded bg-surface-alt p-3 text-center font-mono text-h6" data-testid="temp-password">{temp}</p></div>
        : <p className="text-small text-ink-muted">A new temporary password is generated, any lockout is cleared, and the user is signed out everywhere.</p>}
    </Modal>
    <TextPrompt open={dlg?.kind === 'totp'} title={`Remove two-factor · ${dlg?.u.full_name ?? ''}`} field="Reason" hint="Recorded in the audit trail. The user enrols again at next sign-in if their role requires it." submitLabel="Remove" loading={totp.isPending} onClose={() => setDlg(null)} onSubmit={(v) => totp.mutate(v)} />
  </>)
}

function Roles() {
  const q = useQuery({ queryKey: ['admin', 'roles'], queryFn: adminApi.roles })
  return (
    <div className="grid gap-4 pt-4 md:grid-cols-2 xl:grid-cols-3">
      {(q.data?.items ?? []).map((r) => (
        <Card key={r.role}><CardHeader title={label(r.role)} action={<Badge tone="primary">{r.users} {r.users === 1 ? 'user' : 'users'}</Badge>} />
          <CardBody><ul className="max-h-80 space-y-1.5 overflow-y-auto text-small">{r.permissions.map((p) => <li key={p.code}><code className="text-caption">{p.code}</code><span className="block text-caption text-ink-muted">{p.description}</span></li>)}</ul></CardBody></Card>
      ))}
    </div>
  )
}

export function UsersRolesPage() {
  return (<>
    <PageHeader title="Users & Roles" crumbs={[{ label: 'Administration' }]} subtitle="Manage sign-in accounts. Every change is recorded in the audit log." />
    <Tabs tabs={[{ id: 'users', label: 'Users', content: <div className="pt-4"><Users /></div> }, { id: 'roles', label: 'Roles & permissions', content: <Roles /> }]} />
  </>)
}
