import { useState } from 'react'
import { Link, Navigate, useLocation, useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { Button } from '@/components/ui/Button'
import { Form, FormField, applyServerErrors, useZodForm } from '@/components/data/Form'
import { useToast } from '@/components/ui/Toast'
import { isApiError } from '@/lib/api/errors'
import { useAuth } from '@/lib/auth/AuthContext'
import { ROLE_HOME } from '@/lib/auth/roles'
import { AuthLayout } from './AuthLayout'

const schema = z.object({
  company_code: z.string().trim().max(20).optional(),
  identifier: z.string().trim().min(1, 'Enter your email, mobile number or employee ID'),
  password: z.string().min(1, 'Enter your password'),
  totp_code: z.string().trim().optional(),
})
type Values = z.infer<typeof schema>

export function LoginPage() {
  const { user, login } = useAuth()
  const nav = useNavigate()
  const loc = useLocation()
  const toast = useToast()
  const [needTotp, setNeedTotp] = useState(false)
  const form = useZodForm<Values>(schema, { company_code: '', identifier: '', password: '', totp_code: '' })

  // where a link (from an e-mail, say) was heading before it asked for a sign-in
  const from = (loc.state as { from?: string } | null)?.from
  const target = from && from !== '/login' ? from : undefined
  if (user && !user.must_change_password) return <Navigate to={target ?? ROLE_HOME[user.role]} replace />

  const submit = async (v: Values) => {
    try {
      const s = await login({ company_code: v.company_code || undefined, identifier: v.identifier, password: v.password, totp_code: v.totp_code || undefined })
      if (s.password_change_required) return nav('/change-password', { replace: true })
      if (s.totp_setup_required) return nav('/totp-setup', { replace: true })
      nav(target ?? ROLE_HOME[s.user.role], { replace: true })
    } catch (e) {
      if (isApiError(e) && e.code === 'TOTP_REQUIRED') { setNeedTotp(true); return }
      if (!applyServerErrors(form, e)) toast.error(e)
    }
  }

  return (
    <AuthLayout title="Sign in" subtitle="Use your company code, then your email, mobile number or employee ID.">
      <Form form={form} onSubmit={submit} className="space-y-4">
        <FormField<Values> name="company_code" label="Company code" hint="Leave empty for platform administrators" autoComplete="organization" />
        <FormField<Values> name="identifier" label="Email, mobile or employee ID" required autoComplete="username" />
        <FormField<Values> name="password" label="Password" kind="password" required autoComplete="current-password" />
        {needTotp && <FormField<Values> name="totp_code" label="Authenticator code" hint="6-digit code from your authenticator app" autoComplete="one-time-code" maxLength={6} />}
        <Button type="submit" fullWidth loading={form.formState.isSubmitting}>{needTotp ? 'Verify and sign in' : 'Sign in'}</Button>
        <p className="text-center text-small"><Link to="/forgot-password" className="font-medium text-primary hover:underline">Forgot password?</Link></p>
      </Form>
      <p className="mt-6 text-center text-small text-ink-muted">New company? <Link to="/signup" className="font-medium text-primary hover:underline">Register</Link></p>
    </AuthLayout>
  )
}
