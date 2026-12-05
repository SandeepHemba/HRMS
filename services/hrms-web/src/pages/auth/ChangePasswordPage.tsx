import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { z } from 'zod'
import { Button } from '@/components/ui/Button'
import { Form, FormField, applyServerErrors, useZodForm } from '@/components/data/Form'
import { useToast } from '@/components/ui/Toast'
import { authApi } from '@/lib/api/endpoints'
import { useAuth } from '@/lib/auth/AuthContext'
import { SIGNED_OUT_KEY, sessionStore } from '@/lib/auth/session'
import { AuthLayout } from './AuthLayout'

export const passwordRule = z.string().min(10, 'At least 10 characters').max(72)
  .regex(/[a-z]/, 'Add a lowercase letter').regex(/[A-Z]/, 'Add an uppercase letter').regex(/\d/, 'Add a digit')

const schema = z.object({
  current_password: z.string().min(1, 'Enter your current password'),
  new_password: passwordRule,
  confirm: z.string(),
}).refine((v) => v.new_password === v.confirm, { path: ['confirm'], message: 'Passwords do not match' })
  .refine((v) => v.new_password !== v.current_password, { path: ['new_password'], message: 'Must differ from the current password' })
type Values = z.infer<typeof schema>

export function ChangePasswordPage() {
  const { user } = useAuth()
  const nav = useNavigate()
  const toast = useToast()
  const qc = useQueryClient()
  const form = useZodForm<Values>(schema, { current_password: '', new_password: '', confirm: '' })
  const submit = async (v: Values) => {
    try {
      await authApi.changePassword(v.current_password, v.new_password)
      // The server revokes every session on a password change, so sign in again.
      // Drop cached and in-flight requests from the old session so none can redirect the next sign-in.
      await qc.cancelQueries()
      qc.clear()
      // Like an explicit sign-out: the route guard must not remember /change-password as the page to return to.
      sessionStorage.setItem(SIGNED_OUT_KEY, '1')
      sessionStore.clear()
      toast.success('Password changed. Please sign in with your new password.')
      nav('/login', { replace: true })
    } catch (e) { if (!applyServerErrors(form, e)) toast.error(e) }
  }
  return (
    <AuthLayout title="Change password" subtitle={user?.must_change_password ? 'You must set a new password before continuing.' : undefined}>
      <Form form={form} onSubmit={submit} className="space-y-4">
        <FormField<Values> name="current_password" label="Current password" kind="password" required autoComplete="current-password" />
        <FormField<Values> name="new_password" label="New password" kind="password" required autoComplete="new-password" hint="10+ characters with upper, lower case and a digit" />
        <FormField<Values> name="confirm" label="Confirm new password" kind="password" required autoComplete="new-password" />
        <Button type="submit" fullWidth loading={form.formState.isSubmitting}>Update password</Button>
      </Form>
    </AuthLayout>
  )
}
