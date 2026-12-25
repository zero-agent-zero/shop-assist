import { expect, test, type Page } from '@playwright/test'
import en from '../src/i18n/locales/en.json' with { type: 'json' }
import fa from '../src/i18n/locales/fa.json' with { type: 'json' }

// The fake shops sell washing machines and refrigerators only (cmd/fake-shops/appliances.go).
const t = fa.homeSet
const iv = t.interview
const toman = (amount: number) => fa.common.toman.replace('{{amount}}', new Intl.NumberFormat('fa-IR').format(amount))
const randomPhone = () => '0914' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0')
const appliance = (page: Page, model: string) => page.getByTestId('appliance').filter({ hasText: model })

async function fitsViewport(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(page.viewportSize()!.width)
}

async function signIn(page: Page, phone: string) {
  await page.getByLabel(fa.signin.phone).fill(phone)
  await page.getByRole('button', { name: fa.signin.getCode }).click()
  await page.getByLabel(fa.signin.code).fill((await page.getByTestId('staging-code').textContent())!.trim())
  await page.getByRole('button', { name: fa.signin.verify }).click()
}

async function addWasher(page: Page, model: string) {
  await page.goto('/appliances/washer')
  await appliance(page, model).getByTestId('add-to-set').click()
  await expect(appliance(page, model).getByTestId('add-to-set')).toHaveAttribute('aria-pressed', 'true')
}

/** Answers up to the budget, wanting only the given appliances. */
async function answerHome(page: Page, wants: Record<string, 'must' | 'nice'>) {
  await page.goto('/appliances/set/interview')
  await expect(page.getByTestId('step-next')).toBeDisabled()
  await page.getByRole('button', { name: iv.peopleOf.couple }).click()
  await page.getByRole('button', { name: iv.areaOf.medium }).click()
  await page.getByTestId('step-next').click()
  for (const row of await page.locator('.need-list li').all()) {
    const kind = (await row.getAttribute('data-testid'))!.slice('need-'.length)
    await row.locator(`[data-want="${wants[kind] ?? 'skip'}"]`).click()
  }
  await page.getByTestId('step-next').click()
}

async function budget(page: Page, millions: string) {
  await page.getByTestId('step-budget-input').fill(millions)
  await page.getByTestId('step-next').click()
}

test.beforeEach(async ({ page }) => { await page.setViewportSize({ width: 390, height: 844 }) })

test('a set is chosen by hand and shows its total, budget, purchases and what is missing', async ({ page }) => {
  await page.goto('/appliances')
  await page.getByTestId('set-door').getByRole('link', { name: t.doorOwn }).click()
  await expect(page.getByTestId('set-empty')).toBeVisible()
  await page.getByTestId('missing-washer').click()
  await expect(page).toHaveURL('/appliances/washer')
  // The cheapest shop's price goes in.
  await appliance(page, 'LM9120W').getByTestId('add-to-set').click()
  await expect(page.getByTestId('set-current')).toContainText('LM9120W')
  await page.getByTestId('see-set').click()

  const washer = page.getByTestId('set-washer')
  await expect(washer).toContainText(toman(115_000_000))
  await expect(washer.getByTestId('buy-link')).toHaveAttribute('href', /product-60000001/)
  await expect(page.getByTestId('missing-washer')).toHaveCount(0)
  await expect(page.getByTestId('missing-stove')).toBeVisible()

  await page.getByLabel(t.budget).fill('۲۰۰٬۰۰۰٬۰۰۰')
  await expect(page.getByTestId('set-budget-left')).toHaveText(t.budgetLeft.replace('{{amount}}', toman(85_000_000)))

  const form = page.getByTestId('own-form')
  await form.getByLabel(t.ownName, { exact: true }).fill('فرش ۱۲ متری')
  await form.getByLabel(t.ownPrice).fill('50000000')
  await form.getByRole('button', { name: t.ownAdd }).click()
  await page.getByTestId('set-own-item').getByLabel(t.quantity).selectOption('2')
  await expect(page.getByTestId('set-total')).toHaveText(toman(215_000_000))
  await expect(page.getByTestId('set-budget-left')).toHaveText(t.budgetOver.replace('{{amount}}', toman(15_000_000)))

  await washer.getByLabel(t.bought).check()
  await expect(page.getByTestId('set-bought')).toHaveText(toman(115_000_000))
  await expect(page.getByTestId('set-left')).toHaveText(toman(100_000_000))
  await fitsViewport(page)

  // It is still there after a reload, and home leads back to it.
  await page.reload()
  await expect(page.getByTestId('set-total')).toHaveText(toman(215_000_000))
  await expect(washer.getByLabel(t.bought)).toBeChecked()
  await page.goto('/')
  await page.getByTestId('set-door').getByRole('link', { name: t.doorOpen }).click()
  await page.getByTestId('set-own-item').getByRole('button', { name: /فرش/ }).click()
  await expect(page.getByTestId('set-total')).toHaveText(toman(115_000_000))
})

