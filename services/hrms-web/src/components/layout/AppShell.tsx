import { useEffect, useState } from 'react'
import { Outlet, useLocation } from 'react-router-dom'
import { useAuth } from '@/lib/auth/AuthContext'
import { cn } from '@/lib/cn'
import { navFor } from '@/routes/nav'
import { Sidebar } from './Sidebar'
import { Topbar } from './Topbar'

/** Chrome shared by every signed-in page: top bar, role-based sidebar, content area and footer. */
export function AppShell() {
  const { user } = useAuth()
  const [collapsed, setCollapsed] = useState(false)
  const [mobile, setMobile] = useState(false)
  const { pathname } = useLocation()
  useEffect(() => setMobile(false), [pathname])
  useEffect(() => {
    if (!mobile) return
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') setMobile(false) }
    document.addEventListener('keydown', k)
    return () => document.removeEventListener('keydown', k)
  }, [mobile])
  if (!user) return null
  const items = navFor(user.role)
  const toggle = () => (window.matchMedia('(min-width: 1024px)').matches ? setCollapsed((c) => !c) : setMobile((m) => !m))
  return (
    <div className="min-h-screen bg-page">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[2000] focus:rounded focus:bg-white focus:px-3 focus:py-2">Skip to content</a>
      <Topbar onMenu={toggle} items={items} />
      <Sidebar items={items} collapsed={collapsed} mobileOpen={mobile} onClose={() => setMobile(false)} />
      <div className={cn('flex min-h-screen flex-col pt-topbar transition-[padding] duration-200 ease-mui', collapsed ? 'lg:pl-sidebar-collapsed' : 'lg:pl-sidebar')}>
        <main id="main" className="flex-1 p-3 sm:p-4"><Outlet /></main>
        <footer className="py-3 text-center text-small text-ink-muted">© {new Date().getFullYear()} company. All rights reserved.</footer>
      </div>
    </div>
  )
}
