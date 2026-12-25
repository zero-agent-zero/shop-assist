import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Icon } from '../../components/Icon'
import { ShopMark } from '../../components/Shop'
import { useLaterOffers } from '../../components/OtherOffers'
import { BestTag, BuyLink, OfferLine } from '../../components/Offers'
import { ProductImage } from './ShopPicker'
import { BrandChips, type Brand } from './BrandChips'
import { SpecSourceLink, StatusIcon } from '../../components/Checks'
import { useI18n } from '../../i18n'
import {
  api, ApiError, errorCode, type Alternative, type Answers, type BrandGroup, type InterviewChoices, type Part, type Selection, type StorageLayout,
  type SuggestResult, type Tier, type Use, type Offer,
} from '../../lib/api'
import { slotsOf, withAlternative } from '../../lib/draft'

type StepId = 'use' | 'detail' | 'budget' | 'brands' | 'memory' | 'storage' | 'makers' | 'priorities'
type Detail = '1080p' | '1440p' | '4k' | 'photo' | 'video' | 'render' | 'ai'

const uses: Use[] = ['gaming', 'work', 'office', 'mixed']
const details: Record<Use, Detail[]> = { gaming: ['1080p', '1440p', '4k'], work: ['photo', 'video', 'render', 'ai'], office: [], mixed: [] }
const defaultDetail: Partial<Record<Use, Detail>> = { gaming: '1080p', work: 'video' }
/**
 * The budget step's economy, balanced and premium totals per use, in million tomans: builds priced on
 * Digikala on 2026-12-18. The balanced builds are the ones listed above the share table in
 * internal/interview/profile.go; update both together when prices move.
 */
const budgetGuide: Record<string, Record<Tier, number>> = {
  'gaming/1080p': { economy: 200, balanced: 350, premium: 580 },
  'gaming/1440p': { economy: 390, balanced: 640, premium: 900 },
  'gaming/4k': { economy: 640, balanced: 900, premium: 1200 },
  'work/photo': { economy: 160, balanced: 210, premium: 420 },
  'work/video': { economy: 330, balanced: 530, premium: 720 },
  'work/render': { economy: 330, balanced: 590, premium: 840 },
  'work/ai': { economy: 320, balanced: 630, premium: 900 },
  office: { economy: 110, balanced: 150, premium: 210 },
  mixed: { economy: 200, balanced: 300, premium: 400 },
}
/** Million tomans; the server accepts up to 1,000,000,000,000 tomans. */
const maxBudgetMillions = 1_000_000
const tiers: Tier[] = ['economy', 'balanced', 'premium']
const cpuBrands = ['intel', 'amd', '']
const gpuBrands = ['nvidia', 'amd', '']
const priorityIds = ['upgrade', 'small', 'rgb', 'wifi'] as const
const memorySizes = [8, 16, 32, 64]
const storageLayouts: StorageLayout[] = ['ssd', 'ssd_hdd']
/** The second drive's slot in a suggested build. */
const hddSlot = 'storage#1'

const maxNoteRunes = 300
const progressKeys = ['interview.progressNeeds', 'interview.progressPrices', 'interview.progressPick', 'interview.progressCheck'] as const
const errorKeys: Record<string, 'interview.busy' | 'interview.rateLimited' | 'errors.invalid_origin' | 'interview.brandUnavailable' | 'interview.aiSlow' | 'interview.budgetNeeded' | 'interview.choiceUnavailable' | 'interview.noCompatible'> = {
  ai_busy: 'interview.busy', rate_limited: 'interview.rateLimited', invalid_origin: 'errors.invalid_origin',
  brand_unavailable: 'interview.brandUnavailable', ai_slow: 'interview.aiSlow', budget_needed: 'interview.budgetNeeded',
  choice_unavailable: 'interview.choiceUnavailable', no_compatible_build: 'interview.noCompatible',
}
const tipIds = ['upgrade_psu', 'left_over'] as const
const brandNames: Record<string, string> = { intel: 'Intel', amd: 'AMD', nvidia: 'Nvidia' }
/** The answer that holds each group's chosen brand. */
const brandFields = {
  motherboard: 'boardBrand', memory: 'memoryBrand', ssd: 'ssdBrand', hdd: 'hddBrand',
  graphics: 'gpuMaker', power: 'powerBrand', case: 'caseBrand', cooler: 'coolerBrand',
} as const

/** Sizes cleared when the use changes, so its own recommendation applies. */
const unsized = { memoryGB: 0, memorySticks: 0, ssdGB: 0, hddGB: 0 }

const blankAnswers = (): Answers => ({
  use: '', detail: '', budgetTomans: 0, tier: 'balanced', cpuBrand: '', gpuBrand: '', priorities: [], note: '',
  boardBrand: '', memoryBrand: '', ssdBrand: '', hddBrand: '', gpuMaker: '', powerBrand: '', caseBrand: '', coolerBrand: '', storage: 'ssd', ssdGB: 0, hddGB: 0, memoryGB: 0, memorySticks: 0,
  excludedBrands: {},
})

/** Sticks the steps offer for a memory size: 1, 2 or 4 of at least 4 GB each. */
const layoutsFor = (gb: number) => [1, 2, 4].filter(sticks => gb % sticks === 0 && gb / sticks >= 4)
/** Two sticks run in dual channel, so they are suggested unless that makes them smaller than 8 GB. */
const recommendedSticks = (gb: number) => gb < 16 ? 1 : 2

type Capacity = { gb: number; fromTomans: number }

