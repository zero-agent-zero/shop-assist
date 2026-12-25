import { expect, test, type Page } from '@playwright/test'
import fa from '../src/i18n/locales/fa.json' with { type: 'json' }

// The fake shops' washing machines are in cmd/fake-shops/appliances.go.
const t = fa.appliances
const toman = (amount: number) => fa.common.toman.replace('{{amount}}', new Intl.NumberFormat('fa-IR').format(amount))
const appliance = (page: Page, model: string) => page.getByTestId('appliance').filter({ hasText: model })

test.beforeEach(async ({ page }) => { await page.setViewportSize({ width: 390, height: 844 }) })

test('home leads to appliances, where a model sold by both shops is shown once', async ({ page }) => {
  await page.goto('/')
  await page.locator('.vertical-card.is-live', { hasText: fa.home.verticals.appliances.name }).click()
  await page.getByTestId('kind-washer').click()
  await expect(page).toHaveURL('/appliances/washer')

  // Accessories are left out, and what nobody sells is hidden until asked for.
  await expect(page.getByTestId('appliance')).toHaveCount(2)
  const daewoo = page.getByTestId('appliance').first()
  await expect(daewoo.getByTestId('appliance-offer')).toHaveCount(2)
  const cheapest = daewoo.getByTestId('appliance-offer').first()
  await expect(cheapest).toHaveAttribute('data-shop', 'technolife')
  await expect(cheapest).toContainText(toman(115_000_000))
  await expect(cheapest.getByTestId('appliance-cheapest')).toBeVisible()
  await expect(cheapest.getByTestId('buy-link')).toHaveAttribute('href', /product-60000001/)
  await expect(appliance(page, 'WAN24200ME').getByTestId('missing-shop')).toContainText(fa.shops.technolife)

  await page.getByLabel(t.withSoldOut).check()
  await expect(page.getByTestId('appliance')).toHaveCount(3)
  await expect(appliance(page, 'SWM-F92W')).toContainText(fa.builder.price.outOfStock)
})

test('filters live in the address and can be cleared', async ({ page }) => {
  await page.goto('/appliances/washer')
  await expect(page.getByTestId('appliance')).toHaveCount(2)
  await page.getByLabel(t.maxPrice).fill('150000000')
  await expect(page.getByTestId('appliance')).toHaveCount(1)
  await expect(page).toHaveURL(/max=150000000/)
  await page.reload()
  await expect(page.getByTestId('appliance')).toHaveCount(1)
  await page.getByLabel(t.maxPrice).fill('1000')
  await page.getByTestId('appliances-empty').getByRole('button', { name: t.clearFilters }).click()
  await expect(page.getByTestId('appliance')).toHaveCount(2)
  await page.getByLabel(t.sort).selectOption('expensive')
  await expect(page.getByTestId('appliance').first()).toContainText('WAN24200ME')
  await page.getByLabel(t.maker).selectOption('دوو')
  await expect(page.getByTestId('appliance')).toHaveCount(1)
})

test('a size with nothing in it says so and leads back to all', async ({ page }) => {
  await page.goto('/appliances/washer')
  await page.getByTestId('choice-large').click()
  await expect(page).toHaveURL(/choice=large/)
  await expect(page.getByTestId('choice-large')).toHaveAttribute('aria-pressed', 'true')
  await page.getByTestId('appliances-empty').getByRole('button', { name: t.showAll }).click()
  await expect(page.getByTestId('appliance')).toHaveCount(2)
})

test('models are kept, compared, measured against the space and shared', async ({ page, browser }) => {
  await page.goto('/appliances/washer')
  await appliance(page, 'LM9120W').getByTestId('keep').click()
  const bar = page.getByTestId('compare-bar')
  await expect(bar).toContainText(t.keepOneMore)
  await appliance(page, 'WAN24200ME').getByTestId('keep').click()
  await bar.getByRole('link', { name: t.compare }).click()

  const table = page.getByTestId('compare-table')
  await expect(table.locator('thead th')).toHaveCount(2)
  await expect(table).toContainText('A+++')
  // The Daewoo's weight is only in Technolife's table.
  await expect(table).toContainText('62 کیلوگرم')
  await expect(table.getByText(t.lowest)).toHaveCount(1)
  // No price is cut in a phone's narrow columns.
  for (const price of await table.locator('.offer-price strong').all()) {
    const [inner, row] = [(await price.boundingBox())!, (await price.locator('xpath=ancestor::li').boundingBox())!]
    expect(inner.x).toBeGreaterThanOrEqual(row.x)
    expect(inner.x + inner.width).toBeLessThanOrEqual(row.x + row.width)
  }

  // The Bosch's shop states no height: it is unknown, never guessed.
  await page.getByTestId('space-width').fill('۶۰')
  const fits = page.getByTestId('fit-row').locator('.fit')
  await expect(fits.nth(0)).toHaveAttribute('data-fit', 'yes')
  await expect(fits.nth(1)).toHaveAttribute('data-fit', 'yes')
  await page.getByTestId('space-height').fill('84')
  await expect(fits.nth(0)).toHaveAttribute('data-fit', 'no')
  await expect(fits.nth(1)).toHaveAttribute('data-fit', 'unknown')

  // The address alone opens the same comparison for someone else.
  const other = await browser.newPage()
  await other.goto(page.url())
  await expect(other.getByTestId('compare-table').locator('thead th')).toHaveCount(2)
  await other.close()

  // Home offers to go on, and removing one keeps the other.
  await page.goto('/')
  await page.getByTestId('resume-shortlist').click()
  await table.getByRole('button', { name: t.remove }).first().click()
  await expect(table.locator('thead th')).toHaveCount(1)
})

