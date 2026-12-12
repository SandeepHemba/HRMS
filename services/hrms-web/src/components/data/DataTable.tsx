import {
  flexRender, getCoreRowModel, getFilteredRowModel, getPaginationRowModel, getSortedRowModel, useReactTable,
  type ColumnDef, type ColumnFiltersState, type RowSelectionState, type SortingState,
} from '@tanstack/react-table'
import { ArrowDown, ArrowUp, ChevronLeft, ChevronRight, ChevronsUpDown, Download, FileSpreadsheet, FileText, Filter, Search } from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { cn } from '@/lib/cn'
import { exportExcel, exportPdf } from '@/lib/export'
import { fmtValue } from '@/lib/format'
import { Button } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { DropdownMenu } from '@/components/ui/DropdownMenu'
import { EmptyState } from '@/components/ui/EmptyState'
import { Skeleton } from '@/components/ui/Skeleton'
import type { Option } from '@/components/ui/Select'

declare module '@tanstack/react-table' {
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  interface ColumnMeta<TData, TValue> {
    /** Column filter control shown in the filter row. */
    filter?: 'text' | 'select'
    options?: Option[]
    /** Plain value used for Excel/PDF when the cell renders JSX. */
    exportValue?: (row: TData) => string | number | boolean | null | undefined
    className?: string
  }
}

export interface DataTableProps<T> {
  columns: ColumnDef<T, any>[]
  data: T[]
  loading?: boolean
  getRowId?: (row: T) => string
  /** Left-most column with per-row buttons (edit, deactivate, …), like the reference grids. */
  rowActions?: (row: T) => ReactNode
  /** Shows the compact grid "ADD" button in the actions header cell. */
  onAdd?: () => void
  addLabel?: string
  toolbar?: ReactNode
  searchPlaceholder?: string
  /** Enables Excel/PDF export; the value is the file/sheet title. */
  exportName?: string
  selectable?: boolean
  onSelectionChange?: (rows: T[]) => void
  onRowClick?: (row: T) => void
  pageSizes?: number[]
  emptyTitle?: string
  emptyDescription?: ReactNode
  initialSort?: SortingState
  className?: string
}

