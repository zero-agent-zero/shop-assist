import { expect, test, type Page, type Route } from '@playwright/test'
import fa from '../src/i18n/locales/fa.json' with { type: 'json' }

// The "Help me choose" guided steps against cmd/fake-shops. The steps make no AI calls: the brands,
// memory and storage steps load brands and drive sizes from /api/interview/options (Digikala searches
// only). The fake API exercises a final pick, a web-backed spec, and a motherboard replacement
// found through interview tools. The server allows three real suggestions per IP per hour, so the
// three builds here share one serial suite.
test.describe.configure({ mode: 'serial', timeout: 120_000 })

const t = fa
const steps = fa.interview.steps
const fakeRelay = process.env.PLAYWRIGHT_FAKE_RELAY_URL ?? 'http://fake-shops:8081'
const graphicsProductId = 40000071
const graphicsSource = 'https://fake-shops/pages/rtx4060.html'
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
    const response = await route.fetch({ timeout: 100_000 })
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

  // Office has no detail step, and its brands step offers only the motherboard.
  await choose(page, steps.use.office)
  await next(page)
  await expect(page.getByText(steps.budget)).toBeVisible()
  await choose(page, t.interview.tiers.economy)
  await next(page)
  await expect(page.getByText(steps.brands)).toBeVisible()
  await expect(page.getByTestId('step-group-cpu')).toHaveCount(0)
  await expect(page.getByTestId('step-group-motherboard-brand').getByTestId('step-option')).toContainText(['ASUS', 'MSI'])
  await next(page)
  await expect(page.getByText(steps.memory)).toBeVisible()
  await next(page)
  await expect(page.getByText(steps.storage)).toBeVisible()
  await next(page)
  // Office has no graphics card, so no maker for one is asked.
  await expect(page.getByText(steps.makers)).toBeVisible()
  await expect(page.getByTestId('step-maker-graphics')).toHaveCount(0)
  await next(page)
  await expect(page.getByText(steps.priorities)).toBeVisible()
  await expect(page.getByTestId('step-build')).toBeEnabled()
  await expect(page.getByTestId('step-progress')).toContainText('۷')

  // Back to the start: the gaming detail was cleared when the use changed.
  for (let i = 0; i < 6; i++) await page.getByTestId('step-back').click()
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
  // Below the use's economy build the visitor is told what builds start at, and may still go on.
  await input.fill('۸۵')
  await expect(page.getByTestId('step-next')).toBeEnabled()
  await expect(page.getByTestId('step-budget-level')).toContainText(steps.budgetLow.replace('{{amount}}', '۲۰۰'))
  await input.fill('۳۰۰')
  await expect(page.getByTestId('step-budget-level')).toContainText(t.interview.tiers.balanced)
  await expect(page.getByTestId('step-option').filter({ hasText: t.interview.tiers.balanced })).toHaveAttribute('aria-pressed', 'false')
  expect(suggests).toBe(0)
})

test('a budget level shows its total for the use and follows a change of use', async ({ page }) => {
  await openInterview(page)
  await choose(page, steps.use.mixed)
  await next(page)
  const levels = page.getByTestId('step-levels').getByTestId('step-option')
  await expect(levels).toHaveCount(3)
  await expect(levels.filter({ hasText: t.interview.tiers.balanced })).toContainText(steps.budgetAbout.replace('{{amount}}', '۳۰۰'))
  await choose(page, t.interview.tiers.balanced)
  await expect(page.getByTestId('step-budget-guide')).toBeVisible()
  await fitsViewport(page)
  // Office builds cost less: the same level is kept at office's total.
  await page.getByTestId('step-back').click()
  await choose(page, steps.use.office)
  await next(page)
  const balanced = levels.filter({ hasText: t.interview.tiers.balanced })
  await expect(balanced).toHaveAttribute('aria-pressed', 'true')
  await expect(balanced).toContainText(steps.budgetAbout.replace('{{amount}}', '۱۵۰'))
})

