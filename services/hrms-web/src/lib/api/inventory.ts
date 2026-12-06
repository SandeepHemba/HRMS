import { sessionStore } from '@/lib/auth/session'
import { ApiError } from './errors'
import { http } from './client'

export interface Group { id: string; code: string; name: string; gst_slab_id: string | null; hsn_code: string | null; is_active: boolean }
export interface Item {
  id: string; group_id: string | null; code: string; name: string; item_type: string; uom: string; hsn_code: string | null; gst_slab_id: string | null
  size_applicable: boolean; sizes: string[]; unit_cost_paise: number; reorder_level: number; is_active: boolean
}
export interface Store { id: string; code: string; name: string; location_id: string | null; is_active: boolean }
export interface Slab { id: string; name: string; hsn_code: string | null; rate_bps: number; is_active: boolean }
export interface Party { id: string; party_type: 'SUPPLIER' | 'EMPLOYEE'; employee_id: string | null; name: string; gstin: string | null; state_code: string; contact_phone: string | null; contact_email: string | null; address: string | null; is_active: boolean }
export interface Balance { store_id: string; store: string; item_id: string; item_code: string; item: string; size: string; qty: number; item_total: number; reorder_level: number; low: boolean }
export interface LedgerRow { id: string; txn_date: string; store: string; item_code: string; item: string; size: string; txn_type: string; qty: number; unit_cost_paise: number; supplier: string | null; invoice_no: string | null; note: string | null }
export interface Entitlement { id: string; designation: string; designation_id: string; item_id: string; item_code: string; item: string; qty: number; cycle_days: number }
export interface Allocation {
  id: string; employee_id: string; emp_code: string; employee_name: string; item_id: string; item_code: string; item: string; size: string; qty: number; returned_qty: number
  issue_date: string; next_replacement_date: string | null; status: string; note: string | null; confirmed_at: string | null; item_sizes?: string[]
}
export interface VoucherLine { item_id: string; item_code: string; item: string; size: string; qty: number; rate_paise: number; taxable_amount_paise: number; hsn_code: string | null; gst_rate_bps: number; cgst_paise: number; sgst_paise: number; igst_paise: number; total_amount_paise: number }
export interface Voucher {
  id: string; voucher_type: string; voucher_no: number; voucher_number: string; voucher_date: string; party_id: string | null; party: string | null; store_id: string | null; invoice_number: string | null
  tax_type: string; place_of_supply: string | null; taxable_amount_paise: number; cgst_paise: number; sgst_paise: number; igst_paise: number; total_amount_paise: number; payment_mode: string | null; notes: string | null; lines?: VoucherLine[]
}
export interface VoucherInput { voucher_type: string; voucher_date?: string; party_id: string; store_id?: string; invoice_number?: string; place_of_supply?: string; lines?: { item_id: string; size: string; qty: number; rate_paise: number }[]; amount_paise?: number; payment_mode?: string; notes?: string }
export interface ReplacementRequest {
  id: string; employee_id: string; emp_code: string; employee_name: string; allocation_id: string; item_id: string; item_code: string; item: string; qty: number; requested_size: string; reason: string
  employee_note: string | null; is_chargeable: boolean; charge_amount_paise: number; status: string; reviewed_at: string | null; review_notes: string | null; created_at: string
}
export interface Recovery { id: string; employee_id: string; emp_code: string; employee_name: string; source_type: string; source_id: string; amount_paise: number; recovered_paise: number; status: string; note: string | null; created_at: string }
export interface Statement { title: string; tables: { name: string; header: string[]; rows: string[][] }[] }
export interface SizeRow { size_key: string; size: string }

const A = '/admin/inventory'
const E = '/inventory'
type L<T> = { items: T[] }

