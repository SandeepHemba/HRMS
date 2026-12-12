import { DatePicker } from '@/components/ui/DatePicker'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Megaphone, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { FileUploader } from '@/components/data/FileUploader'
import { PresignedFileViewer } from '@/components/data/PresignedFileViewer'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Card } from '@/components/ui/Card'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Drawer } from '@/components/ui/Drawer'
import { EmptyState } from '@/components/ui/EmptyState'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { DOC_TYPES, TICKET_CATEGORIES, peopleApi, type Announcement, type EmployeeDocument, type Ticket } from '@/lib/api/people'
import { fmtDate, fmtDateTime } from '@/lib/format'
import { useMasters } from '../shared/useMasters'
import { EmployeeSelect, KV, ViewButton, isoLocalToUtc, label } from './shared'

const opts = (xs: string[]) => xs.map((v) => ({ value: v, label: label(v) }))

// ---------------------------------------------------------------- announcements

export function AnnouncementsAdminPage() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'announcements'], queryFn: peopleApi.announcements })
  const m = useMasters()
  const [edit, setEdit] = useState<{ id?: string } | null>(null)
  const [f, setF] = useState({ title: '', body: '', priority: 'NORMAL', dept: '', expires: '' })
  const [withdraw, setWithdraw] = useState<Announcement | null>(null)
  const done = () => { void qc.invalidateQueries({ queryKey: ['people'] }) }
  const save = useMutation({ mutationFn: () => peopleApi.saveAnnouncement(edit?.id, { title: f.title, body: f.body, priority: f.priority, target_department_id: f.dept || null, expires_at: isoLocalToUtc(f.expires) }),
    onSuccess: () => { toast.success('Announcement published'); setEdit(null); done() }, onError: toast.error })
  const stop = useMutation({ mutationFn: (id: string) => peopleApi.withdrawAnnouncement(id), onSuccess: () => { toast.success('Announcement withdrawn'); setWithdraw(null); done() }, onError: toast.error })
  const cols: ColumnDef<Announcement, any>[] = [
    { accessorKey: 'title', header: 'Title', meta: { filter: 'text' } },
    { accessorKey: 'priority', header: 'Priority', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'target_department', header: 'Audience', cell: (c) => c.getValue<string>() || 'Everyone' },
    { accessorKey: 'published_at', header: 'Published', cell: (c) => fmtDateTime(c.getValue<string>()) },
    { accessorKey: 'expires_at', header: 'Expires', cell: (c) => (c.getValue<string | null>() ? fmtDateTime(c.getValue<string>()) : 'Never') },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'ACTIVE' : 'CANCELLED'} /> },
  ]
  return (<>
    <PageHeader title="Announcements" subtitle="Broadcast to everyone or to one department. Urgent posts are pinned to the top of the feed." />
    <DataTable<Announcement> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No announcements yet"
      onAdd={() => { setF({ title: '', body: '', priority: 'NORMAL', dept: '', expires: '' }); setEdit({}) }} addLabel="Publish"
      rowActions={(r) => r.is_active ? <IconButton label={`Withdraw ${r.title}`} onClick={() => setWithdraw(r)}><Trash2 className="size-4" /></IconButton> : null} />
    <Modal open={!!edit} onClose={() => setEdit(null)} title="Publish an announcement"
      footer={<ModalActions onCancel={() => setEdit(null)} submitLabel="Publish" loading={save.isPending} disabled={!f.title.trim() || !f.body.trim()} onSubmit={() => save.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label="Title" value={f.title} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, title: e.target.value })} data-autofocus />
        <Textarea label="Message" rows={5} value={f.body} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, body: e.target.value })} />
        <Select label="Priority" placeholder={null} value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })} options={opts(['NORMAL', 'URGENT'])} />
        <Select label="Audience" placeholder="Everyone" value={f.dept} onChange={(e) => setF({ ...f, dept: e.target.value })} options={m.departments.map((d) => ({ value: d.id, label: d.name }))} />
        <DatePicker label="Expires (optional)" kind="datetime-local" value={f.expires} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, expires: e.target.value })} />
      </div>
    </Modal>
    <ConfirmDialog open={!!withdraw} onCancel={() => setWithdraw(null)} loading={stop.isPending} confirmLabel="Withdraw" title="Withdraw this announcement?"
      message="It disappears from every employee's feed." onConfirm={() => withdraw && stop.mutate(withdraw.id)} />
  </>)
}