test('a priced build skips AI reads for parsed tables, swaps an alternative and opens in the builder', async ({ page, request }) => {
  let sent: { answers?: Record<string, unknown> } = {}
  page.on('request', request => {
    if (request.url().endsWith('/api/interview/suggest')) sent = request.postDataJSON()
  })
  await page.clock.install()
  await openInterview(page)
  await choose(page, steps.use.gaming)
  await next(page)
  await choose(page, steps.detail['1440p'])
  await next(page)
  await choose(page, t.interview.tiers.premium)
  await next(page)
  await page.getByTestId('step-group-cpu').getByTestId('step-option').filter({ hasText: 'AMD' }).click()
  await page.getByTestId('step-group-gpu').getByTestId('step-option').filter({ hasText: 'Nvidia' }).click()
  await page.getByTestId('step-group-motherboard-brand').getByTestId('step-option').filter({ hasText: 'ASUS' }).click()
  await next(page)

  // Memory: 1440p recommends 32 GB as two 16 GB sticks; brands come from Digikala.
  await expect(page.getByText(steps.memory)).toBeVisible()
  const gb = (n: string) => steps.gb.replace('{{n}}', n)
  await expect(page.getByTestId('step-group-memory-size').getByTestId('step-option').filter({ hasText: gb('۳۲') }))
    .toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('step-group-memory-layout').getByTestId('step-option').filter({ hasText: `۲ × ${gb('۱۶')}` }))
    .toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('step-group-memory-layout').getByTestId('step-option')).toHaveCount(3)
  await expect(page.getByTestId('step-group-memory-brand').getByTestId('step-option')).toContainText(['Kingston', 'Corsair'])
  // The shops' brand filters add more: a long list is short at first, searchable in Persian and unfoldable.
  const memoryBrands = page.getByTestId('step-group-memory-brand')
  await expect(memoryBrands.getByTestId('step-option')).toHaveCount(9)
  await memoryBrands.getByTestId('step-brand-search').fill('کینگستون')
  await expect(memoryBrands.getByTestId('step-option')).toHaveCount(2)
  await memoryBrands.getByTestId('step-brand-search').fill('')
  await memoryBrands.getByTestId('step-brand-more').click()
  await expect(memoryBrands.getByTestId('step-option')).toHaveCount(14)
  // "All except" has no "no preference" chip and marks several brands; back to "one brand" clears them.
  await memoryBrands.getByTestId('step-brand-mode-except').click()
  await expect(memoryBrands.getByTestId('step-option')).toHaveCount(13)
  for (const name of ['Kingston', 'Corsair']) {
    await memoryBrands.getByTestId('step-option').filter({ hasText: name }).click()
    await expect(memoryBrands.getByTestId('step-option').filter({ hasText: name })).toHaveAttribute('aria-pressed', 'true')
  }
  await memoryBrands.getByTestId('step-brand-mode-one').click()
  await expect(memoryBrands.getByTestId('step-option').filter({ hasText: steps.noPreference })).toHaveAttribute('aria-pressed', 'true')
  await fitsViewport(page)
  await next(page)

  // Storage: SSD + hard disk; capacities are the ones Digikala sells, the recommended ones chosen.
  await expect(page.getByText(steps.storage)).toBeVisible()
  await expect(page.getByTestId('step-drive-hdd')).toHaveCount(0)
  await choose(page, steps.storageLayout.ssd_hdd)
  const ssdSizes = page.getByTestId('step-group-ssd-size').getByTestId('step-option')
  await expect(ssdSizes).toHaveCount(2)
  await expect(ssdSizes.filter({ hasText: gb('۵۱۲') })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByTestId('step-group-hdd-brand').getByTestId('step-option')).toContainText(['Seagate', 'Toshiba', 'WD'])
  await page.getByTestId('step-group-hdd-brand').getByTestId('step-option').filter({ hasText: 'Seagate' }).click()
  const hddSizes = page.getByTestId('step-group-hdd-size').getByTestId('step-option')
  await expect(hddSizes).toHaveCount(1)
  await expect(hddSizes.first()).toContainText(steps.tb.replace('{{n}}', '۲'))
  await expect(hddSizes.first()).toHaveAttribute('aria-pressed', 'true')
  await fitsViewport(page)
  await next(page)

  // Makers of the other parts, each folded until opened.
  await expect(page.getByText(steps.makers)).toBeVisible()
  const cardMaker = page.getByTestId('step-maker-graphics')
  await expect(cardMaker.getByTestId('step-option').first()).toBeHidden()
  await cardMaker.locator('summary').click()
  await cardMaker.getByTestId('step-option').filter({ hasText: 'ASUS' }).click()
  await expect(cardMaker.locator('summary')).toContainText('ASUS')
  // Back to any maker: later tests reuse the specs this build stores for its card.
  await cardMaker.getByTestId('step-option').filter({ hasText: steps.noPreference }).click()
  await fitsViewport(page)
  await next(page)

  await choose(page, steps.priority.upgrade)
  await page.getByTestId('step-note').fill('برای بازی‌های آنلاین')
  await fitsViewport(page)
  await expect(await request.post(`${fakeRelay}/openai/_stats/reset`)).toBeOK()
  await page.getByTestId('step-build').click()
  await expect(page.getByTestId('interview-progress')).toBeVisible()

  const result = page.getByTestId('interview-result')
  await expect(result).toBeVisible({ timeout: 95_000 })
  const statsResponse = await request.get(`${fakeRelay}/openai/_stats?scope=interview`)
  await expect(statsResponse).toBeOK()
  const stats = await statsResponse.json()
  expect(stats.specReads.cpu ?? 0).toBe(0)
  expect(stats.specReads.motherboard ?? 0).toBe(0)
  expect(stats.picks).toBe(1)
  expect(stats.agentTurns).toBe(1)
  // At least the agent's own lookup; gaps in other candidates are looked up in the background.
  expect(stats.webReads).toBeGreaterThanOrEqual(1)
  // A card's board power comes from the maker's site; Digikala's table is read
  // only for a card whose lookup found nothing.
  expect(stats.specReads.graphics ?? 0).toBeLessThanOrEqual(stats.webReads)
  expect(sent.answers).toMatchObject({
    use: 'gaming', detail: '1440p', budgetTomans: 900_000_000, tier: 'premium', cpuBrand: 'amd', gpuBrand: 'nvidia',
    priorities: ['upgrade'], note: 'برای بازی‌های آنلاین', boardBrand: 'asus', memoryGB: 32, memorySticks: 2,
    storage: 'ssd_hdd', ssdGB: 512, hddGB: 2000, hddBrand: 'seagate', ssdBrand: '',
    gpuMaker: '', powerBrand: '', caseBrand: '', coolerBrand: '',
  })
  for (const category of requiredCategories) {
    const part = page.getByTestId(`interview-part-${category}`)
    await expect(part).toBeVisible()
    await expect(part.locator('.money')).toHaveCount(1)
    await expect(part).toContainText(t.interview.inStock)
    // Technolife sells the case and the card for less. Its general searches do not list them, so the
    // build looks each picked part up there by name before it is shown.
    const seller = category === 'case' || category === 'graphics' ? 'technolife' : 'digikala'
    await expect(part.getByTestId('interview-price-source')).toContainText(fa.shops[seller])
    await expect(part.getByTestId('interview-price-source').locator(`[data-shop-mark="${seller}"]`)).toBeVisible()
  }
  const otherShop = page.getByTestId('interview-part-graphics').getByTestId('interview-offers')
  await expect(otherShop).toContainText(fa.shops.digikala)
  await expect(otherShop.getByRole('link')).toHaveAttribute('href', new RegExp(`dkp-${graphicsProductId}`))
  const caseOffers = page.getByTestId('interview-part-case').getByTestId('interview-offers')
  await expect(caseOffers).toContainText(fa.shops.digikala)
  await expect(caseOffers).toContainText('گران‌تر')
  await expect(page.getByTestId('interview-part-case').getByTestId('cheapest-offer')).toBeVisible()
  await expect(page.getByTestId('interview-offers')).toHaveCount(2)

  // A pick the background later joins with another shop shows that shop
  // without reloading: the page asks again for picks with no other shop.
  const boardLink = await page.getByTestId('interview-part-motherboard').getByTestId('interview-price-source').getAttribute('href')
  const boardID = /dkp-(\d+)/.exec(boardLink ?? '')?.[1]
  expect(boardID).toBeTruthy()
  // Technolife lists it with no price now: shown as out of stock, still linked.
  const later = { shop: 'technolife', listingId: '9001', title: 'مادربرد ایسوس TUF', url: 'https://www.technolife.com/product-9001',
    priceTomans: null, fetchedAt: null, inStock: false, checkedAt: new Date().toISOString() }
  const offersRoute = (route: Route) => route.request().url().includes(encodeURIComponent(`digikala:${boardID}`))
    ? route.fulfill({ json: { offers: [later] } }) : route.continue()
  await page.route('**/api/prices/offers*', offersRoute)
  await page.clock.runFor(31_000)
  const laterOffer = page.getByTestId('interview-part-motherboard').getByTestId('interview-offers')
  await expect(laterOffer).toContainText(fa.shops.technolife)
  await expect(laterOffer.getByRole('link')).toHaveAttribute('href', later.url)
  await expect(laterOffer.getByTestId('interview-offer-out')).toHaveText(t.builder.price.outOfStock)
  await expect(page.getByTestId('interview-part-motherboard').getByTestId('cheapest-offer')).toHaveCount(0)
  await page.unroute('**/api/prices/offers*', offersRoute)
  await expect(page.getByTestId('interview-part-graphics')).toContainText('RTX 4060')
  await expect(page.getByTestId('interview-part-graphics').locator('.ai-mark')).toHaveCount(1)
  await expect(page.getByTestId('interview-part-graphics').getByTestId('spec-source-link')).toHaveAttribute('href', graphicsSource)
  await expect(page.getByTestId('interview-part-motherboard')).toContainText('TUF')
  const hdd = page.getByTestId('interview-part-storage#1')
  await expect(hdd).toContainText(steps.hdd)
  await expect(hdd).toContainText('BarraCuda')
  await expect(page.getByTestId('interview-why')).toHaveCount(requiredCategories.length + 1)
  await expect(page.getByTestId('interview-short')).toHaveCount(0)
  await expect(page.getByTestId('interview-prefs')).toContainText(t.interview.tiers.premium)
  await expect(page.getByTestId('interview-prefs')).toContainText('AMD')
  await expect(page.getByTestId('interview-prefs')).toContainText('Nvidia')
  await expect(page.getByTestId('interview-prefs')).toContainText('Seagate')
  await expect(page.getByTestId('interview-tips')).toContainText(t.interview.tip.upgrade_psu)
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
  await expect(page.locator('.review-dk')).toHaveCount(requiredCategories.length + 1)
  await expect(page.locator('.review-list')).toContainText('SN770')
  await expect(page.locator('.review-list')).toContainText('BarraCuda')
  await fitsViewport(page)
  await page.locator('.rail-step').nth(requiredCategories.indexOf('graphics')).click()
  await expect(page.getByTestId('digikala-card')).toContainText('RTX 4060')
  await expect(page.getByTestId('part-specs').getByTestId('ai-mark')).toHaveCount(1)
})

