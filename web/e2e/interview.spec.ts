import { expect, test, type Page } from '@playwright/test'
import fa from '../src/i18n/locales/fa.json' with { type: 'json' }

// The "Help me choose" guided steps against cmd/fake-digikala. The steps make no AI calls; Build
// sends the answers to /api/interview/suggest. Searches for the interview's Persian queries return
// search_<category>.json: compatible AM5/DDR5/ATX parts (CPUs with integrated graphics) whose
// cheapest picks cost 72,000,000 tomans; the fake picks the cheapest of each category and offers the
// others as alternatives. Only storage alternatives survive (no fields to read), so the swap happens
// there. The fake verifier confirms only the ASUS RTX 4060 card (product 40000071), which is then
// learned as dk-40000071.
//
// The server allows 3 suggestions per IP per hour for the app container's lifetime, so this file
// makes exactly two (the priced build and the over-budget build) and the tests run in order.
test.describe.configure({ mode: 'serial', timeout: 90_000 })

const t = fa
const steps = fa.interview.steps
const graphicsProductId = 40000071
const requiredCategories = ['case', 'motherboard', 'cpu', 'cooler', 'memory', 'storage', 'graphics', 'power'] as const

async function fitsViewport(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width)
}

async function choose(page: Page, label: string) {
  const option = page.getByTestId('step-option').filter({ hasText: label }).first()
  await option.click()
  await expect(option).toHaveAttribute('aria-pressed', 'true')
}

async function next(page: Page) {
  await page.getByTestId('step-next').click()
}

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('shop-assist:locale', 'fa'))
  await page.setViewportSize({ width: 390, height: 844 })
  // The fake answers within a second; hold the suggestion briefly so the progress list can be seen.
  await page.route('**/api/interview/suggest', async route => {
    const response = await route.fetch({ timeout: 60_000 })
    await new Promise(resolve => setTimeout(resolve, 1500))
    await route.fulfill({ response })
  })
})

async function openInterview(page: Page) {
  await page.goto('/builder')
  await expect(page.getByRole('heading', { name: t.builder.startTitle })).toBeVisible()
  await page.getByTestId('interview-start').click()
  await expect(page.getByRole('heading', { name: t.interview.startTitle })).toBeVisible()
}

test('the landing button leads to the start screen and the builder can open the interview', async ({ page }) => {
  await page.goto('/pc')
  await page.getByRole('link', { name: t.landing.heroCta }).first().click()
  await expect(page.getByTestId('interview-start')).toBeVisible()

  // Inside the builder, with the start screen behind, the interview still opens and Back returns.
  await page.goto('/builder?start=1')
  await expect(page.getByText(t.categories.case.prompt)).toBeVisible()
  await page.getByTestId('interview-open').click()
  await expect(page.getByRole('heading', { name: t.interview.startTitle })).toBeVisible()
  await fitsViewport(page)
  await page.getByRole('button', { name: t.common.back }).click()
  await expect(page.getByText(t.categories.case.prompt)).toBeVisible()
})

test('back keeps answers and changing use clears detail', async ({ page }) => {
  await openInterview(page)
  await expect(page.getByTestId('step-back')).toHaveCount(0)
  await expect(page.getByTestId('step-next')).toBeDisabled()
  await expect(page.getByTestId('step-option')).toHaveCount(4)
  await choose(page, steps.use.gaming)
  await next(page)
  await expect(page.getByText(steps.detailGaming)).toBeVisible()
  await choose(page, steps.detail['1440p'])
  await next(page)
  await expect(page.getByText(steps.budget)).toBeVisible()
  await fitsViewport(page)

  // Back twice keeps the answers.
  await page.getByTestId('step-back').click()
  await expect(page.getByTestId('step-option').filter({ hasText: steps.detail['1440p'] })).toHaveAttribute('aria-pressed', 'true')
  await page.getByTestId('step-back').click()
  await expect(page.getByTestId('step-option').filter({ hasText: steps.use.gaming })).toHaveAttribute('aria-pressed', 'true')

  // Office has no detail step and no brands step.
  await choose(page, steps.use.office)
  await next(page)
  await expect(page.getByText(steps.budget)).toBeVisible()
  await choose(page, steps.budgetMillions.replace('{{amount}}', '۷۰'))
  await next(page)
  await expect(page.getByText(steps.tier)).toBeVisible()
  await next(page)
  await expect(page.getByText(steps.priorities)).toBeVisible()
  await expect(page.getByTestId('step-build')).toBeEnabled()
  await expect(page.getByTestId('step-progress')).toContainText('۴')

  // Back to the start: the gaming detail was cleared when the use changed.
  for (let i = 0; i < 3; i++) await page.getByTestId('step-back').click()
  await choose(page, steps.use.gaming)
  await next(page)
  await expect(page.getByTestId('step-option').filter({ hasText: steps.detail['1440p'] })).toHaveAttribute('aria-pressed', 'false')
})

