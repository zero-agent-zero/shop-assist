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

async function signIn(page: Page, phone: string, copy: typeof en = t) {
  await page.getByLabel(copy.signin.phone).fill(phone)
  await page.getByRole('button', { name: copy.signin.getCode }).click()
  const staging = page.getByTestId('staging-code')
  await expect(staging).toBeVisible()
  await page.getByLabel(copy.signin.code).fill((await staging.textContent())!.trim())
  await page.getByRole('button', { name: copy.signin.verify }).click()
}

async function closeFinder(page: Page, copy: typeof en = t) {
  await page.locator('.step-panel').waitFor()
  const finder = page.getByTestId('digikala-picker')
  if (await finder.isVisible()) await finder.getByRole('button', { name: copy.common.close }).click()
}

async function addCustom(page: Page, name: string, copy: typeof en = t) {
  await closeFinder(page, copy)
  const box = page.getByTestId('custom-box')
  await box.getByRole('button', { name: copy.builder.custom.toggle }).click()
  await box.getByLabel(copy.builder.custom.name).fill(name)
  await box.getByRole('button', { name: copy.builder.custom.add, exact: true }).click()
  await expect(page.getByTestId('selected-part')).toContainText(name)
}

/** The chosen custom part's form; it is folded unless its specs could not be read. */
async function openEdit(page: Page) {
  const form = page.getByTestId('edit-part')
  if (!await form.isVisible()) await page.getByTestId('edit-toggle').click()
  return form
}

for (const [locale, copy, dir] of [['fa', fa, 'rtl'], ['en', en, 'ltr']] as const) {
  for (const width of [360, 375, 390, 768, 1440]) {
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
        ['/appliances', copy.appliances.title],
        ['/appliances/washer', copy.appliances.kinds.washer.name],
        ['/appliances/compare?kind=washer&ref=digikala:60000001&ref=digikala:60000002', copy.appliances.compareTitle],
        ['/no-such-page', copy.notFound.title],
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

test('a part chosen before its specs were read gets them from the catalog', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.route('**/api/catalog', route => route.fulfill({ json: [
    { id: 'p-7', partId: 7, category: 'cpu', manufacturer: '', model: 'AMD Ryzen 5 7600', sourceUrl: 'https://www.amd.com/ryzen-5-7600',
      specs: { socket: 'AM5', powerWatts: 88 }, fieldSources: { socket: 'web', powerWatts: 'web' } },
  ] }))
  // Saved by an older visit, when the part had no specs yet; the user typed nothing.
  await page.addInitScript(() => localStorage.setItem('shop-assist:draft:v4', JSON.stringify({ name: '', budget: '', parts: {
    cpu: { source: 'custom', name: 'AMD Ryzen 5 7600', storedPartId: 'p-7', specs: {}, price: '' } } })))
  const checked = page.waitForRequest(request => request.url().includes('/api/compatibility') &&
    request.postDataJSON().selections.some((s: { category: string; specs: { socket?: string } }) => s.category === 'cpu' && s.specs.socket === 'AM5'))
  await page.goto('/builder')
  await checked
  await page.locator('.rail-step').nth(2).click()
  await expect(page.getByTestId('part-specs')).toContainText('AM5')
})

test('a conflict shows on the part card and in the checks', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.route('**/api/catalog', route => route.fulfill({ json: [
    { id: 'stored-board', category: 'motherboard', manufacturer: 'ASRock', model: 'B650M Pro RS', specs: { socket: 'AM5' } },
    { id: 'stored-cpu', category: 'cpu', manufacturer: 'Intel', model: 'Core i5-14400F', specs: { socket: 'LGA1700' } },
  ] }))
  await page.route('**/api/suggestions', route => {
    const { category, selections } = route.request().postDataJSON()
    const am5 = selections.some((selection: { category: string; specs: { socket?: string } }) =>
      selection.category === 'motherboard' && selection.specs.socket === 'AM5')
    return route.fulfill({ json: category === 'cpu' && am5 ? [{ partId: 'stored-cpu', status: 'mismatch', checks: [] }] : [] })
  })
  await page.goto('/builder')
  await page.getByRole('button', { name: t.builder.startEmpty }).click()
  await closeFinder(page)
  const rail = page.locator('.rail-step')
  await rail.nth(1).click()
  await page.locator('.part-option', { hasText: 'B650M Pro RS' }).click()
  await rail.nth(2).click()
  await expect(page.locator('.part-option', { hasText: 'Core i5-14400F' })).toContainText(t.builder.fit.mismatch)
  await page.locator('.part-option', { hasText: 'Core i5-14400F' }).click()
  await expect(page.locator('.check-headline')).toHaveText(t.checks.conflicts_one.replace('{{count}}', '۱'))
  await expect(page.locator('.slot-cpu.is-conflict')).toBeVisible()
})

