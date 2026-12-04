import { expect, test, type Page } from '@playwright/test'

async function fitsViewport(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width)
}

for (const width of [390, 768, 1440]) {
  test(`Persian layout fits ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    for (const [path, heading] of [
      ['/', 'کامپیوترت را قطعه‌به‌قطعه بساز'],
      ['/builder', 'اسمبل کامپیوتر'],
      ['/signin', 'ورود با شمارهٔ موبایل'],
      ['/profile', 'بیلدهای من'],
    ]) {
      await page.goto(path)
      await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible()
      await expect(page.locator('html')).toHaveAttribute('dir', 'rtl')
      await fitsViewport(page)
    }
  })
}

test('guest draft becomes a private build and reopens after sign-in', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  await page.getByRole('link', { name: 'شروع اسمبل' }).click()
  await page.getByLabel('مدل مادربرد').selectOption('asrock-b650m-pro-rs')
  await page.getByLabel('مدل پردازنده').selectOption('custom')
  await page.getByLabel('نام پردازندهٔ دستی').fill('Core i5-2400')
  await page.getByLabel('سوکت پردازندهٔ دستی').fill('LGA1155')
  await page.getByLabel('قیمت پردازنده').fill('۰')
  await expect(page.getByText('ناسازگار', { exact: true })).toBeVisible()
  await fitsViewport(page)
  await page.getByRole('button', { name: 'ذخیرهٔ بیلد' }).click()
  await expect(page).toHaveURL(/\/signin/)
  const phone = '0912' + String(Math.floor(Math.random() * 10_000_000)).padStart(7, '0')
  await page.getByLabel('شمارهٔ موبایل').fill(phone)
  await page.getByRole('button', { name: 'دریافت کد' }).click()
  const staging = page.getByTestId('staging-code')
  await expect(staging).toBeVisible()
  await page.getByLabel('کد تأیید').fill((await staging.textContent())!.trim())
  await page.getByRole('button', { name: 'تأیید و ورود' }).click()
  await expect(page.getByLabel('نام بیلد')).toBeVisible()
  await expect(page.getByLabel('قیمت پردازنده')).toHaveValue('0')
  await page.getByLabel('نام بیلد').fill('بیلد مرورگر')
  await page.getByRole('button', { name: 'ذخیرهٔ بیلد' }).click()
  await expect(page.getByText('بیلد ذخیره شد.')).toBeVisible()
  await page.getByRole('link', { name: 'بیلدهای من' }).click()
  await page.getByRole('link', { name: 'بیلد مرورگر' }).click()
  await expect(page.getByLabel('نام پردازندهٔ دستی')).toHaveValue('Core i5-2400')
  await expect(page.getByLabel('قیمت پردازنده')).toHaveValue('0')
  await expect(page.getByText('ناسازگار', { exact: true })).toBeVisible()
  await fitsViewport(page)

  await page.getByRole('link', { name: 'بیلدهای من' }).click()
  await page.getByRole('button', { name: 'خروج از حساب' }).click()
  await page.getByLabel('شمارهٔ موبایل').fill(phone)
  await expect(page).toHaveURL(/\/signin/)
})