test('custom budget validates', async ({ page }) => {
  let suggests = 0
  await page.route('**/api/interview/suggest', route => { suggests++; return route.abort() })
  await openInterview(page)
  await choose(page, steps.use.mixed)
  await next(page)
  const input = page.getByTestId('step-budget-input')
  for (const bad of ['0', 'abc', '2000000']) {
    await input.fill(bad)
    await expect(page.getByTestId('step-next')).toBeDisabled()
    await expect(page.getByTestId('step-budget-hint')).toBeVisible()
  }
  await input.fill('۸۵')
  await expect(page.getByTestId('step-next')).toBeEnabled()
  expect(suggests).toBe(0)
})

test('steps walk to a priced build, swap an alternative and open it in the builder', async ({ page }) => {
  let sent: { answers?: Record<string, unknown> } = {}
  page.on('request', request => {
    if (request.url().endsWith('/api/interview/suggest')) sent = request.postDataJSON()
  })
  await openInterview(page)
  await choose(page, steps.use.gaming)
  await next(page)
  await choose(page, steps.detail['1440p'])
  await next(page)
  await choose(page, steps.budgetMillions.replace('{{amount}}', '۱۰۰'))
  await next(page)
  await choose(page, t.interview.tiers.premium)
  await next(page)
  await page.getByTestId('step-group-cpu').getByTestId('step-option').filter({ hasText: 'AMD' }).click()
  await page.getByTestId('step-group-gpu').getByTestId('step-option').filter({ hasText: 'Nvidia' }).click()
  await next(page)
  await choose(page, steps.priority.power_cuts)
  await page.getByTestId('step-note').fill('برای بازی‌های آنلاین')
  await fitsViewport(page)
  await page.getByTestId('step-build').click()
  await expect(page.getByTestId('interview-progress')).toBeVisible()

  const result = page.getByTestId('interview-result')
  await expect(result).toBeVisible({ timeout: 50_000 })
  expect(sent.answers).toMatchObject({
    use: 'gaming', detail: '1440p', budgetTomans: 100_000_000, tier: 'premium', cpuBrand: 'amd', gpuBrand: 'nvidia',
    priorities: ['power_cuts'], note: 'برای بازی‌های آنلاین',
  })
  for (const category of requiredCategories) {
    const part = page.getByTestId(`interview-part-${category}`)
    await expect(part).toBeVisible()
    await expect(part.locator('.money')).toHaveCount(1)
    await expect(part).toContainText(t.interview.inStock)
  }
  await expect(page.getByTestId('interview-part-graphics')).toContainText('RTX 4060')
  await expect(page.getByTestId('interview-part-graphics').locator('.ai-mark')).toHaveCount(1)
  await expect(page.getByTestId('interview-why')).toHaveCount(requiredCategories.length)
  await expect(page.getByTestId('interview-short')).toHaveCount(0)
  await expect(page.getByTestId('interview-prefs')).toContainText(t.interview.tiers.premium)
  await expect(page.getByTestId('interview-prefs')).toContainText('AMD')
  await expect(page.getByTestId('interview-prefs')).toContainText('Nvidia')
  await expect(page.getByTestId('interview-tips')).toContainText(t.interview.tip.ups)
  await fitsViewport(page)

  // Alternatives swap a part: its name and the total change.
  const storage = page.getByTestId('interview-part-storage')
  const title = page.locator('#interview-title')
  await expect(storage.locator('.interview-part-name')).toContainText('980')
  const totalBefore = (await title.textContent())!
  const alternative = storage.getByTestId('interview-alternative').first()
  await expect(alternative).toContainText('SN770')
  await alternative.click()
  await expect(storage.locator('.interview-part-name')).toContainText('SN770')
  await expect(title).not.toHaveText(totalBefore)
  await expect(storage.getByTestId('interview-alternative').first()).toContainText('980')

  // The build opens in the builder with Digikala prices; the graphics card keeps its AI mark.
  await page.getByTestId('interview-use').click()
  await expect(page.getByRole('heading', { name: t.builder.reviewStep })).toBeVisible()
  await expect(page.locator('.review-dk')).toHaveCount(requiredCategories.length)
  await expect(page.locator('.review-list')).toContainText('SN770')
  await fitsViewport(page)
  await page.locator('.rail-step').nth(requiredCategories.indexOf('graphics')).click()
  await expect(page.getByTestId('digikala-card')).toContainText('RTX 4060')
  await expect(page.getByTestId('part-specs').getByTestId('ai-mark')).toHaveCount(1)
})