test('a guest build becomes a saved, shared build', async ({ page, browser }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/builder?start=1')
  await closeFinder(page)
  await page.locator('.rail-step').nth(2).click()
  await addCustom(page, 'Ryzen 5 7600')
  await page.locator('.rail-step.is-review').click()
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

// Digikala answers from cmd/fake-shops, which serves the client's fixtures: every search returns
// the Ryzen 5 7600 (105,000,000 rials, in stock) and an unpriced, out-of-stock 7600X; product 999 fails.
test('price a part from Digikala, update it and see the split total', async ({ page, baseURL }) => {
  const dk = en.builder.price
  const toman = (amount: number) => en.common.toman.replace('{{amount}}', new Intl.NumberFormat('en-US').format(amount))
  const fetchedPrefix = dk.fetchedAt.split('{{date}}')[0]
  const fixturePrice = 10_500_000
  await page.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
  await page.setViewportSize({ width: 1440, height: 1000 })

  async function pickFromDigikala(model: string) {
    // Choosing Digikala for a part with no product opens the search right away.
    await page.getByTestId('price-source-digikala').click()
    const picker = page.getByTestId('digikala-picker')
    await expect(picker.getByRole('searchbox')).toHaveValue(model)
    const results = picker.getByTestId('digikala-result')
    await expect(results).toHaveCount(2)
    await expect(results.nth(1).getByTestId('pick-offer')).toBeDisabled()
    await results.first().getByTestId('pick-offer').click()
    await expect(picker).toHaveCount(0)
    const card = page.getByTestId('digikala-card')
    await expect(card).toContainText(toman(fixturePrice))
    await expect(card).toContainText(fetchedPrefix)
  }

  // An empty build with a CPU priced from Digikala and a case priced by hand.
  await page.goto('/builder')
  await page.getByRole('button', { name: en.builder.startEmpty }).click()
  await closeFinder(page, en)
  const rail = page.locator('.rail-step')
  await rail.nth(2).click()
  await addCustom(page, 'AMD Ryzen 5 7600', en)
  await pickFromDigikala('AMD Ryzen 5 7600')
  await rail.nth(0).click()
  await addCustom(page, 'H5 Flow', en)
  await page.locator('#case-price').fill('3000000')

  // Review splits the total by source.
  await page.locator('.rail-step.is-review').click()
  await expect(page.getByRole('heading', { name: en.builder.reviewStep })).toBeVisible()
  const digikalaSubtotal = page.getByTestId('subtotal-digikala')
  const manualSubtotal = page.getByTestId('subtotal-manual')
  const total = page.locator('.builder-side .summary-total .money')
  await expect(digikalaSubtotal).toContainText(toman(fixturePrice))
  await expect(manualSubtotal).toContainText(toman(3_000_000))
  await expect(total).toHaveText(toman(fixturePrice + 3_000_000))
  await expect(page.locator('.review-dk')).toContainText(fetchedPrefix)

  // Updating every Digikala price keeps the same amounts and shows no error.
  const updateAll = page.getByTestId('digikala-update-all')
  const updated = page.waitForResponse(response => response.url().includes('/api/prices/quote'))
  await updateAll.click()
  expect((await updated).status()).toBe(200)
  await expect(updateAll).toHaveText(dk.updateAll)
  await expect(updateAll).toBeEnabled()
  await expect(page.locator('.review-prices .field-error')).toHaveCount(0)
  await expect(digikalaSubtotal).toContainText(toman(fixturePrice))
  await expect(total).toHaveText(toman(fixturePrice + 3_000_000))

  // A product Digikala fails on is reported as failed, not priced.
  const failing = await page.request.post('/api/prices/quote', {
    headers: { Origin: new URL(baseURL!).origin },
    data: { items: [{ ref: 'digikala:999' }] },
  })
  expect(failing.status()).toBe(200)
  expect(await failing.json()).toMatchObject({ quotes: [], failed: ['digikala:999'] })

  // Switching to a typed price starts from the Digikala price.
  await rail.nth(2).click()
  await page.getByTestId('price-source-manual').click()
  await expect(page.locator('#cpu-price')).toHaveValue(String(fixturePrice))
  await expect(page.getByTestId('digikala-card')).toHaveCount(0)

  // A different custom part starts without a price or a Digikala product.
  await addCustom(page, 'AMD Ryzen 7 7800X3D', en)
  await expect(page.locator('#cpu-price')).toHaveValue('')
  await expect(page.getByRole('radio', { name: dk.manual })).toBeChecked()
  await expect(page.getByTestId('digikala-card')).toHaveCount(0)
  await pickFromDigikala('AMD Ryzen 7 7800X3D')

  // Save as a guest, then reopen the build: the Digikala line and its time survive.
  await page.locator('.rail-step.is-review').click()
  await page.getByLabel(en.summary.name).fill('Digikala build')
  await page.getByRole('button', { name: en.summary.signInToSave }).first().click()
  await signIn(page, randomPhone('0913'), en)
  await expect(page.getByText(en.summary.saved)).toBeVisible()
  await expect(page).toHaveURL(/\/builder\?id=[0-9a-f]{32}$/)
  const line = page.locator('.review-dk')
  await expect(line).toContainText(toman(fixturePrice))
  const fetchedAt = (await line.locator('.field-hint').textContent())!.trim()
  expect(fetchedAt.startsWith(fetchedPrefix)).toBeTruthy()

  await page.getByRole('link', { name: en.nav.builds }).click()
  await expect(page.getByTestId('profile-price-split')).toContainText(toman(fixturePrice))
  await expect(page.getByTestId('profile-price-split')).toContainText(toman(3_000_000))
  await page.getByRole('link', { name: 'Digikala build' }).click()
  await expect(page).toHaveURL(/\/builder\?id=[0-9a-f]{32}$/)
  for (const reload of [false, true]) {
    if (reload) await page.reload()
    await expect(line).toHaveCount(1)
    await expect(line).toContainText(toman(fixturePrice))
    await expect(line).toContainText('Digikala')
    await expect(line.locator('.field-hint')).toHaveText(fetchedAt)
    await expect(digikalaSubtotal).toContainText(toman(fixturePrice))
    await expect(manualSubtotal).toContainText(toman(3_000_000))
    await expect(total).toHaveText(toman(fixturePrice + 3_000_000))
  }

  // Editing a custom part's specs under the same name keeps its Digikala price.
  await rail.nth(6).click()
  await addCustom(page, 'My GPU', en)
  await pickFromDigikala('My GPU')
  await openEdit(page)
  await page.getByLabel(en.specs.powerWatts).fill('250')
  await page.getByRole('button', { name: en.builder.custom.update }).click()
  await expect(page.getByLabel(en.specs.powerWatts)).toHaveValue('250')
  await expect(page.getByTestId('digikala-card')).toContainText(toman(fixturePrice))
  await expect(page.getByRole('radio', { name: dk.shop })).toBeChecked()
})

// cmd/fake-shops also serves a Technolife: the ASUS Dual RTX 4060 for 23,000,000 tomans, which Digikala
// sells for 25,000,000, and an NZXT H7 Flow case only Technolife has. Technolife answers 500 to a
// search containing "technolife-down".
test.describe('several shops', () => {
  const dk = en.builder.price
  const toman = (amount: number) => en.common.toman.replace('{{amount}}', new Intl.NumberFormat('en-US').format(amount))
  const rail = (page: Page) => page.locator('.rail-step')
  const card = (page: Page) => page.getByTestId('digikala-card')

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.goto('/builder?start=1')
    await closeFinder(page, en)
  })

  async function openPicker(page: Page, slot: number, name: string) {
    await rail(page).nth(slot).click()
    await addCustom(page, name, en)
    await page.getByTestId('price-source-digikala').click()
    const picker = page.getByTestId('digikala-picker')
    await expect(picker.getByRole('searchbox')).toHaveValue(name)
    return picker
  }

  test('a colour named by one shop only does not split a part', async ({ page }) => {
    const picker = await openPicker(page, 6, 'STARKER AIR C')
    const part = picker.getByTestId('digikala-result').filter({ hasText: 'STARKER AIR C' })
    await expect(part).toHaveCount(1)
    const offers = part.getByTestId('shop-offer')
    await expect(offers).toHaveCount(2)
    await expect(offers.nth(0)).toHaveAttribute('data-shop', 'technolife')
    await expect(offers.nth(0)).toContainText(toman(27_790_000))
    await expect(offers.nth(1)).toHaveAttribute('data-shop', 'digikala')
    await expect(offers.nth(1)).toContainText(toman(27_990_000))
    // Each row has its shop's own title, the only place the colour is named.
    await expect(offers.nth(0).getByTestId('offer-title')).toHaveText(/STARKER AIR C$/)
    await expect(offers.nth(1).getByTestId('offer-title')).toHaveText(/STARKER AIR C WHITE$/)
  })

  test('a shop that is out of a part is still shown', async ({ page }) => {
    const picker = await openPicker(page, 6, 'FG-530')
    const offers = picker.getByTestId('digikala-result').filter({ hasText: 'FG-530' }).getByTestId('shop-offer')
    await expect(offers).toHaveCount(2)
    // This search finds the case in Digikala only; Technolife is known to have it.
    await picker.getByRole('searchbox').fill('sold-out-there')
    await expect(picker.getByText('sold-out-there')).toBeVisible()
    await expect(offers).toHaveCount(2)
    await expect(offers.nth(0)).toHaveAttribute('data-shop', 'digikala')
    await expect(offers.nth(0)).toContainText(toman(6_100_000))
    await expect(offers.nth(1)).toHaveAttribute('data-shop', 'technolife')
    await expect(offers.nth(1)).toContainText(dk.outOfStock)
    await expect(offers.nth(1).getByTestId('pick-offer')).toBeDisabled()
  })

  test('a part shows both shops\' offers and marks the cheaper one', async ({ page }) => {
    const picker = await openPicker(page, 6, 'Dual GeForce RTX 4060')
    const part = picker.getByTestId('digikala-result').filter({ hasText: 'Dual GeForce RTX 4060 OC' })
    await expect(part).toHaveCount(1)
    const offers = part.getByTestId('shop-offer')
    await expect(offers).toHaveCount(2)
    await expect(offers.nth(0)).toHaveAttribute('data-shop', 'technolife')
    await expect(offers.nth(0)).toContainText(toman(23_000_000))
    await expect(offers.nth(1)).toHaveAttribute('data-shop', 'digikala')
    await expect(offers.nth(1)).toContainText(toman(25_000_000))
    await expect(offers.nth(0).locator('[data-shop-mark="technolife"]')).toBeVisible()
    await expect(offers.nth(1).locator('[data-shop-mark="digikala"]')).toBeVisible()
    await expect(part.getByTestId('cheapest-offer')).toHaveCount(1)
    await expect(offers.nth(0).getByTestId('cheapest-offer')).toBeVisible()

    // A part only one shop sells has one offer.
    await picker.getByRole('searchbox').fill('NZXT H7 Flow')
    const caseOffers = picker.getByTestId('digikala-result').filter({ hasText: 'H7 Flow' }).getByTestId('shop-offer')
    await expect(caseOffers).toHaveCount(1)
    await expect(caseOffers).toHaveAttribute('data-shop', 'technolife')

    await picker.getByRole('searchbox').fill('Dual GeForce RTX 4060')
    await part.getByTestId('shop-offer').nth(0).getByTestId('pick-offer').click()
    await expect(picker).toHaveCount(0)
    await expect(card(page)).toContainText(toman(23_000_000))
    await expect(page.getByTestId('shop-tag')).toContainText('Technolife')
  })

  test('Digikala results still show when Technolife is down', async ({ page }) => {
    const picker = await openPicker(page, 2, 'AMD Ryzen 5 7600 technolife-down')
    await expect(picker.getByTestId('digikala-result')).toHaveCount(2)
    await expect(picker.locator('[data-shop="technolife"]')).toHaveCount(0)
    await expect(picker.getByText(dk.failedShops.replace('{{shops}}', 'Technolife'))).toBeVisible()
    await picker.getByTestId('digikala-result').first().getByTestId('pick-offer').click()
    await expect(card(page)).toContainText(toman(10_500_000))
  })

  test('the total splits by shop, and a refresh offers the cheaper shop', async ({ page }) => {
    const picker = await openPicker(page, 2, 'AMD Ryzen 5 7600')
    await picker.getByTestId('digikala-result').first().getByTestId('pick-offer').click()
    await expect(card(page)).toContainText(toman(10_500_000))

    // Technolife's offer is stored once picked; then the card moves to Digikala's, which costs 25,000,000.
    const gpu = await openPicker(page, 6, 'Dual GeForce RTX 4060')
    const gpuPart = gpu.getByTestId('digikala-result').filter({ hasText: 'Dual GeForce RTX 4060 OC' })
    await gpuPart.locator('[data-shop="technolife"]').getByTestId('pick-offer').click()
    await expect(card(page)).toContainText(toman(23_000_000))
    // The builder shows the part's other shop and how its price differs.
    const other = page.getByTestId('other-offer')
    await expect(other).toHaveCount(1)
    await expect(other).toHaveAttribute('data-shop', 'digikala')
    await expect(other).toContainText(toman(25_000_000))
    await expect(other).toContainText(toman(2_000_000))
    await page.getByRole('button', { name: dk.changeProduct }).click()
    // Another product is wanted, so the old name is not searched again.
    await expect(gpu.getByRole('searchbox')).toHaveValue('')
    await gpu.getByRole('searchbox').fill('Dual GeForce RTX 4060')
    await gpuPart.locator('[data-shop="digikala"]').getByTestId('pick-offer').click()
    await expect(card(page)).toContainText(toman(25_000_000))
    await expect(page.getByTestId('cheaper-hint')).toHaveCount(0)

    await page.getByTestId('digikala-update').click()
    const hint = page.getByTestId('cheaper-hint')
    await expect(hint).toContainText(dk.cheaperAt.replace('{{shop}}', 'Technolife').replace('{{price}}', toman(23_000_000)))
    await page.getByTestId('cheaper-switch').click()
    await expect(card(page)).toContainText(toman(23_000_000))
    await expect(page.getByTestId('shop-tag')).toContainText('Technolife')
    await expect(hint).toHaveCount(0)

    await page.locator('.rail-step.is-review').click()
    // Review lists the shop that is not in use, beside the one that is.
    await expect(page.locator('.review-dk').getByTestId('other-offer')).toHaveAttribute('data-shop', 'digikala')
    await expect(page.getByTestId('subtotal-digikala')).toContainText(toman(10_500_000))
    await expect(page.getByTestId('subtotal-technolife')).toContainText(toman(23_000_000))
    await expect(page.locator('.review-dk [data-shop-mark="technolife"]')).toBeVisible()
    await expect(page.locator('.builder-side .summary-total .money')).toHaveText(toman(33_500_000))

    // The part list shows every shop's price and marks the cheapest.
    await page.reload()
    await rail(page).nth(6).click()
    // The chosen part stands above the list, so it is listed again only once removed.
    await page.getByTestId('selected-part').getByRole('button', { name: en.builder.remove }).click()
    const shops = page.getByTestId('part-shops').first()
    await expect(shops.getByTestId('part-shop')).toHaveCount(2)
    await expect(shops.getByTestId('part-shop').nth(0)).toHaveAttribute('data-shop', 'technolife')
    await expect(shops).toContainText(toman(25_000_000))
    await expect(shops.getByTestId('part-cheapest')).toHaveCount(1)
    await expect(shops.getByTestId('part-shop').nth(0).getByTestId('part-cheapest')).toBeVisible()
    await expect(shops.getByTestId('offer-title')).toContainText(['Dual GeForce RTX 4060', 'Dual GeForce RTX 4060'])
  })
})