/** Everyone: the company announcement feed. */
export function AnnouncementFeedPage() {
  const q = useQuery({ queryKey: ['people', 'feed'], queryFn: peopleApi.feed })
  const items = q.data?.items ?? []
  return (<>
    <PageHeader title="Announcements" subtitle="News and notices from your company." />
    {q.isLoading ? null : items.length === 0 ? <EmptyState title="No announcements" description="You are all caught up." /> : (
      <div className="space-y-3">
        {items.map((a) => (
          <Card key={a.id} className={`space-y-2 p-4 ${a.priority === 'URGENT' ? 'border-l-4 border-danger' : ''}`}>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="flex items-center gap-2 text-body font-medium"><Megaphone className="size-4 text-primary" aria-hidden />{a.title}</h2>
              <div className="flex items-center gap-2">{a.priority === 'URGENT' && <Badge tone="danger">Urgent</Badge>}{a.target_department && <Badge tone="info">{a.target_department}</Badge>}<span className="text-caption text-ink-muted">{fmtDateTime(a.published_at)}</span></div>
            </div>
            <p className="whitespace-pre-wrap text-small">{a.body}</p>
          </Card>))}
      </div>)}
  </>)
}

// ---------------------------------------------------------------- tickets

function Thread({ t, scope, onChange }: { t: Ticket; scope: 'admin' | 'mine'; onChange: () => void }) {
  const toast = useToast()
  const [msg, setMsg] = useState('')
  const reply = useMutation({ mutationFn: () => peopleApi.reply(scope, t.id, msg.trim()), onSuccess: () => { setMsg(''); onChange() }, onError: toast.error })
  const upd = useMutation({ mutationFn: (status: string) => peopleApi.updateTicket(t.id, { status }), onSuccess: () => { toast.success('Ticket updated'); onChange() }, onError: toast.error })
  const closed = t.status === 'CLOSED'
  return (
    <div className="space-y-4">
      <dl className="grid grid-cols-2 gap-3">
        <KV k="Raised by">{t.employee_name} ({t.emp_code})</KV><KV k="Category">{label(t.category)}</KV>
        <KV k="Priority"><StatusBadge status={t.priority} /></KV><KV k="Status"><StatusBadge status={t.status} /></KV>
        <KV k="Raised">{fmtDateTime(t.created_at)}</KV>
        <KV k="Attachment">{t.has_attachment ? <PresignedFileViewer queryKey={['people', 'ticket-file', t.id]} fetchUrl={() => peopleApi.ticketAttachment(scope, t.id)} title={t.ticket_number} label="Open" /> : 'None'}</KV>
      </dl>
      <div className="rounded bg-surface-alt p-3 text-small"><p className="mb-1 font-medium">{t.subject}</p><p className="whitespace-pre-wrap">{t.description}</p></div>
      <ol className="space-y-2" aria-label="Conversation">
        {(t.messages ?? []).map((m) => (
          <li key={m.id} className={`max-w-[92%] rounded p-3 text-small ${m.author_role === 'EMPLOYEE' || m.author_role === 'SUPERVISOR' ? 'bg-primary-50' : 'ml-auto bg-info-soft'}`}>
            <p className="mb-0.5 text-caption text-ink-muted">{m.author_role === 'COMPANY_ADMIN' ? 'HR' : 'Employee'} · {fmtDateTime(m.created_at)}</p>
            <p className="whitespace-pre-wrap">{m.message}</p>
          </li>))}
      </ol>
      {scope === 'admin' && !closed && (
        <div className="flex flex-wrap gap-2">
          {t.status !== 'RESOLVED' && <Button size="sm" variant="outlined" loading={upd.isPending} onClick={() => upd.mutate('RESOLVED')}>Mark resolved</Button>}
          <Button size="sm" variant="outlined" loading={upd.isPending} onClick={() => upd.mutate('CLOSED')}>Close ticket</Button>
        </div>)}
      {!closed ? (
        <div className="space-y-2"><Textarea label={scope === 'admin' ? 'Reply to the employee' : 'Add a message'} rows={3} value={msg} onChange={(e) => setMsg(e.target.value)} />
          <Button loading={reply.isPending} disabled={!msg.trim()} onClick={() => reply.mutate()}>Send</Button></div>
      ) : <p className="text-small text-ink-muted">This ticket is closed.</p>}
    </div>
  )
}

