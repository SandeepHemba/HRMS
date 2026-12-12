import { useMutation } from '@tanstack/react-query'
import { QRCodeSVG } from 'qrcode.react'
import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { useToast } from '@/components/ui/Toast'
import { authApi } from '@/lib/api/endpoints'
import { useAuth } from '@/lib/auth/AuthContext'
import { ROLE_HOME } from '@/lib/auth/roles'
import { sessionStore } from '@/lib/auth/session'
import { AuthLayout } from './AuthLayout'

export function TotpSetupPage() {
  const { user, refreshUser } = useAuth()
  const nav = useNavigate()
  const toast = useToast()
  // set when the page was opened from the profile: return there rather than to the role home
  const back = (useLocation().state as { back?: string } | null)?.back
  const [code, setCode] = useState('')
  const setup = useMutation({ mutationFn: authApi.totpSetup, onError: toast.error })
  const enable = useMutation({
    mutationFn: () => authApi.totpEnable(code.trim()),
    onSuccess: async (r) => {
      sessionStore.setAccess(r.access_token)
      await refreshUser()
      toast.success('Two-factor authentication enabled')
      nav(back ?? (user ? ROLE_HOME[user.role] : '/'), { replace: true })
    },
    onError: toast.error,
  })
  return (
    <AuthLayout title="Set up two-factor authentication" subtitle="Scan the QR code with an authenticator app, then enter the 6-digit code.">
      {!setup.data ? (
        <Button fullWidth loading={setup.isPending} onClick={() => setup.mutate()}>Generate QR code</Button>
      ) : (
        <div className="space-y-4">
          <div className="mx-auto w-fit rounded border border-line p-3"><QRCodeSVG value={setup.data.otpauth_url} size={176} /></div>
          <p className="text-center text-small text-ink-muted">Can't scan? Enter this key manually:<br /><code className="select-all break-all font-mono text-ink">{setup.data.secret}</code></p>
          <Input label="6-digit code" value={code} onChange={(e) => setCode(e.target.value)} maxLength={6} inputMode="numeric" autoComplete="one-time-code" />
          <Button fullWidth loading={enable.isPending} disabled={code.trim().length !== 6} onClick={() => enable.mutate()}>Enable</Button>
        </div>
      )}
      {back && <Button className="mt-3" fullWidth variant="text" onClick={() => nav(back)}>Cancel</Button>}
    </AuthLayout>
  )
}