test.describe('choosing and buying a part', () => {
  const cases = Array.from({ length: 30 }, (_, index) => ({
    id: `case-${index + 1}`, category: 'case', manufacturer: 'Fractal', model: `Test Case ${String(index + 1).padStart(2, '0')}`, specs: {},
    offers: [
      { shop: 'technolife', priceTomans: 3_000_000, inStock: true, url: `https://www.technolife.com/product-${index + 1}` },
      { shop: 'digikala', priceTomans: 3_500_000, inStock: true, url: `https://www.digikala.com/product/dkp-${index + 1}/` },
    ],
  }))

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
    await page.setViewportSize({ width: 390, height: 844 })
  })

  test('the chosen part moves above the others, every shop price has a buy link and the list loads as it is scrolled', async ({ page }) => {
    await page.route('**/api/catalog', route => route.fulfill({ json: cases }))
    await page.goto('/builder?start=1')
    const options = page.locator('.part-option')
    await expect(options).toHaveCount(12)
    const links = page.locator('.part-card').first().getByTestId('buy-link')
    await expect(links).toHaveCount(2)
    await expect(links.nth(0)).toHaveAttribute('href', 'https://www.technolife.com/product-1')
    await expect(links.nth(0)).toContainText(en.builder.price.buyAt.replace('{{shop}}', 'Technolife'))
    await expect(links.nth(1)).toHaveAttribute('href', 'https://www.digikala.com/product/dkp-1/')
    await expect(links.nth(1)).toHaveAttribute('rel', /noopener/)

    await page.getByTestId('load-more').scrollIntoViewIfNeeded()
    await expect(options).toHaveCount(24)
    await page.getByTestId('load-more').scrollIntoViewIfNeeded()
    await expect(options).toHaveCount(30)
    await expect(page.getByTestId('load-more')).toHaveCount(0)

    await options.filter({ hasText: 'Test Case 20' }).click()
    const chosen = page.getByTestId('selected-part')
    await expect(chosen).toContainText('Test Case 20')
    await expect(chosen).toBeInViewport()
    await expect(options.filter({ hasText: 'Test Case 20' })).toHaveCount(0)
    const chosenTop = (await chosen.boundingBox())!.y
    expect((await options.first().boundingBox())!.y).toBeGreaterThan(chosenTop)
    await fitsViewport(page)
  })

  test('a new search starts empty, offers ideas and loads more results', async ({ page }) => {
    await page.route('**/api/catalog', route => route.fulfill({ json: cases.slice(0, 2) }))
    await page.goto('/builder?start=1')
    await page.locator('.part-option').first().click()
    await page.getByTestId('selected-part').getByRole('button', { name: en.builder.price.changeProduct }).click()
    const picker = page.getByTestId('digikala-picker')
    const search = picker.getByRole('searchbox')
    await expect(search).toHaveValue('')
    await expect(picker).toContainText('Test Case 01')
    const results = picker.getByTestId('digikala-result')
    await expect(results.first()).toBeVisible()

    const idea = picker.getByTestId('search-idea').first()
    await idea.click()
    await expect(search).not.toHaveValue('')
    await expect(idea).toHaveAttribute('aria-pressed', 'true')

    await search.fill('lazy-list')
    await expect(results).toHaveCount(12)
    await expect(results.first().getByTestId('buy-link')).toHaveAttribute('href', /dkp-50000001/)
    for (const count of [20, 25]) {
      await picker.getByTestId('load-more').scrollIntoViewIfNeeded()
      await expect(results).toHaveCount(count)
    }
    await expect(picker.getByTestId('load-more')).toHaveCount(0)
    await fitsViewport(page)

    await results.last().getByTestId('pick-offer').click()
    await expect(page.getByTestId('selected-part')).toContainText('LZ-125')
    await expect(page.getByTestId('digikala-card').getByTestId('buy-link')).toHaveAttribute('href', /dkp-50000025/)
  })
})

