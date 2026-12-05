import { Check } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { z } from 'zod'
import { Button } from '@/components/ui/Button'
import { FileUploader } from '@/components/data/FileUploader'
import { Form, FormField, applyServerErrors, useZodForm } from '@/components/data/Form'
import { useToast } from '@/components/ui/Toast'
import { onboardingApi } from '@/lib/api/endpoints'
import type { Step1Result, Step2Result } from '@/lib/api/types'
import { cn } from '@/lib/cn'
import { passwordRule } from './ChangePasswordPage'
import { AuthLayout } from './AuthLayout'

const GSTIN_RE = /^\d{2}[A-Z]{5}\d{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/
const STATE_NAMES: Record<string, string> = {
  '01': 'Jammu & Kashmir', '02': 'Himachal Pradesh', '03': 'Punjab', '04': 'Chandigarh', '05': 'Uttarakhand', '06': 'Haryana', '07': 'Delhi', '08': 'Rajasthan',
  '09': 'Uttar Pradesh', '10': 'Bihar', '11': 'Sikkim', '12': 'Arunachal Pradesh', '13': 'Nagaland', '14': 'Manipur', '15': 'Mizoram', '16': 'Tripura', '17': 'Meghalaya',
  '18': 'Assam', '19': 'West Bengal', '20': 'Jharkhand', '21': 'Odisha', '22': 'Chhattisgarh', '23': 'Madhya Pradesh', '24': 'Gujarat', '27': 'Maharashtra',
  '29': 'Karnataka', '30': 'Goa', '32': 'Kerala', '33': 'Tamil Nadu', '34': 'Puducherry', '36': 'Telangana', '37': 'Andhra Pradesh',
}

const companySchema = z.object({
  legal_name: z.string().trim().min(2, 'At least 2 characters').max(200),
  trade_name: z.string().trim().min(2, 'At least 2 characters').max(200),
  gstin: z.string().trim().toUpperCase().regex(GSTIN_RE, 'Enter a valid 15-character GSTIN'),
  registered_address: z.string().trim().min(5, 'Enter the registered address'),
  city: z.string().trim().optional(),
  pincode: z.string().trim().regex(/^(\d{6})?$/, '6 digits').optional(),
  contact_email: z.email('Enter a valid email'),
  contact_mobile: z.string().trim().regex(/^[+\d][\d\s-]{9,14}$/, 'Enter a valid mobile number'),
})
type CompanyValues = z.infer<typeof companySchema>

const adminSchema = z.object({
  full_name: z.string().trim().min(2, 'Enter the full name').max(150),
  email: z.email('Enter a valid email'),
  mobile: z.string().trim().regex(/^[+\d][\d\s-]{9,14}$/, 'Enter a valid mobile number'),
  password: passwordRule,
  confirm: z.string(),
}).refine((v) => v.password === v.confirm, { path: ['confirm'], message: 'Passwords do not match' })
type AdminValues = z.infer<typeof adminSchema>

const STEPS = ['Company', 'Primary admin']

function Stepper({ step }: { step: number }) {
  return (
    <ol className="mb-6 flex items-center" aria-label="Progress">
      {STEPS.map((s, i) => (
        <li key={s} className="flex flex-1 items-center last:flex-none" aria-current={i === step ? 'step' : undefined}>
          <span className={cn('grid size-6 place-items-center rounded-full text-caption font-medium text-white', i <= step ? 'bg-primary' : 'bg-ink-faint')}>
            {i < step ? <Check className="size-4" /> : i + 1}
          </span>
          <span className={cn('ml-2 text-small', i === step ? 'font-medium text-ink' : 'text-ink-muted')}>{s}</span>
          {i < STEPS.length - 1 && <span className={cn('mx-3 h-px flex-1', i < step ? 'bg-primary' : 'bg-line')} />}
        </li>))}
    </ol>
  )
}

function CompanyStep({ onDone }: { onDone: (r: Step1Result) => void }) {
  const toast = useToast()
  const [file, setFile] = useState<File | null>(null)
  const [fileErr, setFileErr] = useState<string>()
  const form = useZodForm<CompanyValues>(companySchema, { legal_name: '', trade_name: '', gstin: '', registered_address: '', city: '', pincode: '', contact_email: '', contact_mobile: '' })
  const gstin = (form.watch('gstin') ?? '').toUpperCase()
  const valid = GSTIN_RE.test(gstin)
  const submit = async (v: CompanyValues) => {
    if (!file) { setFileErr('Upload the GST registration certificate'); return }
    const fd = new FormData()
    Object.entries({ ...v, gstin: v.gstin.toUpperCase() }).forEach(([k, val]) => { if (val) fd.append(k, String(val)) })
    fd.append('gst_certificate', file)
    try { onDone(await onboardingApi.step1(fd)) } catch (e) { if (!applyServerErrors(form, e)) toast.error(e) }
  }
  return (
    <Form form={form} onSubmit={submit}>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField<CompanyValues> name="legal_name" label="Legal name" required />
        <FormField<CompanyValues> name="trade_name" label="Trade name" required />
        <FormField<CompanyValues> name="gstin" label="GSTIN" required maxLength={15} full />
        {valid && (
          <dl className="grid grid-cols-2 gap-3 rounded border border-line bg-primary-50 p-3 text-small sm:col-span-2" aria-live="polite">
            <div><dt className="text-ink-muted">PAN (derived)</dt><dd className="font-mono font-medium">{gstin.slice(2, 12)}</dd></div>
            <div><dt className="text-ink-muted">State (derived)</dt><dd className="font-medium">{gstin.slice(0, 2)} · {STATE_NAMES[gstin.slice(0, 2)] ?? 'Unknown'}</dd></div>
          </dl>)}
        <FormField<CompanyValues> name="registered_address" label="Registered address" kind="textarea" required full rows={2} />
        <FormField<CompanyValues> name="city" label="City" />
        <FormField<CompanyValues> name="pincode" label="Pincode" maxLength={6} />
        <FormField<CompanyValues> name="contact_email" label="Company email" kind="email" required />
        <FormField<CompanyValues> name="contact_mobile" label="Company mobile" kind="tel" required />
        <div className="sm:col-span-2">
          <FileUploader label="GST registration certificate" value={file} onChange={(f) => { setFile(f); setFileErr(undefined) }} error={fileErr} hint="PDF, JPG or PNG up to 5 MB" />
        </div>
      </div>
      <div className="mt-6 flex justify-end"><Button type="submit" loading={form.formState.isSubmitting}>Next</Button></div>
    </Form>
  )
}

function AdminStep({ s1, onDone }: { s1: Step1Result; onDone: (r: Step2Result) => void }) {
  const toast = useToast()
  const form = useZodForm<AdminValues>(adminSchema, { full_name: '', email: '', mobile: '', password: '', confirm: '' })
  const submit = async (v: AdminValues) => {
    try { onDone(await onboardingApi.step2({ onboarding_token: s1.onboarding_token, full_name: v.full_name, email: v.email, mobile: v.mobile, password: v.password })) }
    catch (e) { if (!applyServerErrors(form, e)) toast.error(e) }
  }
  return (
    <Form form={form} onSubmit={submit}>
      <dl className="mb-4 grid grid-cols-3 gap-3 rounded border border-line bg-primary-50 p-3 text-small">
        <div><dt className="text-ink-muted">Company code</dt><dd className="font-mono font-medium">{s1.company_code}</dd></div>
        <div><dt className="text-ink-muted">PAN</dt><dd className="font-mono font-medium">{s1.gst.pan}</dd></div>
        <div><dt className="text-ink-muted">State</dt><dd className="font-medium">{s1.gst.state_name}</dd></div>
      </dl>
      <div className="grid gap-4 sm:grid-cols-2">
        <FormField<AdminValues> name="full_name" label="Full name" required full />
        <FormField<AdminValues> name="email" label="Email" kind="email" required />
        <FormField<AdminValues> name="mobile" label="Mobile" kind="tel" required />
        <FormField<AdminValues> name="password" label="Password" kind="password" required autoComplete="new-password" hint="10+ characters, upper, lower, digit" />
        <FormField<AdminValues> name="confirm" label="Confirm password" kind="password" required autoComplete="new-password" />
      </div>
      <div className="mt-6 flex justify-end"><Button type="submit" loading={form.formState.isSubmitting}>Submit for approval</Button></div>
    </Form>
  )
}

export function SignupWizard() {
  const [s1, setS1] = useState<Step1Result | null>(null)
  const [done, setDone] = useState<Step2Result | null>(null)
  if (done) {
    return (
      <AuthLayout title="Registration submitted">
        <p className="text-body">Your company <b className="font-mono">{done.company_code}</b> is awaiting platform approval. {done.message}</p>
        <p className="mt-2 text-small text-ink-muted">Keep the company code: you need it to sign in once approved.</p>
        <Link to="/login" className="mt-6 block"><Button fullWidth>Back to sign in</Button></Link>
      </AuthLayout>)
  }
  return (
    <AuthLayout title="Register your company" subtitle="Two quick steps." wide>
      <Stepper step={s1 ? 1 : 0} />
      {s1 ? <AdminStep s1={s1} onDone={setDone} /> : <CompanyStep onDone={setS1} />}
      <p className="mt-6 text-center text-small text-ink-muted">Already registered? <Link to="/login" className="font-medium text-primary hover:underline">Sign in</Link></p>
    </AuthLayout>
  )
}
