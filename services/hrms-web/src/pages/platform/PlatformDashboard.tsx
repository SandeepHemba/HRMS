import { useQuery } from '@tanstack/react-query'
import { Building2, Clock, ShieldCheck, XCircle } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { StatCard } from '@/components/data/StatCard'
import { PageHeader } from '@/components/layout/PageHeader'
import { platformApi } from '@/lib/api/endpoints'

export function PlatformDashboard() {
  const nav = useNavigate()
  const q = useQuery({ queryKey: ['platform', 'companies', 'all'], queryFn: () => platformApi.companies(undefined, 100) })
  const n = (s: string) => q.data?.items.filter((c) => c.status === s).length ?? 0
  const go = () => nav('/platform/companies')
  return (
    <>
      <PageHeader title="Platform Dashboard" crumbs={[{ label: 'Platform' }]} />
      <div className="grid gap-x-4 gap-y-8 pt-6 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard label="Awaiting approval" value={n('PENDING_APPROVAL')} tone="warning" icon={<Clock className="size-7" />} loading={q.isLoading} onClick={go} />
        <StatCard label="Active companies" value={n('ACTIVE')} tone="success" icon={<ShieldCheck className="size-7" />} loading={q.isLoading} onClick={go} />
        <StatCard label="Rejected" value={n('REJECTED')} tone="danger" icon={<XCircle className="size-7" />} loading={q.isLoading} onClick={go} />
        <StatCard label="All companies" value={q.data?.items.length ?? 0} icon={<Building2 className="size-7" />} loading={q.isLoading} onClick={go} />
      </div>
    </>
  )
}
