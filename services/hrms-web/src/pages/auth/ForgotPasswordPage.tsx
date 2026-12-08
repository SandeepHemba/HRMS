import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { Button } from '@/components/ui/Button'
import { Form, FormField, applyServerErrors, useZodForm } from '@/components/data/Form'
import { useToast } from '@/components/ui/Toast'
import { authApi } from '@/lib/api/endpoints'
import { AuthLayout } from './AuthLayout'
import { passwordRule } from './ChangePasswordPage'

const requestSchema = z.object({
  company_code: z.string().trim().max(20).optional(),
  identifier: z.string().trim().min(1, 'Enter your email or employee ID'),
})
type RequestValues = z.infer<typeof requestSchema>

const resetSchema = z.object({
  otp: z.string().trim().regex(/^\d{6}$/, 'Enter the 6-digit code'),
  new_password: passwordRule,
  confirm: z.string(),
}).refine((v) => v.new_password === v.confirm, { path: ['confirm'], message: 'Passwords do not match' })
type ResetValues = z.infer<typeof resetSchema>

/** Two steps: ask for a code, then enter it with a new password. */
export function ForgotPasswordPage() {
  const nav = useNavigate()
  const toast = useToast()
  const [who, setWho] = useState<RequestValues | null>(null)
  const [devOtp, setDevOtp] = useState<string | null>(null)
  const askForm = useZodForm<RequestValues>(requestSchema, { company_code: '', identifier: '' })
  const resetForm = useZodForm<ResetValues>(resetSchema, { otp: '', new_password: '', confirm: '' })

  const ask = async (v: RequestValues) => {
    try {
      const r = await authApi.forgotPassword({ company_code: v.company_code || undefined, identifier: v.identifier })
      setWho(v)
      setDevOtp(r.dev_otp ?? null)
      toast.success(r.message)
    } catch (e) { if (!applyServerErrors(askForm, e)) toast.error(e) }
  }

  const reset = async (v: ResetValues) => {
    if (!who) return
    try {
      await authApi.resetPassword({ company_code: who.company_code || undefined, identifier: who.identifier, otp: v.otp, new_password: v.new_password })
      toast.success('Password updated. Please sign in with your new password.')
      nav('/login', { replace: true })
    } catch (e) { if (!applyServerErrors(resetForm, e)) toast.error(e) }
  }

  if (!who) {
    return (
      <AuthLayout title="Forgot password" subtitle="Enter your company code and email or employee ID. We will send a 6-digit code to your registered email.">
        <Form form={askForm} onSubmit={ask} className="space-y-4">
          <FormField<RequestValues> name="company_code" label="Company code" hint="Leave empty for platform administrators" autoComplete="organization" />
          <FormField<RequestValues> name="identifier" label="Email or employee ID" required autoComplete="username" />
          <Button type="submit" fullWidth loading={askForm.formState.isSubmitting}>Send reset code</Button>
        </Form>
        <p className="mt-6 text-center text-small"><Link to="/login" className="font-medium text-primary hover:underline">Back to sign in</Link></p>
      </AuthLayout>
    )
  }
  return (
    <AuthLayout title="Reset password" subtitle="If an active account matches, a reset code has been sent. It is valid for 10 minutes.">
      {devOtp && <p data-testid="dev-otp" className="mb-4 rounded border border-warning bg-warning-soft p-2 text-small">Development mode code: <strong>{devOtp}</strong></p>}
      <Form form={resetForm} onSubmit={reset} className="space-y-4">
        <FormField<ResetValues> name="otp" label="6-digit code" required autoComplete="one-time-code" maxLength={6} />
        <FormField<ResetValues> name="new_password" label="New password" kind="password" required autoComplete="new-password" hint="10+ characters with upper, lower case and a digit" />
        <FormField<ResetValues> name="confirm" label="Confirm new password" kind="password" required autoComplete="new-password" />
        <Button type="submit" fullWidth loading={resetForm.formState.isSubmitting}>Reset password</Button>
      </Form>
      <p className="mt-6 flex flex-wrap justify-between gap-2 text-small">
        <button type="button" className="font-medium text-primary hover:underline" onClick={() => { setWho(null); setDevOtp(null); resetForm.reset() }}>Send a new code</button>
        <Link to="/login" className="font-medium text-primary hover:underline">Back to sign in</Link>
      </p>
    </AuthLayout>
  )
}
