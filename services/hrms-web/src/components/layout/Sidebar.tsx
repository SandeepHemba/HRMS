import { ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { NavLink } from 'react-router-dom'
import { cn } from '@/lib/cn'
import type { NavItem } from '@/routes/nav'

function Leaf({ item, collapsed, depth, onNavigate }: { item: NavItem; collapsed: boolean; depth: number; onNavigate: () => void }) {
  const Icon = item.icon
  return (
    <NavLink to={item.to!} end={item.to!.split('/').length <= 2} onClick={onNavigate} title={collapsed ? item.label : undefined}
      className={({ isActive }) => cn(
        'flex h-10 items-center gap-4 rounded-lg px-3 text-body transition-colors',
        depth > 0 && !collapsed && 'pl-4',
        isActive ? 'bg-primary-100 font-medium text-primary-700' : 'text-ink hover:bg-black/5',
        collapsed && 'justify-center px-0',
      )}>
      <Icon className="size-5 shrink-0 text-ink-icon [.bg-primary-100_&]:text-primary-700" aria-hidden />
      {!collapsed && <span className="truncate">{item.label}</span>}
    </NavLink>
  )
}

function Group({ item, collapsed, onNavigate }: { item: NavItem; collapsed: boolean; onNavigate: () => void }) {
  const [open, setOpen] = useState<boolean>(true)
  const Icon = item.icon
  if (collapsed) return <>{item.children!.map((c) => <Leaf key={c.to} item={c} collapsed depth={0} onNavigate={onNavigate} />)}</>
  return (
    <div>
      <button type="button" aria-expanded={open} onClick={() => setOpen((o) => !o)} className="flex h-10 w-full items-center gap-4 rounded-lg px-3 text-body hover:bg-black/5">
        <ChevronRight className={cn('size-5 shrink-0 text-ink-icon transition-transform', open && 'rotate-90')} aria-hidden />
        <Icon className="-ml-1 size-5 shrink-0 text-ink-icon" aria-hidden />
        <span className="truncate">{item.label}</span>
      </button>
      {open && <div className="ml-4 space-y-0.5 border-l border-line-soft pl-1">{item.children!.map((c) => <Leaf key={c.to} item={c} collapsed={false} depth={1} onNavigate={onNavigate} />)}</div>}
    </div>
  )
}

export function Sidebar({ items, collapsed, mobileOpen, onClose }: { items: NavItem[]; collapsed: boolean; mobileOpen: boolean; onClose: () => void }) {
  return (
    <>
      {mobileOpen && <div className="fixed inset-0 top-topbar z-30 bg-black/40 lg:hidden" onClick={onClose} aria-hidden />}
      <nav aria-label="Main navigation"
        className={cn(
          'fixed bottom-0 left-0 top-topbar z-40 overflow-y-auto bg-surface px-2 py-2 shadow-e2 transition-[width,transform] duration-200 ease-mui lg:z-20',
          collapsed ? 'lg:w-sidebar-collapsed' : 'lg:w-sidebar',
          'w-sidebar', mobileOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0',
        )}>
        <div className="space-y-0.5">
          {items.map((it) => it.children
            ? <Group key={it.label} item={it} collapsed={collapsed} onNavigate={onClose} />
            : <Leaf key={it.to} item={it} collapsed={collapsed} depth={0} onNavigate={onClose} />)}
        </div>
      </nav>
    </>
  )
}
