import { expect, test, type Page } from '@playwright/test'
import fa from '../src/i18n/locales/fa.json' with { type: 'json' }

// The "Help me choose" interview against cmd/fake-digikala. Its fake relay asks which games when the
// visitor's message has no digits and otherwise returns a gaming shopping list with the first number
// as the budget in millions of tomans. Searches for the interview's Persian queries return
// search_<category>.json: compatible AM5/DDR5/ATX parts whose cheapest picks cost 72,000,000 tomans;
// the fake picks the cheapest of each category and offers the others as alternatives. Only storage
// alternatives survive (no fields to read), so the swap happens there. The fake verifier confirms
// only the ASUS RTX 4060 card (product 40000071), which is then learned as dk-40000071.
//
// The server allows 3 suggestions per IP per hour for the app container's lifetime, so this file
// makes exactly two (the priced build and the over-budget build) and the tests run in order.
test.describe.configure({ mode: 'serial', timeout: 90_000 })

const t = fa
const graphicsProductId = 40000071
const requiredCategories = ['case', 'motherboard', 'cpu', 'cooler', 'memory', 'storage', 'graphics', 'power'] as const

async function fitsViewport(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width)
}

async function say(page: Page, text: string) {
  await page.getByTestId('interview-input').fill(text)
  await page.getByTestId('interview-send').click()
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

test('interview shows on the start screen and asks a follow-up', async ({ page }) => {
  await page.goto('/builder')
  await expect(page.getByTestId('interview-start')).toBeVisible()
  await fitsViewport(page)
  await page.getByTestId('interview-start').click()

  const messages = page.getByTestId('interview-message')
  await expect(messages).toHaveCount(1)
  await expect(messages.first()).toHaveText(t.interview.opening)
  await expect(page.getByTestId('interview-suggest-now')).toBeDisabled()
  // The opening offers what the PC is for as tappable answers; a tap sends it.
  const options = page.getByTestId('interview-option')
  await expect(options).toHaveCount(4)
  await expect(options.first()).toHaveText(t.interview.useGaming)
  await options.first().click()
  await expect(messages).toHaveCount(3)
  await expect(messages.nth(1)).toHaveText(t.interview.useGaming)
  await expect(messages.nth(1)).toHaveAttribute('data-role', 'visitor')
  await expect(messages.nth(2)).toHaveAttribute('data-role', 'assistant')
  await expect(messages.nth(2)).toContainText('بازی')
  // The AI's question carries its own answers.
  await expect(options).toHaveCount(2)
  await expect(options.first()).toHaveText('۸۰ میلیون تومان')
  await expect(page.getByTestId('interview-suggest-now')).toBeEnabled()
  await fitsViewport(page)
})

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

test('interview suggests a priced build, swaps an alternative and opens it in the builder', async ({ page }) => {
  await openInterview(page)
  await say(page, 'یک کامپیوتر برای بازی')
  await expect(page.getByTestId('interview-message')).toHaveCount(3)
  await page.getByTestId('interview-option').filter({ hasText: '۸۰ میلیون تومان' }).click()
  await expect(page.getByTestId('interview-progress')).toBeVisible()

  const result = page.getByTestId('interview-result')
  await expect(result).toBeVisible({ timeout: 50_000 })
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
  // The fake relay asks for a premium build with AMD and Nvidia, and names power cuts.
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

test('interview reports a budget it cannot meet', async ({ page }) => {
  await openInterview(page)
  await say(page, 'یک کامپیوتر برای بازی با بودجه ۱۰ میلیون')
  await expect(page.getByTestId('interview-result')).toBeVisible({ timeout: 50_000 })
  const short = page.getByTestId('interview-short')
  await expect(short).toBeVisible()
  await expect(short).toContainText(/[0-9۰-۹]/)
  await fitsViewport(page)
  await page.getByTestId('interview-use').click()
  await expect(page.getByRole('heading', { name: t.builder.reviewStep })).toBeVisible()
  await expect(page.locator('.review-dk')).toHaveCount(requiredCategories.length)
})

test('interview is hidden when AI is off', async ({ page }) => {
  await page.route('**/api/features', route => route.fulfill({ json: { digikala: true, aiSpecs: true, interview: false } }))
  await page.goto('/builder')
  await expect(page.getByRole('heading', { name: t.builder.startTitle })).toBeVisible()
  await expect(page.getByRole('button', { name: t.builder.startEmpty })).toBeVisible()
  await expect(page.getByTestId('interview-start')).toHaveCount(0)
})

test('interview asks for a reload when the origin is rejected', async ({ page }) => {
  await page.route('**/api/interview/chat', route => route.fulfill({ status: 403, json: { error: 'invalid_origin' } }))
  await openInterview(page)
  await say(page, '۲۰۰ میلیون')
  await expect(page.getByTestId('interview-error')).toHaveText(t.errors.invalid_origin)
})

test('interview explains when the chosen brand is not on sale', async ({ page }) => {
  await page.route('**/api/interview/suggest', route => route.fulfill({ status: 422, json: { error: 'brand_unavailable' } }))
  await openInterview(page)
  await say(page, 'بازی با بودجه ۸۰ میلیون')
  await expect(page.getByTestId('interview-error')).toHaveText(t.interview.brandUnavailable)
})

test('typing instead of tapping still answers and clears the old answers', async ({ page }) => {
  let calls = 0
  await page.route('**/api/interview/chat', route => {
    calls++
    return route.fulfill({ json: calls === 1 ? { ask: 'اقتصادی یا حرفه‌ای؟', options: ['اقتصادی', 'حرفه‌ای'] } : { ask: 'برند خاصی مد نظرت هست؟' } })
  })
  await openInterview(page)
  await say(page, 'برای بازی')
  const options = page.getByTestId('interview-option')
  await expect(options).toHaveCount(2)
  await say(page, 'متعادل')
  await expect(page.getByTestId('interview-message')).toHaveCount(5)
  await expect(page.getByTestId('interview-message').nth(3)).toHaveText('متعادل')
  await expect(options).toHaveCount(0)
  await fitsViewport(page)
})
