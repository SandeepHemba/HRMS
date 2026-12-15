import { readFileSync } from 'node:fs'
import { expect, test, type Download } from '@playwright/test'
import { ADMIN, EMPLOYEE } from './env'
import { loginAs } from './helpers'

/** A download that is a real, whole PDF: right header, trailer, and not an empty shell. */
async function readPdf(dl: Download): Promise<Buffer> {
  const path = await dl.path()
  const b = readFileSync(path)
  expect(b.subarray(0, 5).toString(), 'PDF header').toBe('%PDF-')
  expect(b.subarray(-32).toString(), 'PDF trailer').toContain('%%EOF')
  expect(b.length, 'PDF is not empty').toBeGreaterThan(1500)
  return b
}

test.describe('PDF exports and downloads', () => {
  test('a table exported as PDF is valid, dated DD-MM-YYYY with a 12-hour time, and numbered', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/employees')
    await expect(page.getByRole('table')).toBeVisible()
    await page.getByRole('button', { name: 'Export' }).click()
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('menuitem', { name: 'PDF' }).click()])
    expect(dl.suggestedFilename()).toMatch(/^Employees-\d{2}-\d{2}-\d{4}\.pdf$/)
    const text = (await readPdf(dl)).toString('latin1')
    // jsPDF writes plain text strings, so the page furniture can be read straight from the file
    expect(text).toMatch(/Generated \d{2}-\d{2}-\d{4} \d{2}:\d{2} (AM|PM)/)
    expect(text).toMatch(/Page 1 of \d+/)
    expect(text).not.toContain('₹')
  })

  test('the employee payslip PDF downloads as a whole file', async ({ page }) => {
    await loginAs(page, EMPLOYEE, /\/employee/)
    await page.goto('/employee/payslips')
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'PDF' }).first().click()])
    expect(dl.suggestedFilename()).toMatch(/payslip.*\.pdf$/i)
    await readPdf(dl)
  })
})