// The CPU table supplies AM5, and the fake relay supplies the missing 88 W peak power.
// The relay reports a category mismatch for memory and fails for graphics.
test.describe('AI spec reading', () => {
  const dk = en.builder.price
  const toman = (amount: number) => en.common.toman.replace('{{amount}}', new Intl.NumberFormat('en-US').format(amount))
  const rail = (page: Page) => page.locator('.rail-step')

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
    await page.setViewportSize({ width: 1440, height: 1000 })
  })

  async function findAndPick(page: Page) {
    const picker = page.getByTestId('digikala-picker')
    if (!await picker.isVisible()) await page.getByTestId('find-on-digikala').click()
    await expect(picker.getByRole('searchbox')).toHaveValue('')
    await picker.getByTestId('digikala-result').first().getByTestId('pick-offer').click()
    await expect(picker).toHaveCount(0)
  }

  test('a stored part is read when chosen, and not marked before there is something to check', async ({ page }) => {
    // A search stores the part without its specs.
    await page.request.get('/api/prices/search?category=cpu&q=' + encodeURIComponent('AMD Ryzen 5 7600'))
    await page.route('**/api/catalog', async route => {
      const response = await route.fetch()
      const parts = (await response.json() as { specs: object }[]).map(part => ({ ...part, specs: {}, aiFields: undefined, fieldSources: undefined }))
      await route.fulfill({ response, json: parts })
    })
    const rated = page.waitForResponse(response => response.url().includes('/api/suggestions') && response.request().postDataJSON().category === 'cpu')
    await page.goto('/builder?start=1')
    await closeFinder(page, en)
    await rail(page).nth(2).click()
    expect((await (await rated).json()).length).toBeGreaterThan(0)
    const option = page.locator('.part-option', { hasText: 'Ryzen 5 7600' }).first()
    await expect(option).toBeVisible()
    await expect(page.locator('.part-fit')).toHaveCount(0)
    await option.click()
    await expect(page.getByTestId('part-specs')).toContainText('AM5')
  })

  test('a graphics card is not marked while the power check waits for a power supply', async ({ page }) => {
    await page.request.get('/api/prices/search?category=graphics&q=' + encodeURIComponent('RTX 4060'))
    await page.goto('/builder?start=1')
    await rail(page).nth(2).click()
    await addCustom(page, 'Any CPU', en)
    const rated = page.waitForResponse(response => response.url().includes('/api/suggestions') && response.request().postDataJSON().category === 'graphics')
    await rail(page).nth(6).click()
    const suggestions = await (await rated).json() as { status: string }[]
    expect(suggestions.length).toBeGreaterThan(0)
    expect(suggestions.filter(s => s.status !== '')).toEqual([])
    await expect(page.locator('.part-option').first()).toBeVisible()
    await expect(page.locator('.part-fit')).toHaveCount(0)
  })

  test('read, edit and save CPU specs from a Digikala table and the relay', async ({ page, browser }) => {
    await page.goto('/builder?start=1')
    await closeFinder(page, en)
    await rail(page).nth(2).click()
    await findAndPick(page)

    const specs = page.getByTestId('part-specs')
    await expect(specs).toContainText('AM5')
    await expect(specs).toContainText('88')
    await expect(specs.getByTestId('ai-mark')).toHaveCount(1)
    await expect(page.getByTestId('digikala-card')).toContainText(toman(10_500_000))
    await openEdit(page)
    const power = page.getByLabel(en.specs.powerWatts)
    await expect(power).toHaveValue('88')
    await expect(page.getByTestId('ai-field-mark')).toHaveCount(1)

    // Editing the table value keeps the mark on the relay's power reading.
    await page.getByLabel(en.specs.socket).fill('AM4')
    await page.getByRole('button', { name: en.builder.custom.update }).click()
    await expect(specs.getByTestId('ai-mark')).toHaveCount(1)
    await expect(specs).toContainText('AM4')

    // The edited socket and the original power mark survive saving and sharing.
    await page.locator('.rail-step.is-review').click()
    await page.getByLabel(en.summary.name).fill('AI spec build')
    await page.getByRole('button', { name: en.summary.signInToSave }).first().click()
    await signIn(page, randomPhone('0914'), en)
    await expect(page.getByText(en.summary.saved)).toBeVisible()
    await expect(page).toHaveURL(/\/builder\?id=[0-9a-f]{32}$/)
    const id = new URL(page.url()).searchParams.get('id')!

    await page.goto('/builder?id=' + id)
    await rail(page).nth(2).click()
    await expect(page.getByTestId('part-specs').getByTestId('ai-mark')).toHaveCount(1)
    await expect(page.getByTestId('part-specs')).toContainText('AM4')

    await page.locator('.rail-step.is-review').click()
    await page.getByRole('button', { name: en.summary.shareCreate }).click()
    const link = await page.locator('.share-row input').inputValue()
    const visitor = await page.context().newPage()
    await visitor.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
    await visitor.goto(link)
    await expect(visitor.getByRole('heading', { name: 'AI spec build' })).toBeVisible()
    await expect(visitor.getByTestId('ai-mark')).toHaveCount(1)
    await expect(visitor.getByText('AM4', { exact: true })).toBeVisible()
    await visitor.close()

    await rail(page).nth(2).click()
    await openEdit(page)
    await power.fill('95')
    await page.getByRole('button', { name: en.builder.custom.update }).click()
    await expect(specs.getByTestId('ai-mark')).toHaveCount(0)
    await expect(specs).toContainText('95')

    const parts = await (await page.request.get('/api/catalog')).json()
    expect(parts.some((part: { ref?: string }) => part.ref === 'digikala:12345678')).toBeTruthy()
    expect(parts.some((part: { id: string }) => part.id === 'amd-ryzen-5-7600')).toBeFalsy()
    expect((await page.request.get('/api/presets')).status()).toBe(404)

    const later = await browser.newPage()
    await later.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
    await later.goto('/builder?start=1')
    await closeFinder(later, en)
    await rail(later).nth(2).click()
    await expect(later.getByTestId('digikala-picker')).toHaveCount(0)
    const observed = later.locator('.part-option', { hasText: 'Ryzen 5 7600 Processor' }).first()
    await observed.click()
    await expect(later.getByTestId('digikala-card')).toContainText(toman(10_500_000))
    await later.close()
  })

  test('a failed or doubtful spec read still adds the part', async ({ page }) => {
    await page.route('**/api/catalog', route => route.fulfill({ json: [
      { id: 'stored-board', category: 'motherboard', manufacturer: 'ASRock', model: 'B650M Pro RS',
        digikalaProductId: 40000021, specs: { socket: 'AM5' } },
    ] }))
    await page.goto('/builder?start=1')
    await closeFinder(page, en)

    // Nothing gives the card's specs: the part is added, with a note and an empty, editable form.
    await rail(page).nth(6).click()
    await findAndPick(page)
    await expect(page.getByTestId('digikala-card')).toContainText(toman(10_500_000))
    await expect(page.getByTestId('selected-part')).toContainText('Ryzen 5 7600')
    await expect(page.getByTestId('spec-note')).toHaveText(en.builder.ai.failed)
    await expect(page.getByTestId('ai-mark')).toHaveCount(0)
    const power = page.getByLabel(en.specs.powerWatts)
    await expect(power).toHaveValue('')
    await expect(power).toBeEditable()

    // The product is not memory: the note names the category.
    await rail(page).nth(4).click()
    await findAndPick(page)
    await expect(page.getByTestId('digikala-card')).toContainText(toman(10_500_000))
    await expect(page.getByTestId('spec-note')).toHaveText(en.builder.ai.mismatch.replace('{{category}}', en.categories.memory.name))
    await expect(page.getByTestId('ai-mark')).toHaveCount(0)

    // Choosing a stored part while a read is running discards the old read.
    await rail(page).nth(1).click()
    await findAndPick(page)
    await page.locator('.part-option', { hasText: 'B650M Pro RS' }).click()
    await expect(page.getByTestId('selected-part')).toContainText('B650M Pro RS')
    await page.waitForTimeout(2500)
    await expect(page.getByTestId('selected-part')).toContainText('B650M Pro RS')
    await expect(page.getByTestId('part-specs')).toContainText('AM5')
    await expect(page.getByTestId('part-specs')).not.toContainText('DDR5')
  })
})