test('the read graphics card is stored with its web-sourced power', async ({ page }) => {
  // Part data we fetch is stored at once; the power came from the maker's page.
  await expect.poll(async () => {
    const response = await page.request.get('/api/catalog')
    const parts: { ref?: string; fieldSources?: Record<string, string> }[] = await response.json()
    // Both shops list the card; its ref is the cheaper shop's listing.
    return parts.find(part => part.ref?.endsWith(String(graphicsProductId)))?.fieldSources?.powerWatts
  }, { timeout: 20_000 }).toBe('web')
})

test('a build that fails its checks says which ones and why', async ({ page }) => {
  const problem = 'ارزان‌ترین ترکیب سازگار ۱۴۳٬۳۳۰٬۱۰۰ تومان است.'
  // A whole answer, not a real build: the app allows three real builds an hour.
  const now = new Date().toISOString()
  const pick = (category: string, title: string, priceTomans: number) => ({
    category, customName: title, priceTomans,
    offer: { shop: 'digikala', listingId: category, title, url: `https://www.digikala.com/product/dkp-${category}/`, priceTomans, inStock: true, fetchedAt: now, checkedAt: now },
  })
  await page.route('**/api/interview/suggest', route => route.fulfill({ json: {
    selections: [pick('motherboard', 'PRIME H610M-A WIFI', 18_300_000), pick('memory', 'Kingston DDR4 8GB', 12_700_000), pick('cpu', 'Core i3 12100F', 26_690_000)],
    slots: ['motherboard', 'memory', 'cpu'], why: {}, alternatives: {},
    review: { totalTomans: 57_690_000, missingPrices: 0, prices: { manualTomans: 0, manualCount: 0, shops: {} },
      checks: [{ rule: 'cpu_socket', status: 'match' }, { rule: 'memory_generation', status: 'mismatch', actual: 'DDR4', expected: 'DDR5' }] },
    totalTomans: 57_690_000, budgetTomans: 50_000_000, shortTomans: 7_690_000, passing: false,
    failures: ['memory_generation', 'display_output', 'budget'], problem, tips: [],
  } }))
  await openInterview(page)
  await choose(page, steps.use.office)
  await next(page)
  await page.getByTestId('step-budget-input').fill('100')
  await next(page)
  await expect(page.getByText(steps.brands)).toBeVisible()
  for (let i = 0; i < 4; i++) await next(page)
  await page.getByTestId('step-build').click()
  const failed = page.getByTestId('interview-failed')
  await expect(failed).toBeVisible({ timeout: 95_000 })
  await expect(failed).toContainText(t.interview.failed)
  // Each failed check by name, with what was found and what it needs, and the budget's shortfall.
  const failures = failed.getByTestId('interview-failure')
  await expect(failures).toHaveCount(3)
  await expect(failures.first()).toContainText(t.checks.memory_generation.name)
  await expect(failures.first()).toContainText('DDR4')
  await expect(failures.first()).toContainText('DDR5')
  await expect(failures.nth(1)).toContainText(t.interview.failure.displayOutput)
  await expect(failures.nth(2).getByTestId('interview-short')).toContainText(/[۰-۹]/)
  await expect(page.getByTestId('interview-short')).toHaveCount(1)
  await expect(failed.getByTestId('interview-problem')).toContainText(problem)
  await fitsViewport(page)
})