const ticketCols: ColumnDef<Ticket, any>[] = [
  { accessorKey: 'ticket_number', header: 'Ticket', meta: { filter: 'text' } }, { accessorKey: 'subject', header: 'Subject', meta: { filter: 'text' } },
  { accessorKey: 'category', header: 'Category', cell: (c) => label(c.getValue<string>()), meta: { filter: 'select', options: opts(TICKET_CATEGORIES) } },
  { accessorKey: 'priority', header: 'Priority', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  { accessorKey: 'updated_at', header: 'Updated', cell: (c) => fmtDateTime(c.getValue<string>()) },
]

export function TicketInboxPage() {
  const qc = useQueryClient()
  const [status, setStatus] = useState('')
  const q = useQuery({ queryKey: ['people', 'tickets', 'admin', status], queryFn: () => peopleApi.tickets('admin', status || undefined) })
  const [sel, setSel] = useState<string | null>(null)
  const one = useQuery({ queryKey: ['people', 'ticket', 'admin', sel], queryFn: () => peopleApi.ticket('admin', sel!), enabled: !!sel })
  const cols: ColumnDef<Ticket, any>[] = [{ accessorKey: 'emp_code', header: 'Emp ID' }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } }, ...ticketCols]
  return (<>
    <PageHeader title="HR Tickets" subtitle="Employee support requests. Replying moves a ticket into progress." />
    <div className="mb-4 max-w-xs"><Select label="Status" placeholder="All statuses" value={status} onChange={(e) => setStatus(e.target.value)} options={opts(['OPEN', 'IN_PROGRESS', 'RESOLVED', 'CLOSED'])} /></div>
    <DataTable<Ticket> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No tickets" rowActions={(r) => <ViewButton name={r.ticket_number} onClick={() => setSel(r.id)} />} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={one.data?.ticket_number ?? 'Ticket'} subtitle={one.data?.subject} width="w-[min(100vw,560px)]">
      {one.data && <Thread t={one.data} scope="admin" onChange={() => { void qc.invalidateQueries({ queryKey: ['people'] }) }} />}
    </Drawer>
  </>)
}