/** The drive capacities shops offer for a group, of the chosen brand or without the excluded ones, smallest first. */
function capacitiesOf(choices: InterviewChoices | undefined, group: 'ssd' | 'hdd', brand: string, excluded: string[] = []): Capacity[] {
  const lowest = new Map<number, number>()
  for (const offer of choices?.groups[group]?.offers ?? []) {
    if (brand && offer.brand !== brand) continue
    if (offer.brand && excluded.includes(offer.brand)) continue
    const known = lowest.get(offer.capacityGB)
    if (known === undefined || offer.fromTomans < known) lowest.set(offer.capacityGB, offer.fromTomans)
  }
  return [...lowest].map(([gb, fromTomans]) => ({ gb, fromTomans })).sort((a, b) => a.gb - b.gb)
}

/** The offered capacity nearest the wanted one (the larger on a tie), or 0 when nothing is offered. */
function nearest(capacities: Capacity[], want: number) {
  let best = 0
  for (const { gb } of capacities) {
    if (!best || Math.abs(gb - want) < Math.abs(best - want) || (Math.abs(gb - want) === Math.abs(best - want) && gb > best)) best = gb
  }
  return best
}

/** Fills the sizes the visitor has not chosen yet with the use's recommendation, snapped to what shop offers. */
function withRecommended(answers: Answers, choices: InterviewChoices): Answers {
  const rec = choices.recommended
  const next = { ...answers }
  if (!next.memoryGB) { next.memoryGB = rec.memoryGB; next.memorySticks = rec.memorySticks }
  if (!next.ssdGB) next.ssdGB = nearest(capacitiesOf(choices, 'ssd', next.ssdBrand, next.excludedBrands.ssd), next.storage === 'ssd_hdd' ? rec.splitSsdGB : rec.ssdGB)
  if (!next.hddGB) next.hddGB = nearest(capacitiesOf(choices, 'hdd', next.hddBrand, next.excludedBrands.hdd), rec.hddGB)
  return next
}

const hasGraphics = (answers: Answers) => answers.use !== 'office' && !(answers.use === 'work' && answers.detail === 'photo')

function stepsFor(answers: Answers): StepId[] {
  const use = answers.use || undefined
  return [
    'use',
    ...(use && details[use].length ? ['detail' as const] : []),
    'budget', 'brands', 'memory', 'storage', 'makers', 'priorities',
  ]
}

/** The budget guide of a use and its detail (the use's default detail when none is chosen). */
function guideFor(answers: Answers): Record<Tier, number> | undefined {
  const use = answers.use || undefined
  if (!use) return undefined
  return budgetGuide[details[use].length ? `${use}/${answers.detail || defaultDetail[use]}` : use]
}

/** The build level a typed budget falls in: nearer economy, balanced or premium. */
function tierOf(millions: number, guide: Record<Tier, number> | undefined): Tier {
  if (!guide) return 'balanced'
  if (millions < (guide.economy + guide.balanced) / 2) return 'economy'
  if (millions >= (guide.balanced + guide.premium) / 2) return 'premium'
  return 'balanced'
}

/** Million tomans typed in Latin, Persian or Arabic digits; 0 when it is not a whole number in range. */
function parseMillions(text: string): number {
  const latin = text.trim().replace(/[۰-۹]/g, d => String(d.charCodeAt(0) - 0x06F0))
    .replace(/[٠-٩]/g, d => String(d.charCodeAt(0) - 0x0660))
  if (!/^\d+$/.test(latin)) return 0
  const value = Number(latin)
  return value >= 1 && value <= maxBudgetMillions ? value : 0
}

function priceOf(selection: Selection) {
  return selection.offer ? selection.offer.priceTomans : selection.priceTomans
}