test('a cheaper shop found later is shown as cheaper and can be switched to', async ({ page }) => {
  const now = new Date().toISOString()
  const offer = { shop: 'digikala', listingId: '570', title: 'منبع تغذیه تسکو TP 570N', url: 'https://www.digikala.com/product/dkp-570/', priceTomans: 6_570_300, inStock: true, fetchedAt: now, checkedAt: now }
  const other = { ...offer, shop: 'technolife', listingId: 'TLP-570', url: 'https://www.technolife.com/product-570', priceTomans: 5_200_000 }
  const review = (totalTomans: number) => ({ totalTomans, missingPrices: 0, prices: { manualTomans: 0, manualCount: 0, shops: {} }, checks: [] })
  await page.route('**/api/interview/suggest', route => route.fulfill({ json: {
    selections: [{ category: 'power', customName: offer.title, specs: { wattage: 570 }, priceTomans: offer.priceTomans, offer, offerToken: 'old' }],
    slots: ['power'], why: {}, alternatives: {}, otherOffers: { 'digikala:570': [other] },
    review: review(6_570_300), totalTomans: 6_570_300, budgetTomans: 70_000_000, shortTomans: 0, passing: true, tips: [],
  } }))
  await page.route('**/api/prices/quote', route => route.fulfill({ json: { quotes: [{ ref: 'technolife:TLP-570', offer: other, token: 'new' }], failed: [] } }))
  let reviewed: { selections?: { offerToken?: string }[] } = {}
  await page.route('**/api/compatibility', route => { reviewed = route.request().postDataJSON(); return route.fulfill({ json: review(5_200_000) }) })
  await walkToBuild(page)
  const part = page.getByTestId('interview-part-power')
  const offers = part.getByTestId('interview-offers')
  await expect(offers).toContainText('ارزان‌تر')
  await expect(offers).not.toContainText(t.interview.samePrice)
  await expect(part.getByTestId('cheapest-offer')).toHaveCount(0)
  await fitsViewport(page)
  await part.getByTestId('interview-switch-shop').click()
  await expect(part.getByTestId('interview-price-source')).toContainText(fa.shops.technolife)
  await expect(part.locator('.interview-part-meta .money')).toContainText('۵٬۲۰۰٬۰۰۰')
  await expect(page.locator('#interview-title')).toContainText('۵٬۲۰۰٬۰۰۰')
  await expect(offers).toContainText('گران‌تر')
  await expect(part.getByTestId('cheapest-offer')).toBeVisible()
  await expect(part.getByTestId('interview-switch-shop')).toHaveCount(0)
  expect(reviewed.selections?.[0].offerToken).toBe('new')
})