export const inventoryApi = {
  groups: () => http.get<L<Group>>(`${A}/groups`),
  saveGroup: (id: string | null, b: unknown) => (id ? http.put<Group>(`${A}/groups/${id}`, b) : http.post<Group>(`${A}/groups`, b)),
  items: () => http.get<L<Item>>(`${A}/items`),
  saveItem: (id: string | null, b: unknown) => (id ? http.put<Item>(`${A}/items/${id}`, b) : http.post<Item>(`${A}/items`, b)),
  stores: () => http.get<L<Store>>(`${A}/stores`),
  saveStore: (id: string | null, b: unknown) => (id ? http.put<Store>(`${A}/stores/${id}`, b) : http.post<Store>(`${A}/stores`, b)),
  slabs: () => http.get<L<Slab>>(`${A}/gst-slabs`),
  saveSlab: (id: string | null, b: unknown) => (id ? http.put<Slab>(`${A}/gst-slabs/${id}`, b) : http.post<Slab>(`${A}/gst-slabs`, b)),
  parties: (party_type?: string) => http.get<L<Party>>(`${A}/parties`, { party_type }),
  saveParty: (id: string | null, b: unknown) => (id ? http.put<Party>(`${A}/parties/${id}`, b) : http.post<Party>(`${A}/parties`, b)),
  balances: (q: { store_id?: string; item_id?: string }) => http.get<L<Balance>>(`${A}/stock`, q),
  ledger: (q: { store_id?: string; item_id?: string; from?: string; to?: string }) => http.get<L<LedgerRow>>(`${A}/stock/ledger`, q),
  receive: (b: unknown) => http.post<{ ok: boolean }>(`${A}/stock/receipts`, b),
  adjust: (b: unknown) => http.post<{ ok: boolean }>(`${A}/stock/adjustments`, b),
  entitlements: () => http.get<L<Entitlement>>(`${A}/entitlements`),
  addEntitlement: (b: unknown) => http.post<Entitlement>(`${A}/entitlements`, b),
  delEntitlement: (id: string) => http.del<void>(`${A}/entitlements/${id}`),
  allocations: (q: { employee_id?: string; status?: string }) => http.get<L<Allocation>>(`${A}/allocations`, q),
  issue: (b: unknown) => http.post<Allocation>(`${A}/allocations`, b),
  returnItem: (id: string, b: unknown) => http.post<Allocation>(`${A}/allocations/${id}/return`, b),
  damageLoss: (id: string, b: { kind: 'DAMAGED' | 'LOST'; qty?: number; chargeable?: boolean; amount_paise?: number; note?: string }) => http.post<Allocation>(`${A}/allocations/${id}/damage-loss`, b),
  exchange: (id: string, b: { qty?: number; new_size: string; return_condition: 'RESTOCK' | 'SCRAP'; chargeable?: boolean; amount_paise?: number; note?: string }) => http.post<Allocation>(`${A}/allocations/${id}/exchange`, b),
  writeOff: (b: { store_id: string; item_id: string; size?: string; qty: number; reason: string }) => http.post<unknown>(`${A}/stock/write-offs`, b),
  sizes: (emp: string) => http.get<L<SizeRow>>(`${A}/employees/${emp}/sizes`),
  saveSizes: (emp: string, sizes: SizeRow[]) => http.put<{ ok: boolean }>(`${A}/employees/${emp}/sizes`, { sizes }),
  vouchers: (q: { voucher_type?: string; party_id?: string; from_date?: string; to_date?: string }) => http.get<L<Voucher>>(`${A}/vouchers`, q),
  voucher: (id: string) => http.get<Voucher>(`${A}/vouchers/${id}`),
  postVoucher: (b: VoucherInput) => http.post<Voucher>(`${A}/vouchers`, b),
  statement: (kind: string, q: Record<string, string | undefined>) => http.get<Statement>(`${A}/statements/${kind}`, q),
  requests: (status?: string) => http.get<L<ReplacementRequest>>(`${A}/replacement-requests`, { status }),
  decide: (id: string, a: 'approve' | 'reject', b: unknown) => http.post<ReplacementRequest>(`${A}/replacement-requests/${id}/${a}`, b),
  recoveries: (status?: string) => http.get<L<Recovery>>(`${A}/recoveries`, { status }),
  waive: (id: string, reason: string) => http.post<{ ok: boolean }>(`${A}/recoveries/${id}/waive`, { reason }),
  // employee self-service
  myAllocations: () => http.get<L<Allocation>>(`${E}/my-allocations`),
  mySizes: () => http.get<L<SizeRow>>(`${E}/my-sizes`),
  saveMySizes: (sizes: SizeRow[]) => http.put<{ ok: boolean }>(`${E}/my-sizes`, { sizes }),
  confirm: (id: string) => http.post<Allocation>(`${E}/my-allocations/${id}/confirm`, {}),
  myRequests: () => http.get<L<ReplacementRequest>>(`${E}/my-replacement-requests`),
  request: (b: unknown) => http.post<ReplacementRequest>(`${E}/my-replacement-requests`, b),
  myRecoveries: () => http.get<L<Recovery>>(`${E}/my-recoveries`),
}

/** Authenticated statement download (CSV or XLSX); a plain link would not carry the bearer token. */
export async function downloadStatement(kind: string, q: Record<string, string | undefined>, format: 'csv' | 'xlsx') {
  const base = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`
  const p = new URLSearchParams({ format }); Object.entries(q).forEach(([k, v]) => { if (v) p.set(k, v) })
  const res = await fetch(`${base}${A}/statements/${kind}?${p}`, { headers: { Authorization: `Bearer ${sessionStore.access}` } })
  if (!res.ok) throw ApiError.from(res.status, await res.json().catch(() => undefined))
  const blob = await res.blob()
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob); a.download = `${kind}.${format}`; a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}