test.describe('several drives and a RAM count', () => {
  const toman = (amount: number) => en.common.toman.replace('{{amount}}', new Intl.NumberFormat('en-US').format(amount))
  const rail = (page: Page) => page.locator('.rail-step')
  const total = (page: Page) => page.locator('.builder-side .summary-total .money')

  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('shop-assist:locale', 'en')
      // Keep what the page copies, without needing clipboard permissions.
      Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (text: string) => { (window as unknown as { copied: string }).copied = text } } })
    })
    await page.setViewportSize({ width: 1440, height: 1000 })
  })

  async function addDrive(page: Page, model: string, price: string) {
    const rows = page.getByTestId('drive-row')
    const before = await rows.count()
    if (before > 0) await page.getByTestId('drive-add').click()
    await addCustom(page, model, en)
    await page.locator(before === 0 ? '#storage-price' : `#storage-${before}-price`).fill(price)
    await expect(rows).toHaveCount(before + 1)
  }

  test('two drives and RAM × 2 survive save, profile and share', async ({ page, browser }) => {
    await page.goto('/builder?start=1')
    await closeFinder(page, en)
    await rail(page).nth(4).click()
    await addCustom(page, 'VENGEANCE LPX', en)
    await page.locator('#memory-price').fill('2000000')
    await expect(page.getByTestId('memory-count')).toHaveText('1')
    await expect(page.getByTestId('memory-count-minus')).toBeDisabled()
    await page.getByTestId('memory-count-plus').click()
    await expect(page.getByTestId('memory-count')).toHaveText('2')
    await expect(page.getByTestId('memory-line-total')).toContainText(toman(4_000_000))

    await rail(page).nth(5).click()
    await addDrive(page, 'SN850X', '5000000')
    await addDrive(page, '990 PRO', '3000000')
    const rows = page.getByTestId('drive-row')
    await expect(rows.nth(0)).toContainText('SN850X')
    await expect(rows.nth(1)).toContainText('990 PRO')
    await expect(total(page)).toHaveText(toman(12_000_000))

    await page.locator('.rail-step.is-review').click()
    const review = page.locator('.review-list')
    await expect(review).toContainText('SN850X')
    await expect(review).toContainText('990 PRO')
    await expect(review).toContainText(en.summary.times.replace('{{n}}', '2'))
    await page.getByRole('button', { name: en.summary.copyList }).click()
    const copied = await page.evaluate(() => (window as unknown as { copied: string }).copied)
    expect(copied).toContain('SN850X')
    expect(copied).toContain('990 PRO')
    expect(copied).toContain('× 2')
    expect(copied).toContain(toman(12_000_000))

    await page.getByLabel(en.summary.name).fill('Two drives')
    await page.getByRole('button', { name: en.summary.signInToSave }).first().click()
    await signIn(page, randomPhone('0915'), en)
    await expect(page.getByText(en.summary.saved)).toBeVisible()

    await page.getByRole('link', { name: en.nav.builds }).click()
    await page.getByRole('link', { name: 'Two drives' }).click()
    await expect(page).toHaveURL(/\/builder\?id=[0-9a-f]{32}$/)
    await expect(total(page)).toHaveText(toman(12_000_000))
    await rail(page).nth(5).click()
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(0)).toContainText('SN850X')
    await expect(rows.nth(1)).toContainText('990 PRO')
    await rail(page).nth(4).click()
    await expect(page.getByTestId('memory-count')).toHaveText('2')

    await page.locator('.rail-step.is-review').click()
    await page.getByRole('button', { name: en.summary.shareCreate }).click()
    const link = await page.locator('.share-row input').inputValue()
    const fresh = await browser.newContext()
    const visitor = await fresh.newPage()
    await visitor.addInitScript(() => localStorage.setItem('shop-assist:locale', 'en'))
    await visitor.goto(link)
    await expect(visitor.getByRole('heading', { name: 'Two drives' })).toBeVisible()
    await expect(visitor.locator('.review-list')).toContainText('SN850X')
    await expect(visitor.locator('.review-list')).toContainText('990 PRO')
    await expect(visitor.locator('.review-list')).toContainText(en.summary.times.replace('{{n}}', '2'))
    await expect(visitor.locator('.summary-total .money')).toHaveText(toman(12_000_000))
    await fresh.close()
  })

  test('removing drive 1 moves drive 2 up', async ({ page }) => {
    await page.goto('/builder?start=1')
    await closeFinder(page, en)
    await rail(page).nth(5).click()
    await addDrive(page, 'SN850X', '5000000')
    await addDrive(page, '990 PRO', '3000000')
    await addDrive(page, 'P3 Plus', '1000000')
    await expect(total(page)).toHaveText(toman(9_000_000))
    await page.getByTestId('drive-remove').first().click()
    const rows = page.getByTestId('drive-row')
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(0)).toContainText('990 PRO')
    await expect(rows.nth(1)).toContainText('P3 Plus')
    await expect(total(page)).toHaveText(toman(4_000_000))
    await expect(page.getByTestId('drive-add')).toBeVisible()
  })

  test('unpriced drives do not hide the total of priced parts', async ({ page }) => {
    await page.goto('/builder?start=1')
    await closeFinder(page, en)
    await rail(page).nth(2).click()
    await addCustom(page, 'Ryzen 5 7600', en)
    await page.locator('#cpu-price').fill('10000000')
    await rail(page).nth(5).click()
    await addCustom(page, 'SN850X', en)
    await page.getByTestId('drive-add').click()
    await addCustom(page, '990 PRO', en)
    await expect(page.getByTestId('drive-row')).toHaveCount(2)
    await expect(total(page)).toHaveText(toman(10_000_000))
    await expect(page.locator('.mobile-summary .money')).toHaveText(toman(10_000_000))
  })

  test('an old v3 draft opens with its drive and RAM count 1', async ({ page }) => {
    await page.route('**/api/catalog/legacy?*', route => route.fulfill({ json: [
      { id: 'wd-black-sn850x', category: 'storage', manufacturer: 'WD', model: 'SN850X', specs: { driveType: 'NVME', capacityGB: 1000 } },
      { id: 'corsair-cmk16gx4m2b3200c16', category: 'memory', manufacturer: 'Corsair', model: 'VENGEANCE LPX', specs: { memory: 'DDR4' } },
    ] }))
    await page.route('**/api/compatibility', route => route.fulfill({ json: {
      totalTomans: 7_000_000, missingPrices: 0, checks: [],
      prices: { manualTomans: 7_000_000, manualCount: 2, digikalaTomans: 0, digikalaCount: 0 },
    } }))
    await page.addInitScript(() => {
      if (localStorage.getItem('shop-assist:draft:v4')) return
      localStorage.setItem('shop-assist:draft:v3', JSON.stringify({ name: 'Old draft', budget: '', parts: {
        storage: { source: 'wd-black-sn850x', name: '', specs: {}, price: '5000000' },
        memory: { source: 'corsair-cmk16gx4m2b3200c16', name: '', specs: {}, price: '2000000' },
      } }))
    })
    await page.goto('/builder')
    await rail(page).nth(5).click()
    await expect(page.getByTestId('drive-row')).toHaveCount(1)
    await expect(page.getByTestId('drive-row')).toContainText('SN850X')
    await rail(page).nth(4).click()
    await expect(page.getByTestId('memory-count')).toHaveText('1')
    await expect(total(page)).toHaveText(toman(7_000_000))
  })
})