test('learned part appears in the catalog', async ({ page }) => {
  // Learning runs in the background after the suggestion above.
  await expect.poll(async () => {
    const response = await page.request.get('/api/catalog')
    const parts: { id: string; origin?: string }[] = await response.json()
    return parts.find(part => part.id === `dk-${graphicsProductId}`)?.origin
  }, { timeout: 20_000 }).toBe('learned')
})

test('an over-budget build reports the shortfall', async ({ page }) => {
  await openInterview(page)
  await choose(page, steps.use.office)
  await next(page)
  await page.getByTestId('step-budget-input').fill('10')
  await next(page)
  await expect(page.getByText(steps.tier)).toBeVisible()
  await next(page)
  // Office skips the brands step.
  await expect(page.getByText(steps.priorities)).toBeVisible()
  await page.getByTestId('step-build').click()
  await expect(page.getByTestId('interview-result')).toBeVisible({ timeout: 50_000 })
  const short = page.getByTestId('interview-short')
  await expect(short).toBeVisible()
  await expect(short).toContainText(/[0-9۰-۹]/)
  await expect(page.getByTestId('interview-part-graphics')).toHaveCount(0)
  await fitsViewport(page)
  await page.getByTestId('interview-use').click()
  await expect(page.getByRole('heading', { name: t.builder.reviewStep })).toBeVisible()
  await expect(page.locator('.review-dk')).toHaveCount(requiredCategories.length - 1)
})

test('interview is hidden when AI is off', async ({ page }) => {
  await page.route('**/api/features', route => route.fulfill({ json: { digikala: true, aiSpecs: true, interview: false } }))
  await page.goto('/builder')
  await expect(page.getByRole('heading', { name: t.builder.startTitle })).toBeVisible()
  await expect(page.getByRole('button', { name: t.builder.startEmpty })).toBeVisible()
  await expect(page.getByTestId('interview-start')).toHaveCount(0)
})

async function walkToBuild(page: Page) {
  await openInterview(page)
  await choose(page, steps.use.gaming)
  await next(page)
  await next(page) // 1080p is chosen by default
  await choose(page, steps.budgetMillions.replace('{{amount}}', '۷۰'))
  await next(page)
  await next(page)
  await next(page)
  await page.getByTestId('step-build').click()
}

for (const [status, code, message] of [
  [403, 'invalid_origin', t.errors.invalid_origin],
  [503, 'ai_slow', t.interview.aiSlow],
  [422, 'brand_unavailable', t.interview.brandUnavailable],
] as const) {
  test(`interview explains ${code}`, async ({ page }) => {
    await page.route('**/api/interview/suggest', route => route.fulfill({ status, json: { error: code } }))
    await walkToBuild(page)
    await expect(page.getByTestId('interview-error')).toHaveText(message)
    // The answers stay, so the visitor can try again.
    await expect(page.getByTestId('step-build')).toBeEnabled()
  })
}

test('work on AI suggests Nvidia with a reason', async ({ page }) => {
  await openInterview(page)
  await choose(page, steps.use.work)
  await next(page)
  await choose(page, steps.detail.ai)
  await next(page)
  await choose(page, steps.budgetMillions.replace('{{amount}}', '۱۵۰'))
  await next(page)
  await next(page)
  await expect(page.getByTestId('step-group-gpu').getByTestId('step-option').filter({ hasText: 'Nvidia' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText(steps.aiReason)).toBeVisible()
  await fitsViewport(page)
})
