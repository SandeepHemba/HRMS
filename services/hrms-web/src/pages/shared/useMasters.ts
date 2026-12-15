import { useQuery } from '@tanstack/react-query'
import { employeeApi, orgApi } from '@/lib/api/endpoints'
import type { Department, Designation, Location, Project, Shift } from '@/lib/api/types'

/** Shared lookups for dropdowns; cached across pages. */
export function useMasters() {
  const dep = useQuery({ queryKey: ['org', 'departments'], queryFn: () => orgApi.list<Department>('departments') })
  const des = useQuery({ queryKey: ['org', 'designations'], queryFn: () => orgApi.list<Designation>('designations') })
  const loc = useQuery({ queryKey: ['org', 'locations'], queryFn: () => orgApi.list<Location>('locations') })
  const shf = useQuery({ queryKey: ['org', 'shifts'], queryFn: () => orgApi.list<Shift>('shifts') })
  const act = <T extends { active: boolean }>(d?: { items: T[] }) => (d?.items ?? []).filter((x) => x.active)
  return { departments: act(dep.data), designations: act(des.data), locations: act(loc.data), shifts: act(shf.data), loading: dep.isLoading || des.isLoading || loc.isLoading || shf.isLoading }
}

/** Projects an employee can still be assigned to (everything but COMPLETED), for dropdowns. */
export function useProjects(all = false) {
  const q = useQuery({ queryKey: ['org', 'projects'], queryFn: () => orgApi.list<Project>('projects') })
  const items = (q.data?.items ?? []).filter((p) => all || p.status !== 'COMPLETED')
  return { projects: items, loading: q.isLoading }
}

export function useSupervisors() {
  return useQuery({
    queryKey: ['employees', 'supervisors'],
    queryFn: async () => (await employeeApi.list({ status: 'ACTIVE', page_size: 100 })).items.filter((e) => e.role === 'SUPERVISOR' || e.role === 'COMPANY_ADMIN'),
  })
}
