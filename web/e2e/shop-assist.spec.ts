import { expect, test, type Page } from '@playwright/test'
import en from '../src/i18n/locales/en.json' with { type: 'json' }
import fa from '../src/i18n/locales/fa.json' with { type: 'json' }

// Labels come from the locale files so the tests follow copy changes.
const t = fa

async function fitsViewport(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width)
}

function randomPhone(prefix: string) {
  return prefix + String(Math.floor(Math.random() * 10_000_000)).padStart(7, '0')
}

async function signIn(page: Page, phone: string) {
  await page.getByLabel(t.signin.phone).fill(phone)
  await page.getByRole('button', { name: t.signin.getCode }).click()
  const staging = page.getByTestId('staging-code')
  await expect(staging).toBeVisible()
  await page.getByLabel(t.signin.code).fill((await staging.textContent())!.trim())
  await page.getByRole('button', { name: t.signin.verify }).click()
}

for (const [locale, copy, dir] of [['fa', fa, 'rtl'], ['en', en, 'ltr']] as const) {
  for (const width of [390, 768, 1440]) {
    test(`${locale} layout fits ${width}px`, async ({ page }) => {
      await page.addInitScript(value => localStorage.setItem('shop-assist:locale', value), locale)
      await page.setViewportSize({ width, height: 900 })
      for (const [path, heading] of [
        ['/', copy.home.heroTitle],
        ['/pc', copy.landing.heroTitle],
        ['/builder', copy.builder.startTitle],
        ['/builder?start=1', copy.categories.case.prompt],
        ['/signin', copy.signin.title],
        ['/profile', copy.profile.title],
      ]) {
        await page.goto(path)
        await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible()
        await expect(page.locator('html')).toHaveAttribute('dir', dir)
        await fitsViewport(page)
      }
    })
  }
}

test('language switch changes direction and copy', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: en.lang.en }).click()
  await expect(page.locator('html')).toHaveAttribute('dir', 'ltr')
  await expect(page.getByRole('heading', { name: en.home.heroTitle })).toBeVisible()
})

test('a conflict shows on the part card and in the checks', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/builder')
  await page.getByRole('button', { name: t.builder.startEmpty }).click()
  const rail = page.locator('.rail-step')
  await rail.nth(1).click()
  await page.locator('.part-option', { hasText: 'B650M Pro RS' }).click()
  await rail.nth(2).click()
  await expect(page.locator('.part-option', { hasText: 'Core i5-14400F' })).toContainText(t.builder.fit.mismatch)
  await page.locator('.part-option', { hasText: 'Core i5-14400F' }).click()
  await expect(page.locator('.check-headline')).toHaveText(t.checks.conflicts_one.replace('{{count}}', '۱'))
  await expect(page.locator('.slot-cpu.is-conflict')).toBeVisible()
})

test('guest preset becomes a saved, shared build', async ({ page, browser }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/pc')
  await page.getByRole('link', { name: t.landing.presetUse }).first().click()
  await expect(page.getByRole('heading', { name: t.builder.reviewStep })).toBeVisible()
  await page.locator('#review-price-cpu').fill('۱۲٬۵۰۰٬۰۰۰')

  // Saving asks for a name first, then signs the guest in without leaving the builder.
  await page.getByRole('button', { name: t.summary.signInToSave }).first().click()
  await expect(page.getByText(t.summary.nameRequired)).toBeVisible()
  await expect(page.getByLabel(t.summary.name)).toBeFocused()
  await page.getByLabel(t.summary.name).fill('اسمبل مرورگر')
  await page.getByRole('button', { name: t.summary.signInToSave }).first().click()
  await expect(page.getByRole('heading', { name: t.summary.signInTitle })).toBeVisible()
  await signIn(page, randomPhone('0912'))

  await expect(page.getByText(t.summary.saved)).toBeVisible()
  await expect(page).toHaveURL(/\/builder\?id=[0-9a-f]{32}$/)
  await expect(page.locator('#review-price-cpu')).toHaveValue('12500000')
  await fitsViewport(page)

  await page.getByRole('button', { name: t.summary.shareCreate }).click()
  const link = await page.locator('.share-row input').inputValue()
  const visitor = await browser.newPage()
  await visitor.goto(link)
  await expect(visitor.getByRole('heading', { name: 'اسمبل مرورگر' })).toBeVisible()
  await visitor.close()

  await page.getByRole('button', { name: t.summary.shareRevoke }).click()
  const stranger = await browser.newPage()
  await stranger.goto(link)
  await expect(stranger.getByRole('heading', { name: t.share.notFoundTitle })).toBeVisible()
  await stranger.close()

  await page.getByRole('link', { name: t.nav.builds }).click()
  await expect(page.getByRole('heading', { name: 'اسمبل مرورگر' })).toBeVisible()
  await page.getByRole('button', { name: t.profile.signOut }).click()
  await expect(page).toHaveURL(/\/signin/)
})

test('editing a saved build survives an expired session', async ({ context, page, baseURL }) => {
  const headers = { Origin: new URL(baseURL!).origin }
  const phone = randomPhone('0935')
  const challenge = await page.request.post('/api/auth/request-otp', { headers, data: { phone } })
  expect(challenge.ok()).toBeTruthy()
  const { stagingCode } = await challenge.json()
  const session = await page.request.post('/api/auth/verify-otp', { headers, data: { phone, code: stagingCode } })
  expect(session.ok()).toBeTruthy()
  const created = await page.request.post('/api/builds', { headers, data: { name: 'نسخهٔ ذخیره‌شده', selections: [] } })
  expect(created.status()).toBe(201)
  const { id } = await created.json()

  await page.goto('/builder?id=' + id)
  const name = page.getByLabel(t.summary.name)
  await expect(name).toHaveValue('نسخهٔ ذخیره‌شده')
  await name.fill('ویرایش ذخیره‌نشده')
  await context.clearCookies()
  await page.getByRole('button', { name: t.summary.save }).first().click()
  await expect(page.getByRole('heading', { name: t.summary.reauthTitle })).toBeVisible()
  await expect(page).toHaveURL(new RegExp('/builder\\?id=' + id))
  await expect(name).toHaveValue('ویرایش ذخیره‌نشده')

  // A different account must not inherit the unsaved edits.
  const reauth = page.locator('.reauth')
  await reauth.getByLabel(t.signin.phone).fill(randomPhone('0902'))
  await reauth.getByRole('button', { name: t.signin.getCode }).click()
  await reauth.getByLabel(t.signin.code).fill((await reauth.getByTestId('staging-code').textContent())!.trim())
  await reauth.getByRole('button', { name: t.signin.verify }).click()
  await expect(page).toHaveURL(/\/profile$/)
  await expect(page.getByText('ویرایش ذخیره‌نشده')).toHaveCount(0)
  expect((await page.request.get('/api/builds/' + id)).status()).toBe(404)
})
