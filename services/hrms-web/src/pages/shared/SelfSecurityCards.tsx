import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Input } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { authApi } from '@/lib/api/endpoints'
import { isApiError } from '@/lib/api/errors'
import { payrollApi } from '@/lib/api/payroll'
import { useAuth } from '@/lib/auth/AuthContext'

/** The signed-in employee's statutory and bank identifiers; the server masks them. */
export function StatutoryBankCard() {
  const q = useQuery({ queryKey: ['payroll', 'my-profile'], queryFn: payrollApi.myProfile })
  const p = q.data
  const rows: [string, string | null | undefined][] = [['PAN', p?.pan], ['UAN', p?.uan], ['ESIC number', p?.esic_no], ['Bank', p?.bank_name], ['Account number', p?.bank_account_last4], ['IFSC', p?.ifsc]]
  return (
    <Card className="lg:col-span-2" data-testid="statutory-card">
      <CardHeader title="Statutory & bank details" />
      <CardBody>
        {q.isError ? <p role="alert" className="text-small text-danger">These details could not be loaded.</p> : q.isLoading ? <p className="text-small text-ink-muted">Loading…</p> : (
          <>
            <dl className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {rows.map(([k, v]) => <div key={k}><dt className="text-small text-ink-muted">{k}</dt><dd className="break-all text-body font-medium tabular-nums">{v || '—'}</dd></div>)}
            </dl>
            <p className="mt-3 text-caption text-ink-muted">Identifiers are partly hidden. Ask your HR admin to correct anything here.</p>
          </>)}
      </CardBody>
    </Card>
  )
}

const MANDATORY = ['COMPANY_ADMIN', 'PLATFORM_ADMIN']

/** Turn the signed-in user's own two-factor authentication on or off. */
export function TwoFactorCard() {
  const { user, refreshUser } = useAuth()
  const nav = useNavigate()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [error, setError] = useState('')
  const close = () => { setOpen(false); setPassword(''); setCode(''); setError('') }
  const disable = useMutation({
    mutationFn: () => authApi.totpDisable(password, code.trim()),
    onSuccess: async () => { close(); await refreshUser(); toast.success('Two-factor authentication turned off') },
    onError: (e) => setError(isApiError(e) ? (e.status === 403 ? e.message : e.userMessage) : 'Could not turn it off'),
  })
  if (!user) return null
  const on = user.totp_enabled
  const mandatory = MANDATORY.includes(user.role)
  return (
    <Card data-testid="totp-card">
      <CardHeader title="Two-factor authentication" action={<Badge tone={on ? 'success' : 'neutral'}>{on ? 'On' : 'Off'}</Badge>} />
      <CardBody>
        <p className="mb-3 text-small text-ink-muted">{on ? 'Signing in asks for a code from your authenticator app.' : 'Add a code from an authenticator app to your sign-in.'}</p>
        {!on ? <Button onClick={() => nav('/totp-setup', { state: { back: '/employee/profile' } })}>Enable 2FA</Button>
          : mandatory ? <p className="text-small">It is mandatory for your role.</p>
            : <Button variant="outlined" onClick={() => setOpen(true)}>Disable 2FA</Button>}
      </CardBody>
      <Modal open={open} onClose={close} title="Turn off two-factor authentication" size="sm"
        footer={<ModalActions onCancel={close} submitLabel="Disable" loading={disable.isPending} disabled={!password || code.trim().length !== 6} onSubmit={() => disable.mutate()} />}>
        <div className="space-y-4">
          <Input label="Current password" type="password" autoComplete="current-password" value={password} onChange={(e) => { setPassword(e.target.value); setError('') }} data-autofocus />
          <Input label="6-digit code" inputMode="numeric" maxLength={6} autoComplete="one-time-code" value={code} onChange={(e) => { setCode(e.target.value); setError('') }} />
          {error && <p role="alert" className="text-small text-danger">{error}</p>}
        </div>
      </Modal>
    </Card>
  )
}
