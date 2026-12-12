import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Check, X } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Drawer } from '@/components/ui/Drawer'
import { IconButton } from '@/components/ui/Button'
import { Select } from '@/components/ui/Select'
import { StatusBadge } from '@/components/ui/Badge'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { PresignedFileViewer } from '@/components/data/PresignedFileViewer'
import { PageHeader } from '@/components/layout/PageHeader'
import { platformApi } from '@/lib/api/endpoints'
import type { CompanyView } from '@/lib/api/types'
import { fmtDateTime } from '@/lib/format'

export function CompaniesPage() {
  const qc = useQueryClient()
  const toast = useToast()
  const [status, setStatus] = useState('PENDING_APPROVAL')
  const [sel, setSel] = useState<CompanyView | null>(null)
  const [reject, setReject] = useState<CompanyView | null>(null)
  const [approve, setApprove] = useState<CompanyView | null>(null)
  const q = useQuery({ queryKey: ['platform', 'companies', status], queryFn: () => platformApi.companies(status || undefined, 100) })
  // a link from the registration e-mail names the company: open it, whatever its status is by now
  const { id: linked } = useParams()
  const nav = useNavigate()
  const all = useQuery({ queryKey: ['platform', 'companies', ''], queryFn: () => platformApi.companies(undefined, 100), enabled: !!linked })
  useEffect(() => {
    const c = all.data?.items.find((x) => x.id === linked)
    if (c) { setSel(c); nav('/platform/companies', { replace: true }) }
  }, [all.data, linked, nav])
  const done = (m: string) => () => { toast.success(m); setReject(null); setApprove(null); setSel(null); void qc.invalidateQueries({ queryKey: ['platform'] }) }
  const approveM = useMutation({ mutationFn: (c: CompanyView) => platformApi.approve(c.id), onSuccess: done('Company approved'), onError: toast.error })
  const rejectM = useMutation({ mutationFn: ({ c, r }: { c: CompanyView; r: string }) => platformApi.reject(c.id, r), onSuccess: done('Company rejected'), onError: toast.error })

  const columns = useMemo<ColumnDef<CompanyView>[]>(() => [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } },
    { accessorKey: 'legal_name', header: 'Legal name' },
    { accessorKey: 'gstin', header: 'GSTIN' },
    { accessorKey: 'state_name', header: 'State' },
    { accessorKey: 'contact_email', header: 'Email' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'submitted_at', header: 'Submitted', cell: (c) => fmtDateTime(c.getValue<string>()), meta: { exportValue: (r) => r.submitted_at ?? '' } },
  ], [])

  return (
    <>
      <PageHeader title="Company Approvals" crumbs={[{ label: 'Platform' }]} />
      <DataTable<CompanyView> columns={columns} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="companies" onRowClick={setSel}
        toolbar={<Select label="Status" value={status} onChange={(e) => setStatus(e.target.value)} placeholder="All" wrapperClassName="w-full sm:w-48"
          options={['PENDING_APPROVAL', 'ACTIVE', 'REJECTED', 'SUSPENDED'].map((v) => ({ value: v, label: v.replace('_', ' ').toLowerCase() }))} />}
        rowActions={(r) => r.status === 'PENDING_APPROVAL' ? (
          <>
            <IconButton label="Approve" onClick={() => setApprove(r)}><Check className="size-4 text-success" /></IconButton>
            <IconButton label="Reject" onClick={() => setReject(r)}><X className="size-4 text-danger" /></IconButton>
          </>) : null} />
      <Drawer open={!!sel} onClose={() => setSel(null)} title={sel?.legal_name ?? ''} subtitle={sel?.code}>
        {sel && (
          <div className="space-y-4 text-body">
            <dl className="grid grid-cols-2 gap-3 text-small">
              {([['Trade name', sel.trade_name], ['GSTIN', sel.gstin], ['PAN', sel.pan_masked], ['State', sel.state_name], ['City', sel.city], ['Pincode', sel.pincode],
                ['Email', sel.contact_email], ['Mobile', sel.contact_mobile], ['Address', sel.registered_address], ['Rejection reason', sel.rejection_reason]] as const)
                .filter(([, v]) => v).map(([k, v]) => <div key={k}><dt className="text-ink-muted">{k}</dt><dd className="break-words font-medium">{v}</dd></div>)}
            </dl>
            {sel.has_gst_certificate && <PresignedFileViewer queryKey={['platform', 'cert', sel.id]} fetchUrl={() => platformApi.certificate(sel.id)} title="GST certificate" label="View GST certificate" />}
          </div>)}
      </Drawer>
      <ConfirmDialog open={!!approve} title="Approve company?" message={`${approve?.legal_name} will be activated and its admin can sign in.`} confirmLabel="Approve"
        loading={approveM.isPending} onCancel={() => setApprove(null)} onConfirm={() => approveM.mutate(approve!)} />
      <ConfirmDialog open={!!reject} title="Reject company?" confirmLabel="Reject" reasonLabel="Reason (shown to the applicant)" reasonMin={5}
        loading={rejectM.isPending} onCancel={() => setReject(null)} onConfirm={(r) => rejectM.mutate({ c: reject!, r })} />
    </>
  )
}
