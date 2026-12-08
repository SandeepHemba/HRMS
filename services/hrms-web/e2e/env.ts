/** Seeded BETATE449 dev tenant. Override with E2E_* variables when pointing at another stack. */
export const API = process.env.E2E_API ?? 'http://127.0.0.1:8080/api/v1'
export const COMPANY = process.env.E2E_COMPANY ?? 'BETATE449'
export const ADMIN = { id: process.env.E2E_ADMIN ?? 'bela@betatex.example', pw: process.env.E2E_ADMIN_PW ?? 'Beta-Admin-2026' }
export const SUPERVISOR = { id: process.env.E2E_SUP ?? 'OPR2100001', pw: process.env.E2E_SUP_PW ?? 'Beta-User-2026' }
export const EMPLOYEE = { id: process.env.E2E_EMP ?? 'OPR2400001', pw: process.env.E2E_EMP_PW ?? 'Beta-User-2026' }
export const PROBE = { email: 'e2e.probe@betatex.example', first: 'E2E', last: 'Probe', pw: `Probe-${Date.now().toString(36)}-Aa1!` }