export function MyTicketsPage() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'tickets', 'mine'], queryFn: () => peopleApi.tickets('mine') })
  const [sel, setSel] = useState<string | null>(null)
  const one = useQuery({ queryKey: ['people', 'ticket', 'mine', sel], queryFn: () => peopleApi.ticket('mine', sel!), enabled: !!sel })
  const [open, setOpen] = useState(false)
  const [f, setF] = useState({ category: '', subject: '', description: '', priority: 'NORMAL' })
  const [file, setFile] = useState<File | null>(null)
  const refresh = () => { void qc.invalidateQueries({ queryKey: ['people'] }) }
  const create = useMutation({
    mutationFn: async () => { const t = await peopleApi.createTicket(f); if (file) await peopleApi.attachToTicket(t.id, file); return t },
    onSuccess: (t) => { toast.success(`Ticket ${t.ticket_number} raised`); setOpen(false); refresh() }, onError: toast.error })
  return (<>
    <PageHeader title="HR Support" subtitle="Raise a request with HR and follow the conversation." />
    <DataTable<Ticket> columns={ticketCols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="You have not raised any tickets" addLabel="Raise"
      onAdd={() => { setF({ category: '', subject: '', description: '', priority: 'NORMAL' }); setFile(null); setOpen(true) }} rowActions={(r) => <ViewButton name={r.ticket_number} onClick={() => setSel(r.id)} />} />
    <Modal open={open} onClose={() => setOpen(false)} title="Raise a ticket"
      footer={<ModalActions onCancel={() => setOpen(false)} submitLabel="Submit" loading={create.isPending} disabled={!f.category || !f.subject.trim() || !f.description.trim()} onSubmit={() => create.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Category" value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} options={opts(TICKET_CATEGORIES)} />
        <Select label="Priority" placeholder={null} value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })} options={opts(['LOW', 'NORMAL', 'HIGH'])} />
        <Input label="Subject" value={f.subject} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, subject: e.target.value })} />
        <Textarea label="Describe the issue" rows={5} value={f.description} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, description: e.target.value })} />
        <div className="sm:col-span-2"><FileUploader label="Attach a file (optional)" value={file} onChange={setFile} hint="PDF, PNG or JPG up to 5 MB" /></div>
      </div>
    </Modal>
    <Drawer open={!!sel} onClose={() => setSel(null)} title={one.data?.ticket_number ?? 'Ticket'} subtitle={one.data?.subject} width="w-[min(100vw,560px)]">
      {one.data && <Thread t={one.data} scope="mine" onChange={refresh} />}
    </Drawer>
  </>)
}

// ---------------------------------------------------------------- documents

function UploadDialog({ open, onClose, employee, onDone }: { open: boolean; onClose: () => void; employee?: string; onDone: () => void }) {
  const toast = useToast()
  const [f, setF] = useState({ docType: '', title: '' })
  const [file, setFile] = useState<File | null>(null)
  const [emp, setEmp] = useState(employee ?? '')
  const up = useMutation({ mutationFn: () => (employee !== undefined ? peopleApi.uploadForEmployee(emp, file!, f.docType, f.title) : peopleApi.uploadDocument(file!, f.docType, f.title)),
    onSuccess: () => { toast.success('Document uploaded'); setF({ docType: '', title: '' }); setFile(null); onDone(); onClose() }, onError: toast.error })
  return (
    <Modal open={open} onClose={onClose} title="Upload a document"
      footer={<ModalActions onCancel={onClose} submitLabel="Upload" loading={up.isPending} disabled={!file || !f.docType || !f.title.trim() || (employee !== undefined && !emp)} onSubmit={() => up.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        {employee !== undefined && <div className="sm:col-span-2"><EmployeeSelect value={emp} onChange={setEmp} /></div>}
        <Select label="Document type" value={f.docType} onChange={(e) => setF({ ...f, docType: e.target.value })} options={opts(DOC_TYPES)} />
        <Input label="Title" value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} />
        <div className="sm:col-span-2"><FileUploader label="Choose a file" value={file} onChange={setFile} hint="PDF, PNG or JPG up to 5 MB" /></div>
      </div>
    </Modal>
  )
}

export function MyDocumentsPage() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'docs', 'mine'], queryFn: () => peopleApi.documents('mine') })
  const [open, setOpen] = useState(false)
  const [del, setDel] = useState<EmployeeDocument | null>(null)
  const remove = useMutation({ mutationFn: (id: string) => peopleApi.deleteDocument(id), onSuccess: () => { toast.success('Document removed'); setDel(null); void qc.invalidateQueries({ queryKey: ['people'] }) }, onError: toast.error })
  const cols: ColumnDef<EmployeeDocument, any>[] = [
    { accessorKey: 'title', header: 'Document', meta: { filter: 'text' } }, { accessorKey: 'doc_type', header: 'Type', cell: (c) => label(c.getValue<string>()) },
    { accessorKey: 'created_at', header: 'Uploaded', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'is_verified', header: 'Verification', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'APPROVED' : 'PENDING'} /> },
    { id: 'view', header: '', enableSorting: false, cell: (c) => <PresignedFileViewer queryKey={['people', 'doc', c.row.original.id]} fetchUrl={() => peopleApi.documentUrl('mine', c.row.original.id)} title={c.row.original.title} label="View" /> },
  ]
  return (<>
    <PageHeader title="My Documents" subtitle="Keep your identity and employment documents with HR. Verified documents are locked." />
    <DataTable<EmployeeDocument> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No documents uploaded" addLabel="Upload" onAdd={() => setOpen(true)}
      rowActions={(r) => !r.is_verified ? <IconButton label={`Remove ${r.title}`} onClick={() => setDel(r)}><Trash2 className="size-4" /></IconButton> : null} />
    <UploadDialog open={open} onClose={() => setOpen(false)} onDone={() => { void qc.invalidateQueries({ queryKey: ['people'] }) }} />
    <ConfirmDialog open={!!del} onCancel={() => setDel(null)} loading={remove.isPending} confirmLabel="Remove" title="Remove this document?" message="Only unverified documents can be removed." onConfirm={() => del && remove.mutate(del.id)} />
  </>)
}