test('an over-budget build reports the shortfall', async ({ page }) => {
  await openInterview(page)
  await choose(page, steps.use.office)
  await next(page)
  await page.getByTestId('step-budget-input').fill('10')
  await next(page)
  await expect(page.getByText(steps.brands)).toBeVisible()
  for (let i = 0; i < 4; i++) await next(page) // brands, memory (16 GB as 2 × 8 GB), storage, makers
  await expect(page.getByText(steps.priorities)).toBeVisible()
  await page.getByTestId('step-build').click()
  // 10 million cannot cover the cheapest parts: the visitor is told first.
  await expect(page.getByTestId('interview-budget-short')).toContainText(/[0-9۰-۹]/, { timeout: 95_000 })
  await expect(page.getByTestId('interview-result')).toHaveCount(0)
  await fitsViewport(page)
  await page.getByTestId('step-build-anyway').click()
  await expect(page.getByTestId('interview-result')).toBeVisible({ timeout: 95_000 })
  const short = page.getByTestId('interview-short')
  await expect(short).toBeVisible()
  await expect(short).toContainText(/[0-9۰-۹]/)
  await expect(page.getByTestId('interview-part-graphics')).toHaveCount(0)
  // Two single 8 GB sticks are cheaper than a 2 × 8 GB kit, so memory counts two.
  await expect(page.getByTestId('interview-part-memory').getByTestId('interview-quantity')).toHaveText(t.summary.times.replace('{{n}}', '۲'))
  await fitsViewport(page)
  await page.getByTestId('interview-use').click()
  await expect(page.getByRole('heading', { name: t.builder.reviewStep })).toBeVisible()
  await expect(page.locator('.review-dk')).toHaveCount(requiredCategories.length - 1)
})

