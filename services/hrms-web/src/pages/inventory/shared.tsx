import { useQuery } from '@tanstack/react-query'
import { inventoryApi } from '@/lib/api/inventory'
import { orgApi } from '@/lib/api/endpoints'
import type { Designation } from '@/lib/api/types'

export const titleOpts = (a: string[]) => a.map((v) => ({ value: v, label: v.replace(/_/g, ' ').toLowerCase().replace(/^\w/, (c) => c.toUpperCase()) }))
export const STATE_NOTE = 'GST state code, e.g. 29 for Karnataka'

/** Master lists used by pickers across the inventory screens. */
export function useMasters() {
  const items = useQuery({ queryKey: ['inv', 'items'], queryFn: inventoryApi.items })
  const stores = useQuery({ queryKey: ['inv', 'stores'], queryFn: inventoryApi.stores })
  const groups = useQuery({ queryKey: ['inv', 'groups'], queryFn: inventoryApi.groups })
  const slabs = useQuery({ queryKey: ['inv', 'slabs'], queryFn: inventoryApi.slabs })
  const parties = useQuery({ queryKey: ['inv', 'parties'], queryFn: () => inventoryApi.parties() })
  return {
    items: items.data?.items ?? [], stores: stores.data?.items ?? [], groups: groups.data?.items ?? [], slabs: slabs.data?.items ?? [], parties: parties.data?.items ?? [],
    loading: items.isLoading || stores.isLoading,
  }
}

export function useDesignations() {
  return useQuery({ queryKey: ['org', 'designations'], queryFn: () => orgApi.list<Designation>('designations') })
}

export const pct = (bps: number) => `${(bps / 100).toFixed(bps % 100 === 0 ? 0 : 2)}%`
