import { useQuery } from '@tanstack/react-query'
import { useAuth } from '@/lib/auth/AuthContext'
import { employeeApi } from '@/lib/api/endpoints'
import { PageLoader } from '@/components/ui/Skeleton'
import { EmployeeListPage } from '../admin/EmployeeListPage'

/** The supervisor's directory is the same table, scoped by the backend to their reports. */
export function TeamPage() {
  const { user } = useAuth()
  const me = useQuery({ queryKey: ['employees', 'me'], queryFn: employeeApi.me, enabled: !!user })
  if (me.isLoading) return <PageLoader />
  return <EmployeeListPage base="/supervisor/team" canCreate={false} />
}