test('another model of the same appliance takes the first one\'s place, also from the comparison', async ({ page }) => {
  await addWasher(page, 'LM9120W')
  const bosch = appliance(page, 'WAN24200ME').getByTestId('add-to-set')
  await expect(bosch).toHaveText(t.replace)
  await bosch.click()
  await expect(appliance(page, 'LM9120W').getByTestId('add-to-set')).toHaveAttribute('aria-pressed', 'false')
  await page.goto('/appliances/compare?kind=washer&ref=digikala:60000001&ref=digikala:60000002')
  const table = page.getByTestId('compare-table')
  await expect(table.getByTestId('add-to-set').nth(1)).toHaveAttribute('aria-pressed', 'true')
  await table.getByTestId('add-to-set').first().click()
  await page.goto('/appliances/set')
  await expect(page.getByTestId('set-washer')).toHaveCount(1)
  await expect(page.getByTestId('set-washer')).toContainText('9120')
})

test('signing in saves the set to the account, and signing out takes it off the browser', async ({ page, browser }) => {
  await addWasher(page, 'LM9120W')
  // A guest's lists hold the set kept in the browser, next to the invitation to sign in.
  await page.goto('/profile')
  await expect(page.getByRole('heading', { name: fa.profile.guestTitle })).toBeVisible()
  await expect(page.getByTestId('saved-home')).toContainText(toman(115_000_000))
  await expect(page.getByTestId('saved-home')).toContainText(fa.profile.browserOnly)
  await page.getByTestId('profile-set').click()
  await page.getByTestId('set-save').getByRole('button', { name: t.saveCta }).click()
  await signIn(page, randomPhone())
  await expect(page.getByTestId('set-sync')).toHaveAttribute('data-state', 'saved')
  await page.getByLabel(t.budget).fill('300000000')
  await expect(page.getByTestId('set-sync')).toHaveAttribute('data-state', 'saving')
  await expect(page.getByTestId('set-sync')).toHaveAttribute('data-state', 'saved')

  // Another device sees it, and what it changes comes back here.
  // (A second code for one number has to wait a minute, so it takes over the session.)
  const { cookies } = await page.context().storageState()
  const other = await (await browser.newContext({ storageState: { cookies, origins: [] } })).newPage()
  await other.goto('/profile')
  // One section for each category, also for one with nothing saved yet.
  await expect(other.getByTestId('saved-pc').getByRole('link', { name: fa.profile.emptyCta })).toBeVisible()
  await expect(other.getByTestId('saved-home')).not.toContainText(fa.profile.browserOnly)
  await other.getByTestId('profile-set').click()
  await expect(other.getByLabel(t.budget)).toHaveValue('300000000')
  await other.getByTestId('set-washer').getByLabel(t.bought).check()
  await expect(other.getByTestId('set-sync')).toHaveAttribute('data-state', 'saving')
  await expect(other.getByTestId('set-sync')).toHaveAttribute('data-state', 'saved')
  await other.context().close()

  // This page still has the old copy: its change is not written over the other's.
  await page.getByTestId('set-washer').getByLabel(t.quantity).selectOption('3')
  await expect(page.getByTestId('set-choose')).toBeVisible()
  await page.getByRole('button', { name: t.chooseAccount.replace('{{count}}', '۱') }).click()
  await expect(page.getByTestId('set-washer').getByLabel(t.bought)).toBeChecked()
  await expect(page.getByTestId('set-washer').getByLabel(t.quantity)).toHaveValue('1')

  await page.goto('/profile')
  await page.getByRole('button', { name: fa.profile.signOut }).click()
  await expect(page).toHaveURL('/signin')
  await page.goto('/appliances/set')
  await expect(page.getByTestId('set-empty')).toBeVisible()
})