test('excluded brands are sent with the answers', async ({ page }) => {
  let sent: { excludedBrands?: unknown; boardBrand?: string } = {}
  await page.route('**/api/interview/suggest', route => { sent = route.request().postDataJSON().answers; return route.abort() })
  await openInterview(page)
  await choose(page, steps.use.office)
  await next(page)
  await choose(page, t.interview.tiers.economy)
  await next(page) // budget → brands
  const board = page.getByTestId('step-group-motherboard-brand')
  await board.getByTestId('step-brand-mode-except').click()
  await board.getByTestId('step-option').filter({ hasText: 'MSI' }).click()
  await fitsViewport(page)
  for (let i = 0; i < 4; i++) await next(page) // brands, memory, storage, makers
  await page.getByTestId('step-build').click()
  await expect.poll(() => sent.excludedBrands).toEqual({ motherboard: ['msi'] })
  expect(sent.boardBrand).toBe('')
})

test('interview is hidden when AI is off', async ({ page }) => {
  await page.route('**/api/features', route => route.fulfill({ json: { shops: ['digikala'], aiSpecs: true, interview: false } }))
  await page.goto('/builder')
  await expect(page.getByRole('heading', { name: t.builder.startTitle })).toBeVisible()
  await expect(page.getByRole('button', { name: t.builder.startEmpty })).toBeVisible()
  await expect(page.getByTestId('interview-start')).toHaveCount(0)
})

