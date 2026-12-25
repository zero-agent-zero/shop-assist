import { useEffect, useMemo, useRef, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { Icon } from '../components/Icon'
import { useI18n } from '../i18n'
import {
  api, categories, categoryFields, errorCode, isUnauthenticated, quoteFailed, ruleCategories,
  type Account, type Category, type Cheaper, type Part, type QuotedOffer, type Review, type SignedOffer, type Specs, type Suggestion, type SuggestResult,
} from '../lib/api'
import {
  amountValue, categoryOf, driveSlots, emptyDraft, fromSelections, isCustomIncomplete, nextDriveSlot, readDraft, rememberDraft, slotOrder,
  fromShopProduct, fromSuggestion, resolvedParts, withCatalogSpecs, toSelections, withShopPrice, withEditedSpecs, withManualPrice, withoutSlot, withSpecNote, withSpecRead,
  type Draft, type DraftPart, type Slot,
} from '../lib/draft'
import { navigate, useLocation } from '../lib/router'
import { DriveList } from './builder/DriveList'
import { PartStep, type AiActions, type ShopActions } from './builder/PartStep'
import { ReviewStep } from './builder/ReviewStep'
import { Interview } from './builder/Interview'
import { StartScreen } from './builder/StartScreen'
import { Summary } from './builder/Summary'
import { SignInForm } from './SignIn'

const reviewIndex = categories.length
const mobileQuery = '(max-width: 1023px)'
/** The most items the quote endpoint accepts in one request. */
const quoteBatch = 10

export function Builder() {
  const { t, tp, formatNumber, formatToman } = useI18n()
  const { query } = useLocation()
  const [initialId] = useState(() => query.get('id') ?? '')
  const [restoredDraft] = useState(() => initialId ? null : readDraft())
  const [resuming] = useState(() => query.get('resume') === '1' && restoredDraft !== null)
  const [startParam] = useState(() => query.get('start') === '1')

  const [buildId, setBuildId] = useState(initialId)
  const [draft, setDraft] = useState<Draft>(restoredDraft ?? emptyDraft)
  const [started, setStarted] = useState(() => Boolean(initialId || restoredDraft || startParam))
  const [snapshot, setSnapshot] = useState('')
  const [shareToken, setShareToken] = useState<string>()
  const [shareBusy, setShareBusy] = useState(false)
  const [catalog, setCatalog] = useState<Part[]>()
  const [shopsEnabled, setShopsEnabled] = useState(false)
  /** The last refresh's "cheaper elsewhere" hints; applied only when the user switches. */
  const [cheaper, setCheaper] = useState<Partial<Record<Slot, Cheaper>>>({})
  const [aiSpecs, setAiSpecs] = useState(false)
  const [interviewEnabled, setInterviewEnabled] = useState(false)
  const [interviewing, setInterviewing] = useState(false)
  /** Slots whose spec read is running; each has its controller in specReads. */
  const [reading, setReading] = useState<Slot[]>([])
  const specReads = useRef<Partial<Record<Slot, AbortController>>>({})
  const [account, setAccount] = useState<Account | null>()
  const [loadError, setLoadError] = useState('')
  const [retry, setRetry] = useState(0)
  const [step, setStep] = useState(() => resuming ? categories.length : 0)
  const [review, setReview] = useState<Review>()
  const [reviewError, setReviewError] = useState('')
  const [suggestions, setSuggestions] = useState<Suggestion[]>()
  const [notice, setNotice] = useState(restoredDraft ? t('builder.draftRestored') : '')
  const [saveNotice, setSaveNotice] = useState('')
  const [saveError, setSaveError] = useState('')
  const [saving, setSaving] = useState(false)
  const [signInOpen, setSignInOpen] = useState(false)
  const [reauth, setReauth] = useState(false)
  const [confirmClear, setConfirmClear] = useState(false)
  const [sheetOpen, setSheetOpen] = useState(false)
  const nameInput = useRef<HTMLInputElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const rail = useRef<HTMLElement>(null)
  const sheet = useRef<HTMLDialogElement>(null)

  const selections = useMemo(() => toSelections(draft), [draft])
  const selectionKey = JSON.stringify(selections)
  const dirty = Boolean(buildId) && snapshot !== JSON.stringify(draft)
  const category = categories[step] as Category | undefined
  /** The drive the storage step edits; drive 1 unless another was opened. */
  const [openDrive, setActiveDrive] = useState<Slot>('storage')
  // Drives fill from the first slot, so an opened drive past the first empty one (after a clear or a load) falls back to drive 1.
  const firstEmptyDrive = driveSlots.findIndex(item => !draft.parts[item])
  const activeDrive = firstEmptyDrive < 0 || driveSlots.indexOf(openDrive) <= firstEmptyDrive ? openDrive : 'storage'
  const slot: Slot | undefined = category === 'storage' ? activeDrive : category

  // Load the catalog, account and (when editing) the saved build together.
  useEffect(() => {
    const controller = new AbortController()
    setLoadError('')
    Promise.all([
      api.catalog(controller.signal),
      api.me(controller.signal).catch(failure => {
        if (isUnauthenticated(failure)) return null
        throw failure
      }),
      initialId ? api.build(initialId, controller.signal) : Promise.resolve(null),
      (() => {
        const ids = [...new Set(Object.values(restoredDraft?.parts ?? {})
          .filter(part => part.source !== 'custom' && !part.name.trim()).map(part => part.source))]
        return ids.length ? api.legacyCatalog(ids, controller.signal) : Promise.resolve([])
      })(),
      // Without the feature flag the builder still works: manual prices only.
      api.features(controller.signal).catch(() => ({ shops: [] as string[], aiSpecs: false, interview: false })),
    ]).then(([parts, current, saved, legacy, features]) => {
      const catalogParts = parts
      setShopsEnabled(features.shops.length > 0)
      setAiSpecs(features.shops.length > 0 && features.aiSpecs)
      setInterviewEnabled(features.interview)
      setCatalog(parts)
      setAccount(current)
      if (saved) {
        const loaded = withCatalogSpecs(fromSelections(saved.name, saved.budgetTomans, saved.selections), parts)
        setDraft(loaded)
        setSnapshot(JSON.stringify(loaded))
        setShareToken(saved.shareToken || undefined)
        setStep(reviewIndex)
      } else if (legacy.length) {
        const byId = new Map(legacy.map(part => [part.id, part]))
        setDraft(current => {
          const parts = { ...current.parts }
          for (const target of slotOrder) {
            const item = parts[target]
            const retired = item && byId.get(item.source)
            if (item && retired) {
              parts[target] = { ...item, name: [retired.manufacturer, retired.model].filter(Boolean).join(' '), specs: retired.specs }
            }
          }
          return withCatalogSpecs({ ...current, parts }, catalogParts)
        })
      } else {
        setDraft(current => withCatalogSpecs(current, catalogParts))
      }
    }).catch(failure => {
      if (!controller.signal.aborted) setLoadError(t(`errors.${errorCode(failure)}`))
    })
    return () => controller.abort()
  }, [initialId, restoredDraft, retry])

  // Drop one-time flags from the address after returning from sign-in or an empty build link.
  useEffect(() => {
    if (resuming || startParam) navigate('/builder', { replace: true })
  }, [resuming, startParam])

  // Stop every running spec read when the builder goes away.
  useEffect(() => () => Object.values(specReads.current).forEach(controller => controller?.abort()), [])

  // Keep unsaved guest work in this browser.
  useEffect(() => {
    if (!buildId) rememberDraft(draft)
  }, [draft, buildId])

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  // Server-side review: totals, rules and power for the current selections.
  useEffect(() => {
    if (!catalog) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      api.review(JSON.parse(selectionKey), controller.signal)
        .then(result => { setReview(result); setReviewError('') })
        .catch(failure => { if (!controller.signal.aborted) setReviewError(t(`errors.${errorCode(failure)}`)) })
    }, 160)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [catalog, selectionKey])

  // Fit hints for every option in the current step.
  useEffect(() => {
    if (!catalog || !category) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      api.suggestions(category, JSON.parse(selectionKey), controller.signal)
        .then(setSuggestions)
        .catch(() => { if (!controller.signal.aborted) setSuggestions(undefined) })
    }, 160)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [catalog, category, selectionKey])

  // The summary sheet is a native modal dialog: focus is trapped and Escape closes it.
  useEffect(() => {
    const dialog = sheet.current
    if (!dialog) return
    if (sheetOpen && !dialog.open) dialog.showModal()
    if (!sheetOpen && dialog.open) dialog.close()
  }, [sheetOpen])

  const conflicts = useMemo(() => {
    const flagged = new Set<Category>()
    review?.checks.filter(check => check.status === 'mismatch')
      .forEach(check => ruleCategories[check.rule].forEach(item => draft.parts[item] && flagged.add(item)))
    return [...flagged]
  }, [review, draft.parts])
  const conflictCount = review?.checks.filter(check => check.status === 'mismatch').length ?? 0

  const installed: Partial<Record<Category, string>> = {}
  for (const item of slotOrder) {
    const part = draft.parts[item]
    if (!part || isCustomIncomplete(part)) continue
    const key = part.source + ':' + part.name
    const category = categoryOf(item)
    installed[category] = installed[category] ? installed[category] + ' + ' + key : key
  }
  const installedCount = Object.keys(installed).length

  function goTo(index: number) {
    setStep(Math.max(0, Math.min(reviewIndex, index)))
    setSuggestions(undefined)
    setSheetOpen(false)
    // Bring the new step's heading into view without jumping past the header.
    // Scroll the window only vertically: scrollIntoView would also shift an RTL page sideways.
    window.requestAnimationFrame(() => {
      const target = panel.current
      if (!target) return
      const top = target.getBoundingClientRect().top
      const offset = parseFloat(getComputedStyle(target).scrollMarginBlockStart) || 0
      if (top < 0 || window.matchMedia(mobileQuery).matches) window.scrollTo({ top: Math.max(0, window.scrollY + top - offset) })
    })
  }

  // Keep the current step's chip visible in the horizontal rail on small screens.
  useEffect(() => {
    const list = rail.current?.querySelector('ol')
    const chip = list?.querySelector('[aria-current="step"]')
    if (!list || !chip || list.scrollWidth <= list.clientWidth) return
    const box = list.getBoundingClientRect()
    const item = chip.getBoundingClientRect()
    if (item.left < box.left) list.scrollLeft += item.left - box.left - 16
    else if (item.right > box.right) list.scrollLeft += item.right - box.right + 16
  }, [step, started])

  function edit(update: (current: Draft) => Draft) {
    setNotice('')
    setSaveNotice('')
    setDraft(update)
  }

  function setPart(target: Slot, part?: DraftPart) {
    edit(current => {
      const parts = { ...current.parts }
      if (part) parts[target] = part
      else delete parts[target]
      return { ...current, parts }
    })
  }

  /** Updates one part from the latest draft, so a late result never overwrites newer edits. */
  function updatePart(target: Slot, update: (part: DraftPart) => DraftPart) {
    setDraft(current => {
      const part = current.parts[target]
      if (!part) return current
      const next = update(part)
      return next === part ? current : { ...current, parts: { ...current.parts, [target]: next } }
    })
  }

  function stopRead(target: Slot) {
    const controller = specReads.current[target]
    if (!controller) return
    controller.abort()
    delete specReads.current[target]
    setReading(current => current.filter(item => item !== target))
  }

  function stopAllReads() {
    slotOrder.forEach(stopRead)
  }

  /** Removes a part; removing a drive moves the later drives up, so their reads (keyed by slot) stop too. */
  function removePart(target: Slot) {
    const isDrive = categoryOf(target) === 'storage'
    const shifted = isDrive ? driveSlots.slice(driveSlots.indexOf(target)) : [target]
    shifted.forEach(stopRead)
    edit(current => withoutSlot(current, target))
    if (isDrive) {
      // The open drive moved up with the others; removing the open drive opens the one now in its place, or drive 1.
      const removed = driveSlots.indexOf(target)
      const open = driveSlots.indexOf(activeDrive)
      const remaining = driveSlots.filter(item => draft.parts[item]).length - 1
      const next = open > removed ? open - 1 : open === removed ? Math.min(removed, Math.max(remaining - 1, 0)) : open
      setActiveDrive(driveSlots[next])
    }
  }

  /** A new memory part keeps the build's count. */
  function keepCount(target: Slot, part: DraftPart): DraftPart {
    const quantity = categoryOf(target) === 'memory' ? draft.parts[target]?.quantity : undefined
    return quantity ? { ...part, quantity } : part
  }

  function setQuantity(target: Slot, quantity: number) {
    const current = draft.parts[target]
    if (!current) return
    const { quantity: _old, ...rest } = current
    setPart(target, quantity > 1 ? { ...rest, quantity } : rest)
  }

  function choose(target: Slot, part: Part) {
    if (part.ref && draft.parts[target]?.signed?.ref === part.ref) return
    stopRead(target)
    const fallback: DraftPart = {
      source: 'custom',
      name: part.model.trim().slice(0, 160),
      storedPartId: part.id,
      specs: part.specs,
      aiFields: part.aiFields,
      fieldSources: part.fieldSources,
      sourceUrl: Object.values(part.fieldSources ?? {}).includes('web') ? part.sourceUrl : undefined,
      price: '',
    }
    const selected = keepCount(target, fallback)
    setPart(target, selected)
    if (!shopsEnabled || !part.ref) return
    // A stored part nobody chose before may have no specs yet: read what is missing.
    const category = categoryOf(target)
    const read = aiSpecs && categoryFields[category].some(field => part.specs[field] === undefined) ? startRead(target) : undefined
    void api.shopQuote([{ ref: part.ref }]).then(result => {
      const signed = result.quotes[0]
      if (!signed) {
        if (read) endRead(target, read)
        return
      }
      if (read) readSpecs(target, signed, read)
      edit(current => current.parts[target] === selected
        ? { ...current, parts: { ...current.parts, [target]: withShopPrice(selected, signed) } }
        : current)
    }).catch(() => { if (read) endRead(target, read) /* The stored specs remain available with a manual price. */ })
  }

  function addCustom(target: Slot, name: string, specs: Specs) {
    const current = draft.parts[target]
    const custom = current?.source === 'custom' ? current : undefined
    if (custom && custom.name.trim() === name) {
      // Editing specs under the same name keeps the whole price, shop source included, and the marks of unchanged fields.
      setPart(target, { ...withEditedSpecs(custom, specs), name })
      return
    }
    // A new name is a different part: the price starts over, but specs the AI read keep their marks while unchanged.
    stopRead(target)
    const edited = custom ? withEditedSpecs(custom, specs) : undefined
    setPart(target, keepCount(target, { source: 'custom', name, specs, price: '', ...(edited?.aiFields ? { aiFields: edited.aiFields } : {}),
      fieldSources: edited?.fieldSources, sourceUrl: edited?.sourceUrl }))
  }

  /** Marks the part's specs as being read; stopRead or another read takes its place. */
  function startRead(target: Slot) {
    const controller = new AbortController()
    specReads.current[target] = controller
    setReading(current => [...current.filter(item => item !== target), target])
    return controller
  }

  function endRead(target: Slot, controller: AbortController) {
    if (specReads.current[target] !== controller) return
    delete specReads.current[target]
    setReading(current => current.filter(item => item !== target))
  }

  function readSpecs(target: Slot, signed: SignedOffer, controller: AbortController) {
    // A result applies while this is still the category's read: everything that replaces the part aborts it first.
    // Typing a price or switching to a manual price keeps the part, so the result still lands.
    const isCurrent = () => specReads.current[target] === controller
    if (!isCurrent()) return
    api.readSpecs(signed.token, categoryOf(target), controller.signal)
      .then(read => { if (isCurrent()) updatePart(target, part => withSpecRead(part, () => true, read)) })
      .catch(failure => {
        if (controller.signal.aborted || !isCurrent()) return
        updatePart(target, part => withSpecNote(part, () => true, errorCode(failure) === 'rate_limited' ? 'limited' : 'failed'))
      })
      .finally(() => endRead(target, controller))
  }

  /** Uses a shop product as a custom part and, when AI reading is on, reads its specs for the user to check. */
  function findInShops(target: Slot, signed: SignedOffer) {
    stopRead(target)
    clearCheaper(target)
    const needsSpecs = categoryFields[categoryOf(target)].length > 0
    setPart(target, keepCount(target, fromShopProduct(signed, aiSpecs || !needsSpecs ? undefined : 'manual')))
    if (!aiSpecs || !needsSpecs) return
    readSpecs(target, signed, startRead(target))
  }

  function setPrice(target: Slot, price: string) {
    const current = draft.parts[target]
    if (current) setPart(target, { ...withManualPrice(current), price })
  }

  function pickShop(target: Slot, signed: SignedOffer) {
    const current = draft.parts[target]
    if (!current) return
    clearCheaper(target)
    setPart(target, withShopPrice(current, signed))
  }

  function clearCheaper(target: Slot) {
    setCheaper(hints => {
      if (!hints[target]) return hints
      const { [target]: _removed, ...rest } = hints
      return rest
    })
  }

  /** Moves a part to the cheaper shop's offer of the same part, after fetching its signed quote. */
  async function switchShop(target: Slot): Promise<string> {
    const hint = cheaper[target]
    if (!hint) return ''
    try {
      const result = await api.shopQuote([{ ref: hint.ref }])
      const signed = result.quotes[0]
      if (!signed) return t('errors.shop_unavailable')
      pickShop(target, signed)
      return ''
    } catch (failure) {
      return t(`errors.${errorCode(failure)}`)
    }
  }

  function switchToManual(target: Slot) {
    const current = draft.parts[target]
    if (current) setPart(target, withManualPrice(current))
    clearCheaper(target)
  }

  /** Refreshes shop offers in batches. A failed item keeps its current price. */
  async function updateShops(targets: Slot[]): Promise<string> {
    const previous = new Map<string, string>()
    for (const target of targets) {
      const part = draft.parts[target]
      if (part?.signed) previous.set(part.signed.ref, part.signed.token)
    }
    const items = [...previous].map(([ref, token]) => ({ ref, previous: token }))
    const quotes: SignedOffer[] = []
    const failed: string[] = []
    try {
      for (let start = 0; start < items.length; start += quoteBatch) {
        const result = await api.shopQuote(items.slice(start, start + quoteBatch))
        quotes.push(...result.quotes)
        failed.push(...result.failed)
        applyQuotes(result.quotes)
        applyCheaper(result.quotes)
      }
    } catch (failure) {
      const code = errorCode(failure)
      if (code === 'shops_disabled') setShopsEnabled(false)
      return t(`errors.${code}`)
    }
    if (quoteFailed({ quotes, failed })) return t('errors.shop_unavailable')
    const failedParts = targets.filter(target => {
      const id = draft.parts[target]?.signed?.ref
      return id !== undefined && failed.includes(id)
    }).length
    return failedParts > 0 ? tp('builder.price.updateFailed', failedParts) : ''
  }

  /** Remembers which refreshed parts have a cheaper in-stock offer elsewhere; a refreshed part without one drops its hint. */
  function applyCheaper(quotes: QuotedOffer[]) {
    const byRef = new Map(quotes.map(quote => [quote.ref, quote.cheaper]))
    setCheaper(hints => {
      const next = { ...hints }
      for (const target of slotOrder) {
        const ref = draft.parts[target]?.signed?.ref
        if (ref === undefined || !byRef.has(ref)) continue
        const hint = byRef.get(ref)
        if (hint) next[target] = hint
        else delete next[target]
      }
      return next
    })
  }

  function applyQuotes(quotes: SignedOffer[]) {
    if (!quotes.length) return
    const byId = new Map(quotes.map(signed => [signed.ref, signed]))
    edit(current => {
      const parts = { ...current.parts }
      for (const target of slotOrder) {
        const part = parts[target]
        // Only parts still priced from the same product take the new quote.
        const signed = part?.signed ? byId.get(part.signed.ref) : undefined
        if (part && signed) parts[target] = withShopPrice(part, signed)
      }
      return { ...current, parts }
    })
  }

  const ai = (target: Slot): AiActions => ({
    enabled: shopsEnabled, reading: reading.includes(target), onFind: signed => findInShops(target, signed),
  })
  const shopActions: ShopActions = { enabled: shopsEnabled, onPick: pickShop, onManual: switchToManual, onUpdate: updateShops, cheaper, onSwitch: switchShop }

  /** Opens the step for a slot; a drive opens on the storage step as the drive being edited. */
  function editSlot(target: Slot) {
    if (categoryOf(target) === 'storage') setActiveDrive(target)
    goTo(categories.indexOf(categoryOf(target)))
  }

  function startEmpty() {
    setStarted(true)
    goTo(0)
  }

  async function useInterview(result: SuggestResult) {
    stopAllReads()
    // The interview may have added products to the stored parts list.
    void api.catalog().then(setCatalog, () => undefined)
    edit(current => fromSuggestion(result, current))
    setInterviewing(false)
    setStarted(true)
    goTo(reviewIndex)
  }

  function clearBuild() {
    stopAllReads()
    edit(current => ({ ...current, parts: {} }))
    setConfirmClear(false)
    setNotice(t('builder.cleared'))
    goTo(0)
  }

  async function save(current: Account | null | undefined = account) {
    // Saving waits for every spec read, so the saved build never misses specs that are still arriving.
    // The ref, not the render's state: a read may have started after this call's render (for example during sign-in).
    if (Object.keys(specReads.current).length > 0) {
      // Close the sign-in panel so the disabled "Reading specs…" save button shows instead of a swallowed click.
      setSignInOpen(false)
      if (step !== reviewIndex) goTo(reviewIndex)
      return
    }
    setSaveNotice('')
    setSaveError('')
    if (step !== reviewIndex) goTo(reviewIndex)
    if (!draft.name.trim()) {
      setSaveError(t('summary.nameRequired'))
      window.setTimeout(() => nameInput.current?.focus())
      return
    }
    const budget = amountValue(draft.budget)
    const badPrice = Object.values(draft.parts).some(part => part && Number.isNaN(amountValue(part.price)))
    if (badPrice || Number.isNaN(budget) || Object.values(draft.parts).some(isCustomIncomplete)) {
      setSaveError(t('summary.fixInputs'))
      return
    }
    if (!current) {
      // Guests sign in right here; the build stays on screen and saves once verified.
      rememberDraft(draft)
      setSignInOpen(true)
      return
    }
    setSaving(true)
    try {
      const saved = await api.save(buildId, { name: draft.name.trim(), budgetTomans: budget, selections })
      const loaded = fromSelections(saved.name, saved.budgetTomans, saved.selections)
      if (!buildId) rememberDraft(null)
      setDraft(loaded)
      setSnapshot(JSON.stringify(loaded))
      setReview(saved)
      setShareToken(saved.shareToken || undefined)
      setBuildId(saved.id)
      setSignInOpen(false)
      navigate('/builder?id=' + encodeURIComponent(saved.id), { replace: true })
      setSaveNotice(t('summary.saved'))
    } catch (failure) {
      if (isUnauthenticated(failure)) {
        if (buildId) setReauth(true)
        else {
          setAccount(null)
          rememberDraft(draft)
          setSignInOpen(true)
        }
        return
      }
      setSaveError(t(`errors.${errorCode(failure)}`))
    } finally {
      setSaving(false)
    }
  }

  async function signedInToSave() {
    const current = await api.me()
    setAccount(current)
    await save(current)
  }

  async function resumeAfterSignIn() {
    const current = await api.me()
    if (account && current.phone !== account.phone) {
      navigate('/profile')
      return
    }
    setAccount(current)
    setReauth(false)
    setSaveNotice(t('summary.reauthDone'))
  }

  async function toggleShare(on: boolean) {
    setShareBusy(true)
    setSaveError('')
    try {
      if (on) setShareToken((await api.share(buildId)).shareToken)
      else {
        await api.unshare(buildId)
        setShareToken(undefined)
        setSaveNotice(t('summary.shareRevoked'))
      }
    } catch (failure) {
      setSaveError(t(`errors.${errorCode(failure)}`))
    } finally {
      setShareBusy(false)
    }
  }

  async function copyList() {
    const lines = [t('summary.listHeader', { name: draft.name.trim() || t('summary.unnamed') }), '']
    const resolved = resolvedParts(draft, catalog ?? [])
    const driveCount = resolved.filter(part => part.category === 'storage').length
    for (const part of resolved) {
      const price = typeof part.lineTotal === 'number' && !Number.isNaN(part.lineTotal) ? ' — ' + formatToman(part.lineTotal) : ''
      const times = part.quantity > 1 ? ' ' + t('summary.times', { n: part.quantity }) : ''
      const name = t(`categories.${part.category}.name`)
      const heading = part.category === 'storage' && driveCount > 1 ? `${name} (${t('builder.drive', { n: driveSlots.indexOf(part.slot) + 1 })})` : name
      lines.push(`${heading}: ${part.label}${times}${price}`)
    }
    lines.push('', `${t('summary.total')}: ${formatToman(review?.totalTomans ?? 0)}`)
    try {
      await navigator.clipboard.writeText(lines.join('\n'))
      setSaveNotice(t('summary.copiedList'))
    } catch {
      setSaveError(t('errors.internal_error'))
    }
  }

  const stepLabel = t('builder.stepOf', { current: step + 1, total: reviewIndex + 1 })
  const psuWattage = (() => {
    const part = draft.parts.power
    if (!part) return undefined
    return catalog?.find(item => item.id === part.source)?.specs.wattage ?? part.specs.wattage
  })()

  if (loadError) {
    return <section className="container page narrow">
      <div className="panel empty-state">
        <Icon name="alert" size="lg" className="empty-icon bad" />
        <p className="field-error" role="alert">{loadError}</p>
        {initialId && account === null
          ? <a className="button primary" href={'/signin?next=' + encodeURIComponent('/builder?id=' + initialId)}>{t('nav.signIn')}</a>
          : <button className="button primary" type="button" onClick={() => setRetry(value => value + 1)}>{t('common.retry')}</button>}
      </div>
    </section>
  }
  if (!catalog) {
    return <section className="container page builder-loading" aria-busy="true">
      <p role="status" className="loading"><span className="spinner" aria-hidden="true" />{t('common.loading')}</p>
      <div className="skeleton" style={{ blockSize: 120 }} />
      <div className="skeleton" style={{ blockSize: 320 }} />
    </section>
  }
  if (interviewing) {
    return <Interview catalog={catalog} onUse={useInterview} onCancel={() => setInterviewing(false)} />
  }
  if (!started) {
    return <StartScreen interview={interviewEnabled} onEmpty={startEmpty} onInterview={() => setInterviewing(true)} />
  }

  const parts = resolvedParts(draft, catalog)
  // Missing prices count rows (each drive is one), so compare with the rows sent, not the categories filled.
  const showTotal = review && review.missingPrices < selections.length
  const statusText = buildId ? (dirty ? t('builder.statusUnsaved') : t('builder.statusSaved')) : t('builder.statusDraft')
  const caseLabel = installedCount === categories.length ? t('builder.caseComplete') : t('builder.caseLabel', { count: installedCount, total: categories.length })
  const selected = slot ? draft.parts[slot] : undefined
  const primaryLabel = category
    ? selected ? (step === reviewIndex - 1 ? t('builder.toReview') : t('builder.continue')) : t('builder.skip')
    : saving ? t('summary.saving') : reading.length > 0 ? t('builder.ai.waitToSave') : account ? t('summary.save') : t('summary.signInToSave')

  // The step's own button has room to name the part that comes next.
  const nextCategory = categories[step + 1] as Category | undefined
  const nextLabel = selected && nextCategory ? t('builder.continueTo', { name: t(`categories.${nextCategory}.name`) }) : primaryLabel
  /** The worst check the chosen part takes part in, ignoring those that wait for other parts. */
  const worst = (['mismatch', 'warning', 'match'] as const)
    .find(status => category && review?.checks.some(check => check.status === status && ruleCategories[check.rule]?.includes(category)))

  const summaryPanel = (idPrefix: string) => <>
    <div className="case-frame">
      <CaseVisual installed={installed} conflicts={conflicts} active={category} label={caseLabel}
        partLabel={(item, isIn) => isIn ? t('builder.editPart', { name: t(`categories.${item}.name`) }) : t('builder.emptySlot', { name: t(`categories.${item}.name`) })}
        slotName={item => t(`categories.${item}.name`)}
        onSelect={item => goTo(categories.indexOf(item))} />
    </div>
    <Summary idPrefix={idPrefix} review={review} reviewError={reviewError} budget={draft.budget}
      onBudget={budget => edit(current => ({ ...current, budget }))}
      partCount={installedCount} rowCount={selections.length} totalParts={categories.length} psuWattage={psuWattage} />
  </>

  return <section className="builder">
    <div className="container builder-top">
      <div className="builder-title">
        <h1>{draft.name.trim() || t('builder.title')}</h1>
        <p className={'builder-status' + (dirty ? ' is-dirty' : '')}>
          <span className="status-dot" aria-hidden="true" />{statusText}
        </p>
      </div>
      <div className="builder-progress" aria-hidden="true">
        <span className="num">{t('summary.progress', { count: installedCount, total: categories.length })}</span>
        <span className="progress-track"><i style={{ inlineSize: (installedCount / categories.length) * 100 + '%' }} /></span>
      </div>
      {interviewEnabled && <button type="button" className="text-button quiet" data-testid="interview-open"
        onClick={() => { setConfirmClear(false); setInterviewing(true) }}>
        <Icon name="sparkle" size="sm" />{t('interview.startTitle')}
      </button>}
      {installedCount > 0 && (confirmClear
        ? <div className="inline-confirm" role="group" aria-label={t('builder.clearConfirm')}>
          <span>{t('builder.clearConfirm')}</span>
          <button type="button" className="button danger small" onClick={clearBuild}>{t('builder.clearYes')}</button>
          <button type="button" className="button ghost small" onClick={() => setConfirmClear(false)}>{t('common.cancel')}</button>
        </div>
        : <button type="button" className="text-button quiet" onClick={() => setConfirmClear(true)}>
          <Icon name="trash" size="sm" />{t('builder.clear')}
        </button>)}
    </div>

    {(notice || reauth) && <div className="container builder-messages">
      {notice && <p className="notice info" role="status"><Icon name="info" size="sm" /><span>{notice}</span>
        <button type="button" className="text-button quiet" aria-label={t('common.close')} onClick={() => setNotice('')}><Icon name="x" size="sm" /></button>
      </p>}
      {reauth && <section className="panel reauth" aria-labelledby="reauth-title">
        <h2 id="reauth-title">{t('summary.reauthTitle')}</h2>
        <p className="muted">{t('summary.reauthBody')}</p>
        <SignInForm initialPhone={account?.phone} onVerified={resumeAfterSignIn} />
      </section>}
    </div>}

    <div className="container builder-grid">
      <nav className="step-rail" ref={rail} aria-label={t('builder.stepsLabel')}>
        <ol>
          {categories.map((item, index) => {
            const railLabel = parts.filter(entry => entry.category === item)
              .map(entry => entry.label + (entry.quantity > 1 ? ' ' + t('summary.times', { n: entry.quantity }) : '')).join(' + ')
            const state = conflicts.includes(item) ? 'conflict' : installed[item] ? 'done' : 'empty'
            return <li key={item}>
              <button type="button" className={'rail-step is-' + state} aria-current={step === index ? 'step' : undefined} onClick={() => goTo(index)}>
                <span className="rail-dot" aria-hidden="true">
                  {state === 'done' ? <Icon name="check" size="sm" /> : state === 'conflict' ? <Icon name="alert" size="sm" /> : <span className="num">{formatNumber(index + 1)}</span>}
                </span>
                <span className="rail-text">
                  <span className="rail-name">{t(`categories.${item}.name`)}</span>
                  <bdi className="rail-part">{railLabel}</bdi>
                </span>
                {state !== 'empty' && <span className="visually-hidden">{t(`builder.railState.${state}`)}</span>}
              </button>
            </li>
          })}
          <li>
            <button type="button" className="rail-step is-review" aria-current={step === reviewIndex ? 'step' : undefined} onClick={() => goTo(reviewIndex)}>
              <span className="rail-dot" aria-hidden="true"><Icon name="shield" size="sm" /></span>
              <span className="rail-text"><span className="rail-name">{t('builder.reviewStep')}</span></span>
            </button>
          </li>
        </ol>
      </nav>

      <div className="step-panel" ref={panel}>
        {category && slot
          ? <PartStep key={slot} category={category} slot={slot} parts={catalog.filter(part => part.category === category)}
            selected={selected} status={worst} suggestions={suggestions} stepLabel={stepLabel} isFirst={step === 0}
            nextLabel={nextLabel} shopActions={shopActions} ai={ai(slot)}
            onChoose={part => choose(slot, part)} onCustom={(name, specs) => addCustom(slot, name, specs)}
            onRemove={() => removePart(slot)} onPrice={price => setPrice(slot, price)}
            onQuantity={category === 'memory' ? quantity => setQuantity(slot, quantity) : undefined}
            onBack={() => goTo(step - 1)} onNext={() => goTo(step + 1)}>
            {category === 'storage' && <DriveList draft={draft} catalog={catalog} active={activeDrive} onSelect={setActiveDrive} onRemove={removePart}
              onAdd={() => { const next = nextDriveSlot(draft); if (next) setActiveDrive(next) }} />}
          </PartStep>
          : <ReviewStep draft={draft} catalog={catalog} review={review} shopActions={shopActions} stepLabel={stepLabel} nameInput={nameInput}
            signedIn={Boolean(account)} signInOpen={signInOpen} saving={saving} reading={reading.length > 0} savedId={buildId} dirty={dirty}
            share={{ token: shareToken, busy: shareBusy }} notice={saveNotice} error={saveError}
            onName={name => edit(current => ({ ...current, name }))} onPrice={setPrice}
            onEdit={editSlot} onSave={() => save()}
            onSignedIn={signedInToSave} onCancelSignIn={() => setSignInOpen(false)}
            onShare={() => toggleShare(true)} onUnshare={() => toggleShare(false)} onCopyList={copyList}
            onBack={() => goTo(reviewIndex - 1)} />}
      </div>

      <aside className="builder-side" aria-label={t('summary.title')}>
        {summaryPanel('side')}
      </aside>
    </div>

    <div className="mobile-bar">
      <button type="button" className="mobile-summary" aria-haspopup="dialog" onClick={() => setSheetOpen(true)}>
        <span className="mobile-summary-label">{t('summary.total')} <Icon name="chevronUp" size="sm" /></span>
        <strong className="money">{showTotal ? formatToman(review.totalTomans) : '—'}</strong>
        <span className={'mobile-checks' + (conflictCount ? ' has-conflict' : '')}>
          {conflictCount ? tp('checks.conflicts', conflictCount) : t('summary.progress', { count: installedCount, total: categories.length })}
        </span>
      </button>
      <div className="mobile-actions">
        {step > 0 && <button type="button" className="button secondary icon-button" aria-label={t('common.back')} onClick={() => goTo(step - 1)}>
          <Icon name="back" />
        </button>}
        <button type="button" className="button primary" disabled={saving || (!category && reading.length > 0)}
          onClick={() => category ? goTo(step + 1) : save()}>
          {primaryLabel}
        </button>
      </div>
    </div>

    <dialog className="sheet" ref={sheet} aria-labelledby="sheet-title" onClose={() => setSheetOpen(false)}
      onClick={event => { if (event.target === sheet.current) setSheetOpen(false) }}>
      <div className="sheet-body">
        <header className="sheet-head">
          <h2 id="sheet-title">{t('summary.title')}</h2>
          <button type="button" className="button ghost icon-button" aria-label={t('common.close')} onClick={() => setSheetOpen(false)}>
            <Icon name="x" />
          </button>
        </header>
        {sheetOpen && summaryPanel('sheet')}
      </div>
    </dialog>
  </section>
}