test('several named lists hold their own appliances, and can be renamed, copied and deleted', async ({ page }) => {
  const total = page.getByTestId('set-total')
  const picker = page.getByTestId('list-select')
  await addWasher(page, 'LM9120W')
  await expect(picker).toHaveCount(0) // one list: nothing to choose between
  await page.goto('/appliances/set')
  await page.getByRole('button', { name: t.newList }).click()
  await page.getByLabel(t.listName).fill('خانهٔ مامان')
  await page.getByRole('button', { name: t.createList }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('خانهٔ مامان')
  await expect(page.getByTestId('set-empty')).toBeVisible()

  // The open list takes what is added, and the other one keeps its own model.
  await page.goto('/appliances/washer')
  await expect(picker.locator('option:checked')).toHaveText('خانهٔ مامان')
  await expect(appliance(page, 'LM9120W').getByTestId('add-to-set')).toHaveAttribute('aria-pressed', 'false')
  await appliance(page, 'WAN24200ME').getByTestId('add-to-set').click()
  await fitsViewport(page)
  await page.goto('/appliances/set')
  await expect(total).toHaveText(toman(200_000_000))
  await picker.selectOption({ label: t.title })
  await expect(total).toHaveText(toman(115_000_000))
  await expect(page.getByTestId('set-washer')).toHaveCount(1)
  await page.getByRole('button', { name: t.rename }).click()
  await page.getByLabel(t.listName).fill('خانهٔ خودمان')
  await page.getByRole('button', { name: t.saveName }).click()
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('خانهٔ خودمان')
  await fitsViewport(page)

  await page.goto('/profile')
  const cards = page.getByTestId('home-list')
  await expect(cards).toHaveCount(2)
  const mum = cards.filter({ hasText: 'خانهٔ مامان' })
  await expect(mum).toContainText(toman(200_000_000))
  await mum.getByRole('button', { name: fa.profile.duplicate }).click()
  await expect(cards).toHaveCount(3)
  const copy = cards.filter({ hasText: fa.profile.duplicateName.replace('{{name}}', 'خانهٔ مامان') })
  await copy.getByRole('button', { name: /حذف/ }).click()
  await copy.getByRole('button', { name: fa.profile.deleteConfirm }).click()
  await expect(cards).toHaveCount(2)
  await fitsViewport(page)
  await mum.getByTestId('profile-set').click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('خانهٔ مامان')
  await expect(total).toHaveText(toman(200_000_000))
})

test('lists made before signing in join the account\'s, and a deleted one goes everywhere', async ({ page, browser, baseURL }) => {
  await addWasher(page, 'LM9120W')
  await page.goto('/appliances/set')
  await page.getByTestId('set-save').getByRole('button', { name: t.saveCta }).click()
  await signIn(page, randomPhone())
  await expect(page.getByTestId('set-sync')).toHaveAttribute('data-state', 'saved')

  // Another device has a list of its own from before.
  const context = await browser.newContext()
  const other = await context.newPage()
  await other.goto('/profile')
  await other.goto('/appliances/set')
  await other.getByRole('button', { name: t.newList }).click()
  await other.getByLabel(t.listName).fill('ویلا')
  await other.getByRole('button', { name: t.createList }).click()
  await context.addCookies((await page.context().storageState()).cookies)
  await other.goto('/profile')
  const theirs = other.getByTestId('home-list')
  await expect(theirs).toHaveCount(2)

  const mine = page.getByTestId('home-list')
  await expect(async () => {
    await page.goto('/profile')
    await expect(mine).toHaveCount(2, { timeout: 2000 })
  }).toPass()
  await mine.filter({ hasText: 'ویلا' }).getByRole('button', { name: /حذف/ }).click()
  const deleted = page.waitForResponse(response => response.request().method() === 'DELETE' && response.url().includes('/api/home-sets/'))
  await page.getByRole('button', { name: fa.profile.deleteConfirm }).click()
  expect((await deleted).status()).toBe(204)
  await other.reload()
  await expect(theirs).toHaveCount(1)
  await expect(theirs).toContainText(toman(115_000_000))

  // The account holds 20 lists and says so for one more.
  const put = (n: number) => page.request.put(`/api/home-sets/${String(n).padStart(24, '0')}`, {
    headers: { Origin: baseURL! }, data: { name: `لیست ${n}`, budgetTomans: null, items: [], revision: 0 },
  })
  for (let n = 1; n <= 19; n++) expect((await put(n)).status()).toBe(200)
  const full = await put(20)
  expect(full.status()).toBe(409)
  expect(await full.json()).toEqual({ error: 'set_limit' })
  await page.reload()
  await expect(mine).toHaveCount(20)
  await expect(page.getByTestId('saved-home').getByRole('button', { name: t.newList })).toBeDisabled()
  await context.close()
})

test('the interview asks about the home and fills the set with the AI\'s picks', async ({ page }) => {
  await answerHome(page, { washer: 'must', refrigerator: 'must', tv: 'nice' })
  // Only what is wanted is asked about.
  await expect(page.getByTestId('step-screen')).toBeVisible()
  await expect(page.getByTestId('step-cooling')).toHaveCount(0)
  await page.getByTestId('screen-large').click()
  await page.getByTestId('step-next').click()
  await expect(page.getByTestId('step-levels').getByRole('button')).toHaveCount(3)
  await page.getByTestId('level-economy').click()
  await expect(page.getByTestId('level-economy')).toHaveAttribute('aria-pressed', 'true')
  await page.getByTestId('step-budget-input').fill('9000')
  await expect(page.getByTestId('budget-level')).toContainText(t.interview.level.premium)
  await budget(page, '۴۰۰')
  await page.getByRole('button', { name: iv.priority.service }).click()
  await fitsViewport(page)
  await page.getByTestId('step-build').click()

  const result = page.getByTestId('set-result')
  await expect(result).toBeVisible({ timeout: 30_000 })
  // The second candidate of each, and never the refrigerator at 9 million.
  await expect(result.getByTestId('pick-refrigerator')).toContainText('D4BF-1024')
  await expect(result.getByTestId('pick-washer')).toContainText('WAN24200ME')
  await expect(result).not.toContainText('MINI-1000')
  await expect(result.getByTestId('set-left-out')).toContainText(fa.appliances.kinds.tv.name)
  await expect(result.getByTestId('set-result-left')).toHaveText(iv.resultLeft.replace('{{amount}}', toman(60_000_000)))
  await fitsViewport(page)

  // A cheaper washing machine instead.
  await result.getByTestId('pick-washer').getByTestId('set-alternative').first().click()
  await expect(result.getByTestId('pick-washer')).toContainText('LM-9120W')
  await page.getByTestId('set-use').click()
  await expect(page).toHaveURL('/appliances/set')
  await expect(page.getByTestId('set-refrigerator')).toContainText('به خانه‌ات می‌خورد')
  await expect(page.getByTestId('set-total')).toHaveText(toman(260_000_000))
  await expect(page.getByLabel(t.budget)).toHaveValue('400000000')

  // Going on for the rest: what is chosen is not asked for again, and its cost is told apart.
  await page.getByTestId('set-interview').click()
  await page.getByRole('button', { name: iv.peopleOf.couple }).click()
  await page.getByRole('button', { name: iv.areaOf.small }).click()
  await page.getByTestId('step-next').click()
  await expect(page.getByTestId('need-washer')).toContainText(iv.already)
  await expect(page.getByTestId('need-washer').locator('[data-want="skip"]')).toHaveAttribute('aria-pressed', 'true')
  await page.getByTestId('step-next').click()
  await page.getByTestId('step-next').click()
  await expect(page.getByTestId('step-budget-input')).toHaveValue('140')
  await expect(page.locator('.interview-steps')).toContainText(toman(260_000_000))
})

test('a brand can be chosen for one appliance, and the pick keeps to it', async ({ page }) => {
  await answerHome(page, { washer: 'must', refrigerator: 'must' })
  await budget(page, '500')
  const washer = page.getByTestId('brand-washer')
  await expect(washer.locator('summary')).toContainText(fa.interview.steps.noPreference)
  await washer.locator('summary').click()
  await expect(washer.getByTestId('step-option').filter({ hasText: 'دوو' })).toBeVisible()
  await washer.getByTestId('step-option').filter({ hasText: 'بوش' }).click()
  await expect(washer.locator('summary')).toContainText('بوش')
  await fitsViewport(page)
  const request = page.waitForRequest('**/api/home-set/suggest')
  await page.getByTestId('step-build').click()
  expect((await request).postDataJSON().answers.brands).toEqual({ washer: 'bosch' })
  await expect(page.getByTestId('pick-washer')).toContainText('WAN24200ME', { timeout: 30_000 })
  await expect(page.getByTestId('pick-washer').getByTestId('set-alternative')).toHaveCount(0) // no other Bosch
  await expect(page.getByTestId('pick-refrigerator')).toBeVisible()
})

test('suggested prices that do not load say so and come back on a retry', async ({ page }) => {
  await page.route('**/api/home-set/plan', route => route.fulfill({ status: 404, body: '404 page not found' }), { times: 1 })
  await answerHome(page, { washer: 'must' })
  const failed = page.getByTestId('guide-failed')
  await expect(failed).toContainText(iv.guideFailed)
  await failed.getByRole('button').click()
  await expect(page.getByTestId('step-levels').getByRole('button')).toHaveCount(3)
  await expect(failed).toBeHidden()
})

test('a budget the musts do not fit in says the least, and leads back to it', async ({ page }) => {
  await answerHome(page, { washer: 'must', refrigerator: 'must' })
  await budget(page, '100')
  await page.getByTestId('step-build').click()
  const short = page.getByTestId('set-budget-short')
  await expect(short).toContainText(toman(230_000_000), { timeout: 30_000 })
  await short.getByRole('button', { name: iv.shortFix }).click()
  await expect(page.getByTestId('step-budget-input')).toHaveValue('100')
})

test('picks made without the AI are said to be, and a failure can be tried again', async ({ page }) => {
  let fail = true
  await page.route('**/api/home-set/suggest', route => fail ? route.fulfill({ status: 502, json: { error: 'shop_unavailable' } }) : route.fulfill({ json: {
    items: [{ kind: 'washer', choice: 'medium', must: true, alternatives: [], product: { ref: 'digikala:1', title: 'LM-1', cheapestTomans: 90_000_000,
      offers: [{ ref: 'digikala:1', shop: 'digikala', title: 'LM-1', url: 'https://example.com/', priceTomans: 90_000_000, inStock: true }] } }],
    leftOut: [{ kind: 'dishwasher', reason: 'budget' }], totalTomans: 90_000_000, budgetTomans: 100_000_000, byRules: true,
  } }))
  await answerHome(page, { washer: 'must', dishwasher: 'nice' })
  await budget(page, '100')
  await page.getByTestId('step-build').click()
  await expect(page.getByTestId('interview-error')).toHaveText(fa.appliances.unavailable)
  fail = false
  await page.getByTestId('step-build').click()
  await expect(page.getByTestId('set-by-rules')).toContainText(iv.byRules)
  await expect(page.getByTestId('set-left-out')).toContainText(iv.leftBudget)
})

test('old prices are read again, what changed is told, and a bought item keeps its price', async ({ page }) => {
  const line = (kind: string, id: string, bought: boolean) => ({ id, kind, name: kind, ref: `digikala:${id}`, url: 'https://example.com/', priceTomans: 100_000_000, checkedAt: '2026-12-01T00:00:00Z', quantity: 1, bought })
  await page.addInitScript(items => localStorage.setItem('shop-assist:home-set', JSON.stringify({ budgetTomans: null, items })),
    [line('washer', '1', false), line('refrigerator', '2', true), line('tv', '3', false)])
  let asked = ''
  await page.route('**/api/appliances/prices?*', route => {
    asked = decodeURIComponent(route.request().url())
    return route.fulfill({ json: { prices: [{ ref: 'digikala:1', priceTomans: 120_000_000, inStock: true }, { ref: 'digikala:3', priceTomans: null, inStock: false }], failed: [] } })
  })
  await page.goto('/appliances/set')
  await expect(page.getByTestId('set-washer').getByTestId('set-was')).toHaveText(t.was.replace('{{amount}}', toman(100_000_000)))
  await expect(page.getByTestId('set-tv')).toContainText(t.soldOut)
  await expect(page.getByTestId('set-total')).toHaveText(toman(320_000_000))
  expect(asked).not.toContain('digikala:2')
})

for (const [locale, copy] of [['fa', fa], ['en', en]] as const) {
  test(`the set's pages fit every width in ${locale}`, async ({ page }) => {
    await page.addInitScript(([locale, items]) => {
      localStorage.setItem('shop-assist:locale', locale as string)
      localStorage.setItem('shop-assist:home-set', JSON.stringify({ budgetTomans: 1, items }))
    }, [locale, [{ id: '1', kind: 'washer', name: 'ماشین لباسشویی 9 کیلوگرم اتوماتیک دوو مدل LM-9120W', ref: 'digikala:60000001', url: 'https://example.com/',
      priceTomans: 120_000_000, checkedAt: new Date().toISOString(), quantity: 2, bought: false }, { id: '2', name: 'x'.repeat(80), priceTomans: 1, quantity: 1, bought: false }]] as const)
    for (const width of [360, 768, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await page.goto('/appliances/set')
      await expect(page.getByRole('heading', { level: 1 })).toHaveText(copy.homeSet.title)
      await expect(page.getByTestId('set-washer')).toBeVisible()
      await fitsViewport(page)
      await page.goto('/appliances')
      await expect(page.getByTestId('set-door')).toBeVisible()
      await fitsViewport(page)
      await page.goto('/appliances/set/interview')
      await page.getByRole('button', { name: copy.homeSet.interview.peopleOf.large }).click()
      await page.getByRole('button', { name: copy.homeSet.interview.areaOf.large }).click()
      for (const reached of ['need-stove', 'step-stove', 'level-balanced', 'step-origin']) {
        await fitsViewport(page)
        await page.getByTestId('step-next').click()
        await expect(page.getByTestId(reached)).toBeVisible()
        if (reached === 'level-balanced') await page.getByTestId(reached).click()
      }
      await fitsViewport(page)
    }
  })
}