export function DocumentVaultPage() {
  const qc = useQueryClient(); const toast = useToast()
  const [verified, setVerified] = useState('')
  const q = useQuery({ queryKey: ['people', 'docs', 'admin', verified], queryFn: () => peopleApi.documents('admin', { verified: verified || undefined }) })
  const [open, setOpen] = useState(false)
  const verify = useMutation({ mutationFn: (v: { id: string; on: boolean }) => peopleApi.verifyDocument(v.id, v.on), onSuccess: (_, v) => { toast.success(v.on ? 'Document verified' : 'Verification removed'); void qc.invalidateQueries({ queryKey: ['people'] }) }, onError: toast.error })
  const cols: ColumnDef<EmployeeDocument, any>[] = [
    { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'title', header: 'Document' }, { accessorKey: 'doc_type', header: 'Type', cell: (c) => label(c.getValue<string>()), meta: { filter: 'select', options: opts(DOC_TYPES) } },
    { accessorKey: 'created_at', header: 'Uploaded', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'is_verified', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'APPROVED' : 'PENDING'} /> },
    { id: 'view', header: '', enableSorting: false, cell: (c) => <PresignedFileViewer queryKey={['people', 'doc', 'admin', c.row.original.id]} fetchUrl={() => peopleApi.documentUrl('admin', c.row.original.id)} title={c.row.original.title} label="View" /> },
    { id: 'verify', header: '', enableSorting: false, cell: (c) => <Button size="sm" variant={c.row.original.is_verified ? 'text' : 'outlined'} loading={verify.isPending && verify.variables?.id === c.row.original.id}
        onClick={() => verify.mutate({ id: c.row.original.id, on: !c.row.original.is_verified })}>{c.row.original.is_verified ? 'Unverify' : 'Verify'}</Button> },
  ]
  return (<>
    <PageHeader title="Document Vault" subtitle="Review employee documents and upload letters on their behalf." />
    <div className="mb-4 max-w-xs"><Select label="Verification" placeholder="All documents" value={verified} onChange={(e) => setVerified(e.target.value)} options={[{ value: 'false', label: 'Awaiting verification' }, { value: 'true', label: 'Verified' }]} /></div>
    <DataTable<EmployeeDocument> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No documents" addLabel="Upload" onAdd={() => setOpen(true)} />
    <UploadDialog open={open} onClose={() => setOpen(false)} employee="" onDone={() => { void qc.invalidateQueries({ queryKey: ['people'] }) }} />
  </>)
}
