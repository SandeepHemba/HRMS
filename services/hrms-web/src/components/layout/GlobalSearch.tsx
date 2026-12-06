import { useQuery } from '@tanstack/react-query'
import { CalendarDays, CornerDownLeft, FileText, Megaphone, LifeBuoy, Search, User, X } from 'lucide-react'
import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { reportsApi, type SearchHit } from '@/lib/api/reports'
import { Overlay } from '@/components/ui/Overlay'
import { flatten, type NavItem } from '@/routes/nav'

const ICONS: Record<SearchHit['type'], ReactNode> = {
  EMPLOYEE: <User className="size-5" />, TICKET: <LifeBuoy className="size-5" />, ANNOUNCEMENT: <Megaphone className="size-5" />, MODULE: <CalendarDays className="size-5" />,
}
const GROUPS: { type: SearchHit['type'] | 'PAGE'; label: string }[] = [
  { type: 'PAGE', label: 'Pages' }, { type: 'EMPLOYEE', label: 'Employees' }, { type: 'TICKET', label: 'HR tickets' }, { type: 'ANNOUNCEMENT', label: 'Announcements' }, { type: 'MODULE', label: 'Quick links' },
]

function useDebounced<T>(v: T, ms: number): T {
  const [d, setD] = useState(v)
  useEffect(() => { const t = setTimeout(() => setD(v), ms); return () => clearTimeout(t) }, [v, ms])
  return d
}

const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

/** Topbar search: a pill on wide screens, an icon on narrow ones, and a Ctrl/Cmd + K command palette on both. */
export function GlobalSearch({ items }: { items: NavItem[] }) {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setOpen((o) => !o) } }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [])
  return (
    <>
      <button type="button" onClick={() => setOpen(true)} aria-label="Search" aria-keyshortcuts="Control+K Meta+K"
        className="hidden h-9 w-48 items-center gap-2 rounded-full bg-white px-3 text-left text-small text-ink-muted shadow-e1 md:flex">
        <Search className="size-5 text-ink-icon" aria-hidden /><span className="flex-1">Search…</span><kbd className="rounded border border-line px-1 text-[11px]">{isMac ? '⌘' : 'Ctrl'} K</kbd>
      </button>
      <button type="button" onClick={() => setOpen(true)} aria-label="Search" className="grid size-9 place-items-center rounded-full hover:bg-white/15 min-[400px]:size-10 md:hidden"><Search className="size-6" /></button>
      {open && <Palette items={items} onClose={() => setOpen(false)} />}
    </>
  )
}

function Palette({ items, onClose }: { items: NavItem[]; onClose: () => void }) {
  const nav = useNavigate()
  const id = useId()
  const [q, setQ] = useState('')
  const [cur, setCur] = useState(0)
  const dq = useDebounced(q.trim(), 250)
  const list = useRef<HTMLUListElement>(null)
  const remote = useQuery({ queryKey: ['search', dq], queryFn: ({ signal }) => reportsApi.search(dq, signal), enabled: dq.length >= 2, staleTime: 15_000 })
  const pages = useMemo<SearchHit[]>(() => {
    const t = q.trim().toLowerCase()
    return t ? flatten(items).filter((i) => i.to && i.label.toLowerCase().includes(t)).slice(0, 5).map((i) => ({ type: 'MODULE', title: i.label, route: i.to! })) : []
  }, [q, items])
  const rows = useMemo(() => {
    const seen = new Set<string>()
    const out: { group: string; hit: SearchHit }[] = []
    const add = (group: string, h: SearchHit) => { const k = `${group}|${h.route}|${h.title}`; if (!seen.has(k)) { seen.add(k); out.push({ group, hit: h }) } }
    pages.forEach((h) => add('PAGE', h))
    if (dq.length >= 2) (remote.data?.results ?? []).forEach((h) => { if (!pages.some((p) => p.route === h.route && h.type === 'MODULE')) add(h.type, h) })
    return out.sort((a, b) => GROUPS.findIndex((g) => g.type === a.group) - GROUPS.findIndex((g) => g.type === b.group))
  }, [pages, remote.data, dq])
  useEffect(() => setCur(0), [rows.length, dq])
  useEffect(() => { list.current?.querySelector('[aria-selected=true]')?.scrollIntoView({ block: 'nearest' }) }, [cur])
  const go = (h: SearchHit) => { onClose(); nav(h.route) }
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setCur((c) => Math.min(c + 1, rows.length - 1)) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setCur((c) => Math.max(c - 1, 0)) }
    else if (e.key === 'Enter' && rows[cur]) { e.preventDefault(); go(rows[cur]!.hit) }
  }
  let last = ''
  return (
    <Overlay open onClose={onClose} align="center" labelledBy={`${id}-t`}>
      <div className="flex max-h-[80vh] w-[min(94vw,560px)] animate-pop-in flex-col rounded bg-surface shadow-e16">
        <h2 id={`${id}-t`} className="sr-only">Search</h2>
        <div className="flex items-center gap-2 border-b border-line-soft px-4">
          <Search className="size-5 shrink-0 text-ink-icon" aria-hidden />
          <input data-autofocus value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} placeholder="Search people, tickets, announcements, pages…" maxLength={64}
            role="combobox" aria-expanded aria-controls={`${id}-l`} aria-activedescendant={rows[cur] ? `${id}-${cur}` : undefined} aria-label="Search"
            className="h-12 min-w-0 flex-1 bg-transparent text-body outline-none placeholder:text-ink-muted" />
          <button type="button" aria-label="Close search" onClick={onClose} className="rounded-full p-1.5 text-ink-icon hover:bg-black/5"><X className="size-5" /></button>
        </div>
        <ul id={`${id}-l`} ref={list} role="listbox" aria-label="Results" className="min-h-0 flex-1 overflow-y-auto py-1">
          {rows.map(({ group, hit }, i) => {
            const head = group !== last ? GROUPS.find((g) => g.type === group)?.label : null
            last = group
            return (
              <li key={`${group}-${hit.route}-${hit.id ?? hit.title}`} role="presentation">
                {head && <p className="px-4 pb-1 pt-3 text-caption font-medium uppercase tracking-wide text-ink-muted">{head}</p>}
                <div id={`${id}-${i}`} role="option" aria-selected={i === cur} onMouseEnter={() => setCur(i)} onClick={() => go(hit)}
                  className={`flex cursor-pointer items-center gap-3 px-4 py-2 ${i === cur ? 'bg-primary/10' : ''}`}>
                  <span className="shrink-0 text-ink-icon">{group === 'PAGE' ? <FileText className="size-5" /> : ICONS[hit.type]}</span>
                  <span className="min-w-0 flex-1"><span className="block truncate text-small">{hit.title}</span>{hit.subtitle && <span className="block truncate text-caption text-ink-muted">{hit.subtitle}</span>}</span>
                  {i === cur && <CornerDownLeft className="size-4 shrink-0 text-ink-muted" aria-hidden />}
                </div>
              </li>)
          })}
          {rows.length === 0 && <li role="presentation" className="px-4 py-8 text-center text-small text-ink-muted">
            {q.trim().length < 2 ? 'Type at least 2 characters to search.' : remote.isFetching || q.trim() !== dq ? 'Searching…' : remote.isError ? 'Search is unavailable right now.' : `No results for “${q.trim()}”.`}</li>}
        </ul>
        <p className="border-t border-line-soft px-4 py-2 text-caption text-ink-muted">↑ ↓ to move · Enter to open · Esc to close</p>
      </div>
    </Overlay>
  )
}
