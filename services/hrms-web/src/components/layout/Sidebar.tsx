import { ChevronRight } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { NavLink } from 'react-router-dom'
import { cn } from '@/lib/cn'
import type { NavItem } from '@/routes/nav'

function Leaf({ item, collapsed, depth, onNavigate }: { item: NavItem; collapsed: boolean; depth: number; onNavigate: () => void }) {
  const Icon = item.icon
  return (
    <NavLink to={item.to!} end={item.to!.split('/').length <= 2} onClick={onNavigate} title={item.label}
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

const FOCUSABLE = 'a[href],button:not([disabled]),[tabindex]:not([tabindex="-1"])'

export function Sidebar({ items, collapsed: desktopCollapsed, desktop, mobileOpen, hidden, onClose }: { items: NavItem[]; collapsed: boolean; desktop: boolean; mobileOpen: boolean; hidden: boolean; onClose: (restoreFocus?: boolean) => void }) {
  const ref = useRef<HTMLElement>(null)
  // The icon-only rail is a desktop (>= lg) feature. Below lg this is a slide-over drawer, which is always
  // expanded so every item shows its icon and label, whatever the desktop collapse toggle was left at.
  const collapsed = desktop && desktopCollapsed
  // When the drawer opens, move focus inside and keep Tab/Shift+Tab cycling within it.
  useEffect(() => {
    if (!mobileOpen) return
    const nav = ref.current
    // The drawer is still visibility:hidden in the commit that opens it, so retry until focus lands.
    let tries = 0
    const timer = window.setInterval(() => {
      nav?.querySelector<HTMLElement>(FOCUSABLE)?.focus()
      if ((nav && nav.contains(document.activeElement)) || ++tries > 20) window.clearInterval(timer)
    }, 30)
    const trap = (e: KeyboardEvent) => {
      if (e.key !== 'Tab' || !nav) return
      const f = Array.from(nav.querySelectorAll<HTMLElement>(FOCUSABLE))
      if (!f.length) return
      const first = f[0], last = f[f.length - 1], active = document.activeElement
      if (!nav.contains(active)) { e.preventDefault(); first.focus() }
      else if (e.shiftKey && active === first) { e.preventDefault(); last.focus() }
      else if (!e.shiftKey && active === last) { e.preventDefault(); first.focus() }
    }
    document.addEventListener('keydown', trap)
    return () => { window.clearInterval(timer); document.removeEventListener('keydown', trap) }
  }, [mobileOpen])
  // Closed off-canvas drawer: inert + aria-hidden, and visibility flips after the slide-out ends.
  const hide = hidden ? { inert: '', 'aria-hidden': true } as Record<string, unknown> : {}
  return (
    <>
      {mobileOpen && <div className="fixed inset-0 top-topbar z-30 bg-black/40 lg:hidden" onClick={() => onClose()} aria-hidden />}
      <nav ref={ref} id="app-nav" aria-label="Main navigation" {...hide}
        className={cn(
          'fixed bottom-[calc(56px+env(safe-area-inset-bottom))] left-0 top-topbar z-40 overflow-y-auto md:bottom-0 bg-surface px-2 py-2 shadow-e2 transition-[width,transform,visibility] duration-200 ease-mui lg:z-20',
          'w-72 max-w-[85vw] lg:max-w-none',
          collapsed ? 'lg:w-sidebar-collapsed' : 'lg:w-sidebar', mobileOpen ? 'translate-x-0' : 'invisible -translate-x-full lg:visible lg:translate-x-0',
        )}>
        <div className="space-y-0.5">
          {items.map((it) => it.children
            ? <Group key={it.label} item={it} collapsed={collapsed} onNavigate={() => onClose(false)} />
            : <Leaf key={it.to} item={it} collapsed={collapsed} depth={0} onNavigate={() => onClose(false)} />)}
        </div>
      </nav>
    </>
  )
}