test('a cut-short comparison goes on by itself and joins the shops in place', async ({ page }) => {
  const offer = (shop: string, id: string, priceTomans: number) => ({ ref: `${shop}:${id}`, shop, title: `LM-1 ${shop}`, url: 'https://example.com/', priceTomans, inStock: true })
  let calls = 0
  await page.route('**/api/appliances/search?*', route => {
    calls++
    const both = calls > 1
    return route.fulfill({ json: { failedShops: [], comparing: !both, products: [
      { ref: 'digikala:1', title: 'LM-1', offers: both ? [offer('technolife', '2', 90), offer('digikala', '1', 100)] : [offer('digikala', '1', 100)], cheapestTomans: 90 },
      { ref: 'digikala:3', title: 'ZZ-3', offers: [offer('digikala', '3', 50)], cheapestTomans: 50 },
    ] } })
  })
  await page.goto('/appliances/washer')
  await expect(page.getByTestId('comparing')).toBeVisible()
  await expect(page.getByTestId('comparing')).toHaveCount(0)
  await expect(page.getByTestId('appliance')).toHaveCount(2)
  await expect(page.getByTestId('appliance').first().getByTestId('appliance-offer')).toHaveCount(2)
})

test('shops that do not answer are said, and trying again works', async ({ page }) => {
  let fail = true
  await page.route('**/api/appliances/search?*', route => fail ? route.fulfill({ status: 502, json: { error: 'shop_unavailable' } }) : route.continue())
  await page.goto('/appliances/washer')
  await expect(page.getByRole('alert')).toContainText(t.unavailable)
  fail = false
  await page.getByRole('button', { name: fa.common.retry }).click()
  await expect(page.getByTestId('appliance')).toHaveCount(2)
})

test('the part search also goes on comparing and joins one part in both shops', async ({ page }) => {
  const offer = (shop: string, id: string, priceTomans: number) => {
    const inner = { shop, listingId: id, title: `Case ${shop}`, url: 'https://example.com/', priceTomans, inStock: true, fetchedAt: '2026-12-25T00:00:00Z', checkedAt: '2026-12-25T00:00:00Z' }
    return { ref: `${shop}:${id}`, token: 'x', offer: inner, ...inner }
  }
  let calls = 0
  await page.route('**/api/prices/search?*', route => {
    calls++
    const [a, b] = [offer('digikala', '1', 100), offer('technolife', '2', 90)]
    return route.fulfill({ json: calls === 1
      ? { failedShops: [], comparing: true, parts: [{ partId: 5, title: 'Case', offers: [a], cheapestTomans: 100 }, { partId: 9, title: 'Case', offers: [b], cheapestTomans: 90 }] }
      : { failedShops: [], parts: [{ partId: 5, title: 'Case', offers: [b, a], cheapestTomans: 90 }] } })
  })
  await page.route('**/api/catalog', route => route.fulfill({ json: [] }))
  await page.goto('/builder?start=1')
  const picker = page.getByTestId('digikala-picker')
  await page.locator('.step-panel').waitFor()
  if (!await picker.isVisible()) await page.getByTestId('find-on-digikala').click()
  const results = picker.getByTestId('digikala-result')
  await expect(results).toHaveCount(2)
  await expect(results).toHaveCount(1)
  await expect(results.getByTestId('shop-offer')).toHaveCount(2)
})

test('the saved dark theme is applied without breaking the content security policy', async ({ page }) => {
  const errors: string[] = []
  page.on('console', message => { if (message.type() === 'error') errors.push(message.text()) })
  await page.addInitScript(() => localStorage.setItem('shop-assist:theme', 'dark'))
  await page.goto('/appliances')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  expect(errors.filter(text => text.includes('Content Security Policy'))).toEqual([])
})