export function DataTable<T>({
  columns, data, loading, getRowId, rowActions, onAdd, addLabel = 'Add', toolbar, searchPlaceholder = 'Search…', exportName,
  selectable, onSelectionChange, onRowClick, pageSizes = [10, 25, 50, 100], emptyTitle = 'No records found', emptyDescription,
  initialSort, className,
}: DataTableProps<T>) {
  const [sorting, setSorting] = useState<SortingState>(initialSort ?? [])
  const [globalFilter, setGlobalFilter] = useState('')
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])
  const [showFilters, setShowFilters] = useState(false)
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({})
  const [pagination, setPagination] = useState({ pageIndex: 0, pageSize: pageSizes.includes(25) ? 25 : pageSizes[0]! })

  const cols = useMemo<ColumnDef<T, any>[]>(() => {
    const mapped = columns.map((c) => (c.meta?.filter === 'select' && !c.filterFn ? { ...c, filterFn: 'equalsString' as const } : c))
    if (!selectable) return mapped
    const sel: ColumnDef<T, any> = {
      id: '__select', enableSorting: false, size: 44,
      header: ({ table }) => (
        <Checkbox label={<span className="sr-only">Select all rows</span>} checked={table.getIsAllPageRowsSelected()}
          onChange={table.getToggleAllPageRowsSelectedHandler()} />),
      cell: ({ row }) => <Checkbox label={<span className="sr-only">Select row</span>} checked={row.getIsSelected()} onChange={row.getToggleSelectedHandler()} onClick={(e) => e.stopPropagation()} />,
    }
    return [sel, ...mapped]
  }, [columns, selectable])

  const table = useReactTable({
    data, columns: cols, getRowId: getRowId ? (r) => getRowId(r) : undefined,
    // columns without their own cell still show dates and times in the display format, and search finds them that way
    defaultColumn: { cell: (c) => fmtValue(c.getValue() as ReactNode) },
    globalFilterFn: (row, columnId, filter) => String(fmtValue(row.getValue(columnId)) ?? '').toLowerCase().includes(String(filter).toLowerCase()),
    state: { sorting, globalFilter, columnFilters, pagination, rowSelection },
    onSortingChange: setSorting, onGlobalFilterChange: setGlobalFilter, onColumnFiltersChange: setColumnFilters,
    onPaginationChange: setPagination, onRowSelectionChange: setRowSelection,
    getCoreRowModel: getCoreRowModel(), getSortedRowModel: getSortedRowModel(), getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(), autoResetPageIndex: true, enableRowSelection: selectable,
  })

  useEffect(() => {
    if (onSelectionChange) onSelectionChange(table.getSelectedRowModel().rows.map((r) => r.original))
  }, [rowSelection]) // eslint-disable-line react-hooks/exhaustive-deps

  const filtered = table.getFilteredRowModel().rows.length
  const { pageIndex, pageSize } = table.getState().pagination
  const from = filtered === 0 ? 0 : pageIndex * pageSize + 1
  const to = Math.min(filtered, (pageIndex + 1) * pageSize)
  const dataCols = table.getAllLeafColumns().filter((c) => c.id !== '__select')
  const hasFilters = dataCols.some((c) => c.columnDef.meta?.filter)
  const span = table.getVisibleLeafColumns().length + (rowActions || onAdd ? 1 : 0)

  const buildSheet = () => {
    const visible = dataCols.filter((c) => typeof c.columnDef.header === 'string')
    return {
      title: exportName ?? 'export',
      headers: visible.map((c) => c.columnDef.header as string),
      rows: table.getPrePaginationRowModel().rows.map((r) => visible.map((c) => fmtValue(c.columnDef.meta?.exportValue?.(r.original) ?? (r.getValue(c.id) as string | number | null)))),
    }
  }

  const headBorder = 'border-r border-black/15 last:border-r-0'

  return (
    <div className={cn('overflow-hidden rounded-lg border border-black/15 bg-surface', className)}>
      <div className="flex flex-wrap items-center gap-2 border-b border-grid bg-surface px-3 py-2">
        <div className="relative w-full min-w-0 sm:w-auto sm:min-w-[200px] sm:flex-1 sm:max-w-xs">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-ink-icon" aria-hidden />
          <input value={globalFilter} onChange={(e) => setGlobalFilter(e.target.value)} placeholder={searchPlaceholder} aria-label="Search table"
            className="h-9 w-full rounded-full border border-line bg-white pl-8 pr-3 text-small outline-none focus:border-primary focus:ring-1 focus:ring-primary" />
        </div>
        <div className="flex w-full flex-wrap items-center gap-2 sm:ml-auto sm:w-auto sm:justify-end">
          {toolbar}
          {hasFilters && <Button variant={showFilters ? 'contained' : 'text'} size="sm" icon={<Filter className="size-4" />} onClick={() => setShowFilters((s) => !s)}>Filters</Button>}
          {exportName && (
            <DropdownMenu trigger={({ toggle }) => <Button variant="text" size="sm" icon={<Download className="size-4" />} onClick={toggle} disabled={!filtered}>Export</Button>}
              items={[
                { label: 'Excel (.xlsx)', icon: <FileSpreadsheet className="size-4 text-success" />, onSelect: () => void exportExcel(buildSheet()) },
                { label: 'PDF', icon: <FileText className="size-4 text-danger" />, onSelect: () => void exportPdf(buildSheet()) },
              ]} />
          )}
        </div>
      </div>

      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-small">
          <thead>
            {table.getHeaderGroups().map((hg) => (
              <tr key={hg.id} className="h-row-head bg-primary/[0.537] text-left font-semibold">
                {(rowActions || onAdd) && (
                  <th className={cn('w-px min-w-24 whitespace-nowrap px-2.5', headBorder)} scope="col">
                    {onAdd ? <Button variant="grid" onClick={onAdd}>{addLabel}</Button> : <span className="sr-only">Actions</span>}
                  </th>
                )}
                {hg.headers.map((h) => {
                  const canSort = h.column.getCanSort()
                  const dir = h.column.getIsSorted()
                  return (
                    <th key={h.id} scope="col" style={{ width: h.column.columnDef.size && h.column.columnDef.size !== 150 ? h.column.columnDef.size : undefined }}
                      aria-sort={dir === 'asc' ? 'ascending' : dir === 'desc' ? 'descending' : undefined}
                      className={cn('whitespace-nowrap px-2.5 py-0 font-semibold', headBorder, h.column.columnDef.meta?.className)}>
                      {h.isPlaceholder ? null : canSort ? (
                        <button type="button" onClick={h.column.getToggleSortingHandler()} className="flex w-full items-center gap-1 whitespace-nowrap text-left font-semibold">
                          {flexRender(h.column.columnDef.header, h.getContext())}
                          {dir === 'asc' ? <ArrowUp className="size-3.5" /> : dir === 'desc' ? <ArrowDown className="size-3.5" /> : <ChevronsUpDown className="size-3.5 opacity-50" />}
                        </button>
                      ) : flexRender(h.column.columnDef.header, h.getContext())}
                    </th>
                  )
                })}
              </tr>
            ))}
            {showFilters && (
              <tr className="bg-primary-50">
                {(rowActions || onAdd) && <td className="border-b border-grid" />}
                {table.getVisibleLeafColumns().map((c) => (
                  <td key={c.id} className="border-b border-grid px-2 py-1.5">
                    {c.columnDef.meta?.filter === 'select' ? (
                      <select aria-label={`Filter ${c.id}`} value={(c.getFilterValue() as string) ?? ''} onChange={(e) => c.setFilterValue(e.target.value || undefined)}
                        className="h-8 w-full rounded border border-line bg-white px-1 text-small">
                        <option value="">All</option>
                        {c.columnDef.meta.options?.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
                      </select>
                    ) : c.columnDef.meta?.filter === 'text' ? (
                      <input aria-label={`Filter ${c.id}`} value={(c.getFilterValue() as string) ?? ''} onChange={(e) => c.setFilterValue(e.target.value || undefined)}
                        placeholder="Filter…" className="h-8 w-full rounded border border-line bg-white px-2 text-small" />
                    ) : null}
                  </td>
                ))}
              </tr>
            )}
          </thead>
          <tbody>
            {loading
              ? Array.from({ length: 6 }, (_, i) => (
                <tr key={i} className="h-row border-b border-grid">
                  {Array.from({ length: span }, (_, j) => <td key={j} className="px-2.5"><Skeleton className="h-3.5" /></td>)}
                </tr>))
              : table.getRowModel().rows.map((row) => (
                <tr key={row.id} onClick={onRowClick ? () => onRowClick(row.original) : undefined} data-selected={row.getIsSelected() || undefined}
                  className={cn('h-row border-b border-grid hover:bg-primary-50 data-[selected]:bg-primary-100', onRowClick && 'cursor-pointer')}>
                  {(rowActions) && <td className="border-r border-black/15 px-2 text-center" onClick={(e) => e.stopPropagation()}><div className="flex items-center justify-center gap-1">{rowActions(row.original)}</div></td>}
                  {onAdd && !rowActions && <td className="border-r border-black/15" />}
                  {row.getVisibleCells().map((cell) => (
                    <td key={cell.id} className={cn('border-r border-black/15 px-2.5 last:border-r-0', cell.column.columnDef.meta?.className)}>
                      {/* natural width, wrapping only past 22rem: a narrow screen scrolls the table sideways instead of squashing columns */}
                      <div className="w-max max-w-[22rem]">{flexRender(cell.column.columnDef.cell, cell.getContext())}</div>
                    </td>
                  ))}
                </tr>))}
          </tbody>
        </table>
        {!loading && filtered === 0 && <EmptyState title={emptyTitle} description={emptyDescription ?? (globalFilter || columnFilters.length ? 'Try clearing the search or filters.' : undefined)} />}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-grid px-3 py-1.5 text-small">
        <span aria-live="polite">{from} to {to} of {filtered}. Page {filtered ? pageIndex + 1 : 0} of {table.getPageCount()}</span>
        <div className="flex items-center gap-2">
          <label className="flex items-center gap-1.5 text-ink-muted">Page size:
            <select value={pageSize} onChange={(e) => table.setPageSize(Number(e.target.value))} className="h-7 rounded border border-line bg-white px-1 text-ink">
              {pageSizes.map((n) => <option key={n} value={n}>{n}</option>)}
            </select>
          </label>
          <button type="button" aria-label="Previous page" disabled={!table.getCanPreviousPage()} onClick={() => table.previousPage()} className="rounded p-1 hover:bg-black/5 disabled:opacity-30"><ChevronLeft className="size-5" /></button>
          <button type="button" aria-label="Next page" disabled={!table.getCanNextPage()} onClick={() => table.nextPage()} className="rounded p-1 hover:bg-black/5 disabled:opacity-30"><ChevronRight className="size-5" /></button>
        </div>
      </div>
    </div>
  )
}