/** "Help me choose": guided tap steps, then a suggested build. */
export function Interview({ catalog, onUse, onCancel }: {
  catalog: Part[]
  onUse: (result: SuggestResult) => Promise<void>
  onCancel: () => void
}) {
  const { t, locale, formatToman, formatNumber, shopName } = useI18n()
  const [answers, setAnswers] = useState<Answers>(blankAnswers)
  const [at, setAt] = useState(0)
  const [budgetText, setBudgetText] = useState('')
  const [busy, setBusy] = useState(false)
  const [step, setStep] = useState(-1)
  const [error, setError] = useState('')
  const [shortAt, setShortAt] = useState(0) // the least these choices cost, when the budget is short
  const [result, setResult] = useState<SuggestResult>()
  const [asked, setAsked] = useState<Answers>()
  // A pick's other shops may be found in the background after the answer.
  const laterOffers = useLaterOffers(
    result?.selections.flatMap(selection => selection.offer ? [`${selection.offer.shop}:${selection.offer.listingId}`] : []) ?? [],
    result?.otherOffers)
  const [using, setUsing] = useState(false)
  const [checking, setChecking] = useState(false)
  const [choices, setChoices] = useState<InterviewChoices>()
  const [choicesState, setChoicesState] = useState<'idle' | 'loading' | 'failed'>('idle')
  const choicesKey = useRef('')
  const swaps = useRef(0)
  const controller = useRef<AbortController | undefined>(undefined)

  useEffect(() => () => controller.current?.abort(), [])
  // The server answers a suggest once, so the progress list advances on a timer and holds on the last step.
  useEffect(() => {
    if (step < 0 || step >= progressKeys.length - 1) return
    const timer = window.setTimeout(() => setStep(value => Math.min(value + 1, progressKeys.length - 1)), 4000)
    return () => window.clearTimeout(timer)
  }, [step])

  const steps = stepsFor(answers)
  const current = steps[Math.min(at, steps.length - 1)]
  const last = at >= steps.length - 1
  const graphics = hasGraphics(answers)
  const budgetInvalid = budgetText.trim() !== '' && parseMillions(budgetText) === 0
  const ready = current === 'use' ? answers.use !== ''
    : current === 'detail' ? answers.detail !== ''
      : current === 'budget' ? answers.budgetTomans > 0
        : true
  const split = answers.storage === 'ssd_hdd'
  const wantsChoices = current === 'brands' || current === 'memory' || current === 'storage' || current === 'makers'
  const key = `${answers.use}/${steps.includes('detail') ? answers.detail : ''}`

  // Brands and drive sizes come from live shop searches, loaded once per use and detail when a step needs them.
  useEffect(() => {
    if (!wantsChoices || !answers.use || choicesKey.current === key) return
    choicesKey.current = key
    const request = new AbortController()
    let done = false
    setChoicesState('loading')
    api.interviewOptions(answers.use, key.split('/')[1], request.signal).then(value => {
      done = true
      setChoices(value)
      setChoicesState('idle')
      setAnswers(previous => withRecommended(previous, value))
    }, () => {
      done = true
      if (request.signal.aborted) return
      setChoices(undefined)
      setChoicesState('failed')
    })
    return () => {
      if (done) return
      request.abort()
      choicesKey.current = ''
    }
  }, [wantsChoices, key, answers.use])

  function update(change: Partial<Answers>) {
    setError('')
    setShortAt(0)
    setAnswers(previous => ({ ...previous, ...change }))
  }

  function chooseUse(use: Use) {
    if (use === answers.use) return
    // A new use clears the answers that depended on the old one; its recommended sizes load with its choices.
    choicesKey.current = ''
    const change: Partial<Answers> = { use, detail: defaultDetail[use] ?? '', gpuBrand: '', ...unsized }
    update({ ...change, ...levelBudget({ ...answers, ...change }) })
  }

  function chooseDetail(detail: Detail) {
    if (detail === answers.detail) return
    choicesKey.current = ''
    // AI work runs best on CUDA, so Nvidia is suggested unless the visitor already chose a GPU brand.
    const change: Partial<Answers> = detail === 'ai' && !answers.gpuBrand ? { detail, gpuBrand: 'nvidia', ...unsized } : { detail, ...unsized }
    update({ ...change, ...levelBudget({ ...answers, ...change }) })
  }

  /** A budget picked by level moves to that level's total for the new use; a typed one keeps its amount and gets the new use's level. */
  function levelBudget(next: Answers): Partial<Answers> {
    if (next.budgetTomans <= 0) return {}
    const guide = guideFor(next)
    if (budgetText) return { tier: tierOf(next.budgetTomans / 1_000_000, guide) }
    return guide ? { budgetTomans: guide[next.tier] * 1_000_000 } : {}
  }

  function chooseMemory(memoryGB: number) {
    update({ memoryGB, memorySticks: layoutsFor(memoryGB).includes(answers.memorySticks) && answers.memoryGB === memoryGB ? answers.memorySticks : recommendedSticks(memoryGB) })
  }

  function chooseStorage(storage: StorageLayout) {
    if (storage === answers.storage) return
    const rec = choices?.recommended
    const ssdGB = rec ? nearest(capacitiesOf(choices, 'ssd', answers.ssdBrand, answers.excludedBrands.ssd), storage === 'ssd_hdd' ? rec.splitSsdGB : rec.ssdGB) : 0
    update({ storage, ssdGB })
  }

  /** Sets a group's chosen or excluded brands. A drive keeps its capacity when still offered, else moves to the nearest the recommended one. */
  function chooseBrands(group: BrandGroup, brand: string, excluded: string[]) {
    const change: Partial<Answers> = { [brandFields[group]]: brand, excludedBrands: { ...answers.excludedBrands, [group]: excluded } }
    if (group === 'ssd' || group === 'hdd') {
      const capacities = capacitiesOf(choices, group, brand, excluded)
      const current = group === 'ssd' ? answers.ssdGB : answers.hddGB
      const rec = choices?.recommended
      const want = group === 'hdd' ? rec?.hddGB ?? current : (split ? rec?.splitSsdGB : rec?.ssdGB) ?? current
      const gb = capacities.some(capacity => capacity.gb === current) ? current : nearest(capacities, want)
      change[group === 'ssd' ? 'ssdGB' : 'hddGB'] = gb
    }
    update(change)
  }

  function typeBudget(text: string) {
    setBudgetText(text)
    const millions = parseMillions(text)
    update({ budgetTomans: millions * 1_000_000, ...(millions > 0 ? { tier: tierOf(millions, guideFor(answers)) } : {}) })
  }

  function chooseLevel(tier: Tier, millions: number) {
    setBudgetText('')
    update({ tier, budgetTomans: millions * 1_000_000 })
  }

  function togglePriority(id: string) {
    const has = answers.priorities.includes(id)
    update({ priorities: has ? answers.priorities.filter(p => p !== id) : [...answers.priorities, id] })
  }

  function sent(): Answers {
    return {
      ...answers,
      detail: steps.includes('detail') ? answers.detail : '',
      // A brand chosen before switching to office (which shows no CPU or graphics brands) is not shown, so it is not sent.
      cpuBrand: answers.use !== 'office' ? answers.cpuBrand : '',
      gpuBrand: answers.use !== 'office' && graphics ? answers.gpuBrand : '',
      hddBrand: split ? answers.hddBrand : '',
      gpuMaker: graphics ? answers.gpuMaker : '',
      hddGB: split ? answers.hddGB : 0,
      priorities: priorityIds.filter(id => answers.priorities.includes(id)),
      note: answers.note.trim(),
      excludedBrands: Object.fromEntries(Object.entries(answers.excludedBrands).filter(([group, ids]) =>
        ids.length > 0 && (split || group !== 'hdd') && (graphics || group !== 'graphics'))),
    }
  }

  async function build(acceptOver = false) {
    if (busy || !ready || answers.budgetTomans <= 0) return
    const body = { ...sent(), ...(acceptOver ? { acceptOver } : {}) }
    setError('')
    setShortAt(0)
    setBusy(true)
    setStep(0)
    controller.current?.abort()
    const next = new AbortController()
    controller.current = next
    try {
      const value = await api.interviewSuggest(body, locale, next.signal)
      if (next.signal.aborted) return
      setAsked(body)
      setResult(value)
    } catch (failure) {
      if (next.signal.aborted) return
      if (failure instanceof ApiError && failure.code === 'budget_short' && failure.minimumTomans) {
        setShortAt(failure.minimumTomans)
        return
      }
      setError(t(errorKeys[errorCode(failure)] ?? 'interview.unavailable'))
    } finally {
      if (!next.signal.aborted) { setStep(-1); setBusy(false) }
    }
  }

  function restart() {
    controller.current?.abort()
    setAnswers(blankAnswers())
    setBudgetText('')
    setAt(0)
    setAsked(undefined)
    setError('')
    setResult(undefined)
    choicesKey.current = ''
    setChoices(undefined)
    setChoicesState('idle')
    swaps.current++
    setChecking(false)
    setBusy(false)
    setStep(-1)
  }

  async function use(value: SuggestResult) {
    if (using) return
    setUsing(true)
    setError('')
    try { await onUse(value) } catch { setError(t('interview.unavailable')); setUsing(false) }
  }

  /** Moves a pick to another shop that sells the same part for less, at that shop's live price. */
  async function switchShop(slot: string, offer: Offer, others: Offer[], other: Offer) {
    if (!result || checking) return
    const picked = result.selections[slotsOf(result).indexOf(slot)]
    if (!picked || offer.priceTomans === null) return
    const refOf = (item: Offer) => `${item.shop}:${item.listingId}`
    const id = ++swaps.current
    setChecking(true)
    setError('')
    try {
      const signed = (await api.shopQuote([{ ref: refOf(other) }])).quotes[0]
      if (id !== swaps.current) return
      if (!signed) { setError(t('errors.shop_unavailable')); return }
      const live = signed.offer
      const rest = others.filter(item => refOf(item) !== refOf(other))
      if (!live.inStock || live.priceTomans === null || live.priceTomans >= offer.priceTomans) {
        // No longer cheaper: the row shows the live price and the pick stays.
        setResult({ ...result, otherOffers: { ...result.otherOffers, [refOf(offer)]: [...rest, live] } })
        return
      }
      const selection: Selection = { ...picked, offer: live, offerToken: signed.token, priceTomans: live.priceTomans,
        priceUpdatedAt: live.fetchedAt, partId: signed.partId ?? picked.partId }
      const saved = (offer.priceTomans - live.priceTomans) * Math.max(picked.quantity ?? 1, 1)
      const next = withAlternative(result, slot, { selection, deltaTomans: -saved })
      const review = await api.review(next.selections)
      if (id !== swaps.current) return
      setResult({
        ...next, review,
        otherOffers: { ...next.otherOffers, [refOf(live)]: [offer, ...rest] },
        alternatives: { ...next.alternatives, [slot]: (next.alternatives[slot] ?? []).map(option => ({ ...option, deltaTomans: option.deltaTomans + saved })) },
      })
    } catch {
      if (id === swaps.current) setError(t('errors.shop_unavailable'))
    } finally {
      if (id === swaps.current) setChecking(false)
    }
  }

  async function swap(slot: string, index: number) {
    if (!result || checking) return
    const options = result.alternatives[slot] ?? []
    const chosen = options[index]
    const picked = result.selections[slotsOf(result).indexOf(slot)]
    if (!chosen || !picked) return
    // The pick that was swapped out stays on offer, priced against the new pick.
    const swapped: Alternative[] = options.map((option, i) => i === index
      ? { selection: picked, deltaTomans: -chosen.deltaTomans }
      : { ...option, deltaTomans: option.deltaTomans - chosen.deltaTomans })
    const next = withAlternative(result, slot, chosen)
    // The server checked each alternative alone; the combination of swaps is checked again before it is shown.
    const id = ++swaps.current
    setChecking(true)
    setError('')
    try {
      const review = await api.review(next.selections)
      if (id !== swaps.current) return
      const rules = review.checks.filter(check => check.status === 'mismatch').map(check => check.rule as string)
      const kept = (result.failures ?? []).filter(failure => failure === 'display_output')
      const failures = [...rules, ...kept, ...(next.failures ?? []).filter(failure => failure === 'budget')]
      setResult({
        ...next, review, failures: failures.length ? failures : undefined, passing: failures.length === 0,
        alternatives: { ...next.alternatives, [slot]: swapped },
      })
    } catch {
      if (id === swaps.current) setError(t('interview.unavailable'))
    } finally {
      if (id === swaps.current) setChecking(false)
    }
  }

  function nameOf(selection: Selection) {
    const part = catalog.find(item => item.id === selection.catalogId)
    if (part) return `${part.manufacturer} ${part.model}`
    return selection.customName || selection.offer?.title || '—'
  }

  /** What other shops ask for the same part, each row a link to that shop. */
  function otherShopPrices(slot: string, offer: Offer, others: Offer[], count: number) {
    return <section className="interview-offers" data-testid="interview-offers">
      <h3 className="offers-title">{t('interview.otherShops')}</h3>
      <ul className="offer-list">
        {others.map(other => {
          // A shop that lists the part with no price now is shown as out of stock.
          const priced = other.priceTomans !== null && other.inStock
          const more = !priced || offer.priceTomans === null ? null : (other.priceTomans! - offer.priceTomans) * count
          return <OfferLine key={`${other.shop}:${other.listingId}`} shop={other.shop} url={other.url} title={other.title}
            priceTomans={priced ? other.priceTomans! * count : null} inStock={priced} difference={more} outTestId="interview-offer-out">
            {more !== null && more < 0 && <button type="button" className="button primary small" data-testid="interview-switch-shop"
              disabled={checking} onClick={() => void switchShop(slot, offer, others, other)}>
              {t('builder.price.switchTo', { shop: shopName(other.shop) })}</button>}
          </OfferLine>
        })}
      </ul>
    </section>
  }

  function delta(amount: number) {
    return <bdi>{t('interview.delta', { amount: `${amount < 0 ? '−' : '+'}${formatToman(Math.abs(amount))}` })}</bdi>
  }

  function chip(label: string, pressed: boolean, onClick: () => void, disabled = false) {
    return <button key={label} type="button" className="button secondary step-option" data-testid="step-option"
      aria-pressed={pressed} disabled={busy || disabled} onClick={onClick}>{label}</button>
  }

  function size(gb: number) {
    return gb >= 1000 && gb % 1000 === 0 ? t('interview.steps.tb', { n: formatNumber(gb / 1000) }) : t('interview.steps.gb', { n: formatNumber(gb) })
  }

  function marked(label: string, recommended: boolean) {
    return recommended ? `${label} · ${t('interview.steps.recommended')}` : label
  }

  function brandName(group: BrandGroup, id: string) {
    return choices?.groups[group]?.brands.find(brand => brand.id === id)?.name ?? brandNames[id] ?? ''
  }

  /** "All except A, B", or "" when the group excludes nothing. */
  function exceptText(group: BrandGroup, excluded: string[] = []) {
    if (!excluded.length) return ''
    return t('interview.steps.exceptList', { brands: excluded.map(id => brandName(group, id) || id).join(t('interview.steps.listSeparator')) })
  }

  /** Brand chips for a part, from the brands live shop results name. */
  function brandGroup(group: BrandGroup, label: string) {
    const value = answers[brandFields[group]]
    const excluded = answers.excludedBrands[group] ?? []
    const brands: Brand[] = [...(choices?.groups[group]?.brands ?? [])]
    for (const id of [value, ...excluded]) {
      if (id && !brands.some(brand => brand.id === id)) brands.push({ id, name: brandName(group, id) || id })
    }
    return <div key={group} className="step-group" data-testid={`step-group-${group}-brand`}>
      <span className="field-hint">{label}</span>
      <BrandChips brands={brands} value={value} excluded={excluded} disabled={busy} chip={chip}
        onChange={(brand, out) => chooseBrands(group, brand, out)} />
    </div>
  }

  /** A part's makers, folded to one line that names the choice, so four long lists fit one step. */
  function makerGroup(group: BrandGroup, label: string) {
    const value = answers[brandFields[group]]
    const picked = value ? brandName(group, value) || value : exceptText(group, answers.excludedBrands[group])
    return <details key={group} className="step-drive step-maker" data-testid={`step-maker-${group}`}>
      <summary><span>{label}</span> <span className="muted"><bdi>{picked || t('interview.steps.noPreference')}</bdi></span></summary>
      {brandGroup(group, t('interview.steps.brand'))}
    </details>
  }

  /** Capacity chips for a drive, from what shop sells now in the chosen brand, with the lowest price. */
  function capacityGroup(group: 'ssd' | 'hdd', brand: string, value: number, recommended: number | undefined, choose: (gb: number) => void) {
    const capacities = capacitiesOf(choices, group, brand, answers.excludedBrands[group])
    return <div className="step-group" data-testid={`step-group-${group}-size`}>
      <span className="field-hint">{t('interview.steps.capacity')}</span>
      {capacities.length > 0
        ? <div className="step-options">
          {capacities.map(capacity => chip(marked(t('interview.steps.sizeFrom', { size: size(capacity.gb), amount: formatToman(capacity.fromTomans) }),
            capacity.gb === recommended), value === capacity.gb, () => choose(capacity.gb)))}
        </div>
        : choicesState !== 'loading' && <p className="field-hint" data-testid="step-no-sizes">{t('interview.steps.noSizes')}</p>}
    </div>
  }

  const choicesNote = choicesState === 'loading'
    ? <p className="field-hint" data-testid="step-choices-loading"><span className="spinner" aria-hidden="true" /> {t('interview.steps.choicesLoading')}</p>
    : choicesState === 'failed' ? <p className="field-hint" data-testid="step-choices-failed">{t('interview.steps.choicesFailed')}</p> : null

  if (result) {
    return <section className="container page interview" aria-labelledby="interview-title">
      <div className="interview-result" data-testid="interview-result">
        <header className="interview-summary card">
        <h1 id="interview-title" className="interview-result-title">
          {t('interview.resultTitle', { total: formatToman(result.totalTomans), budget: formatToman(result.budgetTomans) })}
        </h1>
        {asked && <p className="interview-prefs muted" data-testid="interview-prefs">
          {t('interview.tier', { tier: t(`interview.tiers.${asked.tier}`) })}
          {[asked.cpuBrand, asked.gpuBrand].filter(brand => brand && brandNames[brand])
            .map(brand => <span key={brand}> · <bdi>{brandNames[brand]}</bdi></span>)}
          {([['motherboard', asked.boardBrand], ['memory', asked.memoryBrand], ['ssd', asked.ssdBrand], ['hdd', asked.hddBrand],
            ['graphics', asked.gpuMaker], ['power', asked.powerBrand], ['case', asked.caseBrand], ['cooler', asked.coolerBrand]] as const)
            .filter(([group, brand]) => brand && brandName(group, brand))
            .map(([group, brand]) => <span key={group}> · <bdi>{brandName(group, brand)}</bdi></span>)}
          {(Object.keys(brandFields) as BrandGroup[]).filter(group => asked.excludedBrands[group]?.length)
            .map(group => <span key={`except-${group}`}> · <bdi>{exceptText(group, asked.excludedBrands[group])}</bdi></span>)}
        </p>}
        </header>
        <ul className="interview-parts">
          {result.selections.map((selection, i) => {
            const slot = slotsOf(result)[i]
            const price = priceOf(selection)
            const count = selection.quantity && selection.quantity > 1 ? selection.quantity : 1
            const options = result.alternatives[slot] ?? []
            const why = result.why[slot]
            const offer = selection.offer
            const ref = offer ? `${offer.shop}:${offer.listingId}` : ''
            const others = offer ? (result.otherOffers?.[ref]?.length ? result.otherOffers[ref] : laterOffers[ref] ?? []) : []
            return <li key={slot} className="interview-part" data-testid={`interview-part-${slot}`}>
              <div className="interview-part-head">
                <ProductImage src={offer?.image} size={72} />
                <div>
                  <span className="interview-part-category">{slot === hddSlot ? t('interview.steps.hdd') : t(`categories.${selection.category}.name`)}</span>
                  <strong className="interview-part-name"><bdi>{nameOf(selection)}</bdi></strong>
                  <span className="interview-part-tags">
                    {count > 1 && <span className="pill" data-testid="interview-quantity">{t('summary.times', { n: formatNumber(count) })}</span>}
                    {offer && (offer.inStock
                      ? <span className="pill ok">{t('interview.inStock')}</span>
                      : <span className="pill warn">{t('builder.price.outOfStock')}</span>)}
                    {selection.aiFields?.length ? <span className="ai-mark" role="img" title={t('builder.ai.mark')} aria-label={t('builder.ai.mark')}><Icon name="sparkle" size="sm" /></span> : null}
                    <SpecSourceLink sourceUrl={selection.sourceUrl} fieldSources={selection.fieldSources} />
                  </span>
                </div>
              </div>
              <div className="interview-part-meta">
                {price !== null && price !== undefined ? <span className="money"><bdi>{formatToman(price * count)}</bdi></span> : <span className="muted">{t('builder.price.unavailable')}</span>}
                {offer?.priceTomans != null && others.some(other => other.priceTomans !== null && other.inStock)
                  && others.every(other => other.priceTomans === null || !other.inStock || other.priceTomans > offer.priceTomans!)
                  && <BestTag testId="cheapest-offer">{t('builder.price.cheapest')}</BestTag>}
                {offer && <BuyLink testId="interview-price-source" shop={offer.shop} url={offer.url} available={offer.inStock && offer.priceTomans !== null} strong productName={nameOf(selection)}>
                  <ShopMark code={offer.shop} />
                </BuyLink>}
              </div>
              {offer && others.length > 0 && otherShopPrices(slot, offer, others, count)}
              {why && <p className="interview-why" data-testid="interview-why"><span>{t('interview.why')}</span>{why}</p>}
              {options.length > 0 && <section className="interview-alternatives">
                <h3 className="offers-title">{t('interview.alternatives')}</h3>
                <ul>
                  {options.map((option, index) => {
                    const other = option.selection.offer
                    return <li key={index}>
                      <button type="button" className="interview-alternative"
                        data-testid="interview-alternative" disabled={checking} onClick={() => void swap(slot, index)}>
                        <span className="interview-alternative-name"><bdi>{nameOf(option.selection)}</bdi><small>{delta(option.deltaTomans)}</small></span>
                        <span className="part-choose">{t('interview.swap')}</span>
                      </button>
                      {other && <BuyLink shop={other.shop} url={other.url} available={other.inStock && other.priceTomans !== null} productName={nameOf(option.selection)}>
                        <ShopMark code={other.shop} />
                      </BuyLink>}
                    </li>
                  })}
                </ul>
              </section>}
            </li>
          })}
        </ul>
        {result.tips?.some(tip => (tipIds as readonly string[]).includes(tip)) && <div className="interview-tips">
          <span className="field-hint">{t('interview.tips')}</span>
          <ul data-testid="interview-tips">
            {result.tips.filter((tip): tip is typeof tipIds[number] => (tipIds as readonly string[]).includes(tip))
              .map(tip => <li key={tip}>{t(`interview.tip.${tip}`)}</li>)}
          </ul>
        </div>}
        {error && <p className="field-error" role="alert" data-testid="interview-error">{error}</p>}
        {result.passing && result.shortTomans > 0 && <p className="pill warn interview-short" data-testid="interview-short">
          {t('interview.short', { amount: formatNumber(result.shortTomans) })}
        </p>}
        {result.passing
          ? <p className="pill ok interview-checks"><Icon name="check" size="sm" />{t('landing.presetChecks')}</p>
          : <div className="interview-failed" role="alert" data-testid="interview-failed">
            <p className="interview-failed-title"><StatusIcon status="mismatch" />
              {(result.failures ?? []).every(failure => failure === 'budget') ? t('interview.overBudget') : t('interview.failed')}</p>
            <ul data-testid="interview-failures">
              {(result.failures ?? []).map(failure => {
                const check = result.review.checks.find(item => item.rule === failure)
                return <li key={failure} data-testid="interview-failure" data-rule={failure}>
                  {failure === 'budget'
                    ? <strong data-testid="interview-short">{t('interview.short', { amount: formatNumber(result.shortTomans) })}</strong>
                    : check
                    ? <><strong>{t(`checks.${check.rule}.name`)}</strong>
                      {check.actual && check.expected && <span dir="auto">: {t(`checks.${check.rule}.detail`, { actual: check.actual, expected: check.expected })}</span>}</>
                    : failure === 'display_output' ? t('interview.failure.displayOutput') : t('interview.failure.other')}
                </li>
              })}
            </ul>
            {result.problem && <p className="interview-problem" data-testid="interview-problem">
              <span className="field-hint">{t('interview.aiReason')}: </span><span dir="auto">{result.problem}</span>
            </p>}
            <p className="field-hint">{t('interview.failedHint')}</p>
          </div>}
        <div className="interview-actions">
          <button type="button" className="button primary" data-testid="interview-use" disabled={using || checking} onClick={() => void use(result)}>{t('interview.use')}</button>
          <button type="button" className="button secondary" data-testid="interview-restart" onClick={restart}>{t('interview.restart')}</button>
        </div>
      </div>
    </section>
  }

  let title: string
  let body: ReactNode
  switch (current) {
    case 'use':
      title = t('interview.steps.useTitle')
      body = <div className="step-options">{uses.map(use => chip(t(`interview.steps.use.${use}`), answers.use === use, () => chooseUse(use)))}</div>
      break
    case 'detail':
      title = t(answers.use === 'gaming' ? 'interview.steps.detailGaming' : 'interview.steps.detailWork')
      body = <div className="step-options">
        {(answers.use ? details[answers.use] : []).map(detail => chip(t(`interview.steps.detail.${detail}`), answers.detail === detail, () => chooseDetail(detail)))}
      </div>
      break
    case 'budget': {
      title = t('interview.steps.budget')
      const guide = guideFor(answers)
      const typed = parseMillions(budgetText)
      body = <>
        {guide && <div className="step-levels" data-testid="step-levels">
          {tiers.map(tier => <button key={tier} type="button" className="button secondary step-option step-level" data-testid="step-option"
            data-tier={tier} aria-pressed={!budgetText && answers.budgetTomans === guide[tier] * 1_000_000} disabled={busy}
            onClick={() => chooseLevel(tier, guide[tier])}>
            <span className="step-level-name">{t(`interview.tiers.${tier}`)}</span>
            <span className="step-level-amount">{t('interview.steps.budgetAbout', { amount: formatNumber(guide[tier]) })}</span>
            <span className="step-level-hint">{t(`interview.steps.levelHint.${tier}`)}</span>
          </button>)}
        </div>}
        {guide && <p className="field-hint" data-testid="step-budget-guide">{t('interview.steps.budgetGuide')}</p>}
        <div className="field step-budget">
          <label htmlFor="step-budget">{t('interview.steps.budgetCustom')}</label>
          <input id="step-budget" data-testid="step-budget-input" inputMode="numeric" value={budgetText} disabled={busy}
            onChange={event => typeBudget(event.target.value)} aria-invalid={budgetInvalid || undefined} />
          {budgetInvalid && <span className="field-error" data-testid="step-budget-hint">
            {t('interview.steps.budgetHint', { max: formatNumber(maxBudgetMillions) })}
          </span>}
          {!budgetInvalid && typed > 0 && guide && <span className="field-hint" data-testid="step-budget-level">
            {typed < guide.economy
              ? t('interview.steps.budgetLow', { amount: formatNumber(guide.economy) })
              : t('interview.steps.budgetLevel', { tier: t(`interview.tiers.${tierOf(typed, guide)}`) })}
          </span>}
        </div>
      </>
      break
    }
    case 'brands':
      title = t('interview.steps.brands')
      body = <>
        {answers.use !== 'office' && <div className="step-group" data-testid="step-group-cpu">
          <span className="field-hint">{t('interview.steps.cpuBrand')}</span>
          <div className="step-options">
            {cpuBrands.map(brand => chip(brand ? brandNames[brand] : t('interview.steps.noPreference'), answers.cpuBrand === brand, () => update({ cpuBrand: brand })))}
          </div>
        </div>}
        {graphics && <div className="step-group" data-testid="step-group-gpu">
          <span className="field-hint">{t('interview.steps.gpuBrand')}</span>
          <div className="step-options">
            {gpuBrands.map(brand => chip(brand ? brandNames[brand] : t('interview.steps.noPreference'), answers.gpuBrand === brand, () => update({ gpuBrand: brand })))}
          </div>
          {answers.use === 'work' && answers.detail === 'ai' && <p className="field-hint">{t('interview.steps.aiReason')}</p>}
        </div>}
        {brandGroup('motherboard', t('interview.steps.boardBrand'))}
        {choicesNote}
      </>
      break
    case 'memory': {
      title = t('interview.steps.memory')
      const rec = choices?.recommended
      body = <>
        <div className="step-group" data-testid="step-group-memory-size">
          <span className="field-hint">{t('interview.steps.memorySize')}</span>
          <div className="step-options">
            {memorySizes.map(gb => chip(marked(size(gb), gb === rec?.memoryGB), answers.memoryGB === gb, () => chooseMemory(gb)))}
          </div>
        </div>
        {answers.memoryGB > 0 && <div className="step-group" data-testid="step-group-memory-layout">
          <span className="field-hint">{t('interview.steps.memoryLayout')}</span>
          <div className="step-options">
            {layoutsFor(answers.memoryGB).map(sticks => chip(
              marked(t('interview.steps.memoryLayoutOption', { sticks: formatNumber(sticks), size: size(answers.memoryGB / sticks) }), sticks === recommendedSticks(answers.memoryGB)),
              answers.memorySticks === sticks, () => update({ memorySticks: sticks })))}
          </div>
          <p className="field-hint">{t('interview.steps.memoryHint')}</p>
        </div>}
        {brandGroup('memory', t('interview.steps.memoryBrand'))}
        {choicesNote}
      </>
      break
    }
    case 'storage': {
      title = t('interview.steps.storage')
      const rec = choices?.recommended
      body = <>
        <div className="step-group" data-testid="step-group-storage-layout">
          <div className="step-options">
            {storageLayouts.map(layout => chip(t(`interview.steps.storageLayout.${layout}`), answers.storage === layout, () => chooseStorage(layout)))}
          </div>
          {split && <p className="field-hint">{t('interview.steps.storageSplitHint')}</p>}
        </div>
        <fieldset className="step-drive" data-testid="step-drive-ssd">
          <legend>{t('interview.steps.ssd')}</legend>
          {brandGroup('ssd', t('interview.steps.brand'))}
          {capacityGroup('ssd', answers.ssdBrand, answers.ssdGB, split ? rec?.splitSsdGB : rec?.ssdGB, ssdGB => update({ ssdGB }))}
        </fieldset>
        {split && <fieldset className="step-drive" data-testid="step-drive-hdd">
          <legend>{t('interview.steps.hdd')}</legend>
          {brandGroup('hdd', t('interview.steps.brand'))}
          {capacityGroup('hdd', answers.hddBrand, answers.hddGB, rec?.hddGB, hddGB => update({ hddGB }))}
        </fieldset>}
        {choicesNote}
      </>
      break
    }
    case 'makers':
      title = t('interview.steps.makers')
      body = <>
        {graphics && makerGroup('graphics', t('interview.steps.gpuMaker'))}
        {makerGroup('power', t('interview.steps.powerBrand'))}
        {makerGroup('case', t('interview.steps.caseBrand'))}
        {makerGroup('cooler', t('interview.steps.coolerBrand'))}
        {choicesNote}
      </>
      break
    default:
      title = t('interview.steps.priorities')
      body = <>
        <div className="step-options">
          {priorityIds.map(id => chip(t(`interview.steps.priority.${id}`), answers.priorities.includes(id), () => togglePriority(id)))}
        </div>
        <div className="field">
          <label htmlFor="step-note">{t('interview.steps.note')}</label>
          <textarea id="step-note" data-testid="step-note" rows={2} value={answers.note} disabled={busy} placeholder={t('interview.steps.notePlaceholder')}
            onChange={event => update({ note: Array.from(event.target.value).slice(0, maxNoteRunes).join('') })} />
        </div>
      </>
  }

  return <section className="container page interview" aria-labelledby="interview-title">
    <header className="start-head">
      <button type="button" className="button ghost" onClick={onCancel}><Icon name="back" size="sm" />{t('common.back')}</button>
      <h1 id="interview-title">{t('interview.startTitle')}</h1>
    </header>
    <div className="interview-steps card">
      <div className="step-meter">
        <p className="step-progress muted" data-testid="step-progress">
          {t('interview.steps.progress', { current: formatNumber(at + 1), total: formatNumber(steps.length) })}
        </p>
        <span className="progress-track" aria-hidden="true"><i style={{ inlineSize: ((at + 1) / steps.length) * 100 + '%' }} /></span>
      </div>
      <h2 className="step-title">{title}</h2>
      {body}
      {step >= 0 && <ol className="interview-progress" data-testid="interview-progress">
        <p className="muted">{t('interview.waitTime')}</p>
        {progressKeys.map((key, index) => <li key={key} className={index < step ? 'done' : index === step ? 'now' : undefined}>
          {index < step ? <Icon name="check" size="sm" /> : index === step ? <span className="spinner" aria-hidden="true" /> : <span className="interview-pending" aria-hidden="true" />}
          {t(key)}
        </li>)}
      </ol>}
      {error && <p className="field-error" role="alert" data-testid="interview-error">{error}</p>}
      {shortAt > 0 && <div className="step-group" role="alert" data-testid="interview-budget-short">
        <p className="field-error">{t(answers.memoryGB > 16 ? 'interview.budgetShortMemory' : 'interview.budgetShort', { amount: formatToman(shortAt) })}</p>
        <button type="button" className="button secondary step-more" data-testid="step-build-anyway" disabled={busy}
          onClick={() => void build(true)}>{t('interview.buildAnyway')}</button>
      </div>}
      <div className="step-nav">
        {at > 0 && <button type="button" className="button secondary" data-testid="step-back" disabled={busy}
          onClick={() => { setError(''); setShortAt(0); setAt(value => value - 1) }}>{t('interview.steps.previous')}</button>}
        {last
          ? <button type="button" className="button primary" data-testid="step-build" disabled={busy || !ready} onClick={() => void build()}>{t('interview.steps.build')}</button>
          : <button type="button" className="button primary" data-testid="step-next" disabled={busy || !ready}
            onClick={() => { setError(''); setAt(value => value + 1) }}>{t('interview.steps.next')}</button>}
      </div>
    </div>
  </section>
}