async function walkToBuild(page: Page, options: { note?: string; motherboard?: string } = {}) {
  await openInterview(page)
  await choose(page, steps.use.gaming)
  await next(page)
  await next(page) // 1080p is chosen by default
  await choose(page, t.interview.tiers.economy)
  await next(page) // budget → brands
  if (options.motherboard) {
    await page.getByTestId('step-group-motherboard-brand').getByTestId('step-option').filter({ hasText: options.motherboard }).click()
  }
  for (let i = 0; i < 4; i++) await next(page) // brands, memory, storage, makers
  if (options.note) await page.getByTestId('step-note').fill(options.note)
  await page.getByTestId('step-build').click()
}

test('the agent finds a compatible motherboard and reuses the stored web spec', async ({ page, request }) => {
  const statsUrl = `${fakeRelay}/openai/_stats?scope=interview`
  const before = await request.get(statsUrl)
  await expect(before).toBeOK()
  const previous = await before.json()
  const suggestion = page.waitForResponse(response => response.url().endsWith('/api/interview/suggest'))
  await walkToBuild(page, { note: 'agent-repair-fixture', motherboard: 'MSI' })
  expect(await (await suggestion).json()).toMatchObject({ passing: true })
  await expect(page.getByTestId('interview-result')).toBeVisible({ timeout: 95_000 })
  await expect(page.getByTestId('interview-part-motherboard')).toContainText('PRO B650M-P')
  await expect(page.getByTestId('interview-part-graphics').getByTestId('spec-source-link')).toHaveAttribute('href', graphicsSource)
  await expect(page.getByTestId('interview-short')).toHaveCount(0)

  const after = await request.get(statsUrl)
  await expect(after).toBeOK()
  const stats = await after.json()
  expect(stats.agentTurns - previous.agentTurns).toBe(3)
  expect(stats.mismatchChecks - previous.mismatchChecks).toBe(1)
  expect(stats.completedSearches - previous.completedSearches).toBe(1)
  expect(stats.webReads).toBe(previous.webReads)
  expect(stats.specReads.graphics).toBe(previous.specReads.graphics)
})

for (const [status, code, message] of [
  [403, 'invalid_origin', t.errors.invalid_origin],
  [503, 'ai_slow', t.interview.aiSlow],
  [422, 'brand_unavailable', t.interview.brandUnavailable],
  [422, 'choice_unavailable', t.interview.choiceUnavailable],
  [422, 'no_compatible_build', t.interview.noCompatible],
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
  await choose(page, t.interview.tiers.economy)
  await next(page)
  await expect(page.getByTestId('step-group-gpu').getByTestId('step-option').filter({ hasText: 'Nvidia' })).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText(steps.aiReason)).toBeVisible()
  await fitsViewport(page)
})

test('the steps still work when Digikala choices fail to load', async ({ page }) => {
  await page.route('**/api/interview/options*', route => route.fulfill({ status: 502, json: { error: 'unavailable' } }))
  await openInterview(page)
  await choose(page, steps.use.mixed)
  await next(page)
  await choose(page, t.interview.tiers.economy)
  await next(page)
  await expect(page.getByTestId('step-choices-failed')).toBeVisible()
  await expect(page.getByTestId('step-group-motherboard-brand').getByTestId('step-option')).toHaveCount(1)
  await next(page)
  await choose(page, steps.gb.replace('{{n}}', '۶۴'))
  await expect(page.getByTestId('step-group-memory-layout').getByTestId('step-option')).toHaveCount(3)
  await next(page)
  await choose(page, steps.storageLayout.ssd_hdd)
  await expect(page.getByTestId('step-no-sizes')).toHaveCount(2)
  await next(page)
  await next(page)
  await expect(page.getByTestId('step-build')).toBeEnabled()
})
