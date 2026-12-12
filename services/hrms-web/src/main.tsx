import { MutationCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import React from 'react'
import ReactDOM from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { ToastProvider } from '@/components/ui/Toast'
import { AuthProvider } from '@/lib/auth/AuthContext'
import { isApiError } from '@/lib/api/errors'
import { App } from './App'
import './styles/index.css'

// Every successful change marks all cached data stale: a change on one screen (a leave decision, a balance
// adjustment, a payroll run) shows on the others without a reload. Only what is on screen is refetched.
const qc: QueryClient = new QueryClient({
  mutationCache: new MutationCache({ onSuccess: () => { void qc.invalidateQueries() } }),
  defaultOptions: {
    queries: { staleTime: 30_000, refetchOnWindowFocus: true, retry: (n, e) => !(isApiError(e) && e.status >= 400 && e.status < 500) && n < 2 },
  },
})

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <QueryClientProvider client={qc}>
      <BrowserRouter>
        <ToastProvider>
          <AuthProvider><App /></AuthProvider>
        </ToastProvider>
      </BrowserRouter>
    </QueryClientProvider>
  </React.StrictMode>,
)
