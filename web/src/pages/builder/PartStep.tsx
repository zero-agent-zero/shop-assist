import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react'
import { SpecChips, SpecSourceLink, StatusIcon } from '../../components/Checks'
import { Icon } from '../../components/Icon'
import { LoadMore, useLazyList } from '../../components/LoadMore'
import { BuyLink, OfferLine } from '../../components/Offers'
import { OtherOffers } from '../../components/OtherOffers'
import { ShopBadge, ShopMark } from '../../components/Shop'
import { useI18n } from '../../i18n'
import { categoryFields, countFields, driveTypes, requiredCategories, type Category, type Cheaper, type Offer, type Part, type SignedOffer, type SpecField, type Specs, type Status, type Suggestion } from '../../lib/api'
import { amountValue, maxMemoryCount, slotId, unitsOf, type DraftPart, type Slot } from '../../lib/draft'
import { ShopPicker, ProductImage, type PickerPurpose } from './ShopPicker'
import { AmountField } from './fields'

/** Stored parts shown at first, and added each time the end of the list is reached. */
const partsPerPage = 12
const memoryOptions = ['DDR4', 'DDR5', 'DDR3']
const formFactorOptions = ['EATX', 'ATX', 'MATX', 'ITX']
/** Options that fit come first; conflicts sink to the bottom under their own heading. */
const fitOrder: Record<Status, number> = { match: 0, warning: 1, insufficient: 2, mismatch: 3 }

function specText(specs: Specs, field: SpecField): string {
  const value = specs[field]
  if (Array.isArray(value)) return value.join(', ')
  return value === undefined ? '' : String(value)
}

function withSpec(specs: Specs, field: SpecField, raw: string): Specs {
  const next = { ...specs }
  if (field === 'formFactors' || field === 'sockets') {
    const list = raw.split(/[,،/\s]+/).map(item => item.trim()).filter(Boolean)
    if (list.length) next[field] = list
    else delete next[field]
  } else if (countFields[field] !== undefined) {
    const digits = raw.replace(/[^0-9۰-۹٠-٩]/g, '').replace(/[۰-۹]/g, d => String(d.charCodeAt(0) - 0x06f0)).replace(/[٠-٩]/g, d => String(d.charCodeAt(0) - 0x0660))
    if (digits && Number(digits) > 0) (next as Record<string, unknown>)[field] = Math.min(Number(digits), countFields[field]!)
    else delete next[field]
  } else if (raw.trim()) {
    (next as Record<string, unknown>)[field] = raw
  } else {
    delete next[field]
  }
  return next
}

/** The name and specs of a part the user describes: the chosen one when `current` is given, else a new one. */
function CustomPartForm({ category, current, reading, onSave }: {
  category: Category
  current?: DraftPart
  reading: boolean
  onSave: (name: string, specs: Specs) => void
}) {
  const { t } = useI18n()
  const base = useId()
  const editing = current?.source === 'custom'
  const [name, setName] = useState(editing ? current.name : '')
  const [specs, setSpecs] = useState<Specs>(editing ? current.specs : {})
  const fields = categoryFields[category]
  // A field keeps its spark only while it still holds the value the AI read.
  const aiMarked = (field: SpecField) => editing && Boolean(current.aiFields?.includes(field)) && specText(specs, field) === specText(current.specs, field)
  const placeholders: Partial<Record<SpecField, string>> = {
    socket: t('specs.socketPlaceholder'), sockets: t('specs.socketsPlaceholder'), formFactors: t('specs.listPlaceholder'),
    powerWatts: t('specs.wattsPlaceholder'), wattage: t('specs.wattsPlaceholder'),
    stickGB: t('specs.countPlaceholder'), sticks: t('specs.countPlaceholder'), memorySlots: t('specs.countPlaceholder'),
    m2Slots: t('specs.countPlaceholder'), capacityGB: t('specs.capacityPlaceholder'),
  }
  const selectOptions: Partial<Record<SpecField, { value: string; label: string }[]>> = {
    memory: memoryOptions.map(value => ({ value, label: value })),
    formFactor: formFactorOptions.map(value => ({ value, label: value })),
    driveType: driveTypes.map(value => ({ value, label: t(`specs.driveTypes.${value}`) })),
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (name.trim() && !reading) onSave(name.trim(), specs)
  }

  return <form className="custom-form" onSubmit={submit}>
    <p className="field-hint">{t('builder.custom.intro')}</p>
    <div className="field">
      <label htmlFor={base + '-name'}>{t('builder.custom.name')}</label>
      <input id={base + '-name'} value={name} dir="auto" maxLength={160} required disabled={reading}
        placeholder={t('builder.custom.namePlaceholder')} onChange={event => setName(event.target.value)} />
    </div>
    {fields.length > 0 && <div className="field-row">
      {fields.map(field => <div className="field" key={field}>
        <label htmlFor={base + field}>
          {t(`specs.${field}`)} <small>{t('common.optional')}</small>
          {aiMarked(field) && <span className="ai-mark" data-testid="ai-field-mark" role="img" title={t('builder.ai.mark')} aria-label={t('builder.ai.mark')}><Icon name="sparkle" size="sm" /></span>}
        </label>
        {selectOptions[field]
          ? <select id={base + field} disabled={reading} value={specText(specs, field)} onChange={event => setSpecs(withSpec(specs, field, event.target.value))}>
            <option value="">{t('common.unknown')}</option>
            {selectOptions[field].map(option => <option key={option.value} value={option.value}>{option.label}</option>)}
          </select>
          : <input id={base + field} dir="ltr" disabled={reading} value={specText(specs, field)} placeholder={placeholders[field]}
            inputMode={countFields[field] !== undefined ? 'numeric' : undefined} maxLength={120}
            onChange={event => setSpecs(withSpec(specs, field, event.target.value))} />}
      </div>)}
    </div>}
    <button className={'button ' + (editing ? 'secondary' : 'primary')} type="submit" disabled={reading || !name.trim()}>
      <Icon name={editing ? 'check' : 'plus'} size="sm" />{editing ? t('builder.custom.update') : t('builder.custom.add')}
    </button>
  </form>
}

/** Finding a custom part in the shops; when AI reading is on, its specs are read for the user to check. */
export type AiActions = {
  enabled: boolean
  reading: boolean
  onFind: (quote: SignedOffer) => void
}

/** The selected custom part's specs: the read in progress, its chips with spark marks, and any note. */
function PartSpecs({ category, selected, reading }: { category: Category; selected: DraftPart; reading: boolean }) {
  const { t } = useI18n()
  const marked = !reading && Boolean(selected.aiFields?.some(field => specText(selected.specs, field) !== ''))
  const chips = !reading && <SpecChips category={category} specs={selected.specs} aiFields={selected.aiFields} />
  const note = !reading && selected.specNote
  if (!reading && !note && !categoryFields[category].some(field => specText(selected.specs, field) !== '')) return null
  return <div className="part-specs" data-testid="part-specs" aria-live="polite">
    {reading
      ? <p className="spec-reading" data-testid="spec-reading" role="status"><span className="spinner" aria-hidden="true" />{t('builder.ai.reading')}</p>
      : chips}
    {!reading && <SpecSourceLink sourceUrl={selected.sourceUrl} fieldSources={selected.fieldSources} />}
    {marked && <p className="ai-legend">{t('builder.ai.legend')}</p>}
    {note && <p className="spec-note" data-testid="spec-note"><Icon name="info" size="sm" />
      <span>{t(`builder.ai.${note}`, note === 'mismatch' ? { category: t(`categories.${category}.name`) } : undefined)}</span>
    </p>}
  </div>
}

/** Each shop's price of a stored part with its buy link; the cheapest is marked when more than one shop sells it. */
function PartShops({ part, name }: { part: Part; name: string }) {
  const { t } = useI18n()
  const offers = part.offers ?? []
  if (offers.length === 0) return null
  const sellable = (offer: { priceTomans: number | null; inStock: boolean }) => offer.inStock && offer.priceTomans !== null
  const cheapest = offers.filter(sellable).length > 1 ? offers.find(sellable) : undefined
  return <div className="part-offers">
    <h4 className="offers-title">{t('builder.price.atShops')}</h4>
    <ul className="offer-list" data-testid="part-shops">
      {offers.map((offer, index) => <OfferLine key={`${offer.shop}-${index}`} testId="part-shop" cheapestTestId="part-cheapest" shop={offer.shop} url={offer.url}
        priceTomans={offer.priceTomans} inStock={offer.inStock} cheapest={offer === cheapest} title={offer.title || name} />)}
    </ul>
  </div>
}

/** What the builder can do with shop prices. When disabled, existing shop prices still show. */
export type ShopActions = {
  enabled: boolean
  onPick: (slot: Slot, quote: SignedOffer) => void
  onManual: (slot: Slot) => void
  /** Refreshes the parts' quotes and resolves to an error message, or '' when every price updated. */
  onUpdate: (slots: Slot[]) => Promise<string>
  /** Cheaper in-stock offers of the same parts, found by the last refresh. */
  cheaper: Partial<Record<Slot, Cheaper>>
  /** Moves the part to its cheaper offer and resolves to an error message, or '' on success. */
  onSwitch: (slot: Slot) => Promise<string>
}

/** "Cheaper at <shop>" with a button that switches the part to that offer. Never switches by itself. */
export function CheaperHint({ slot, actions, name }: { slot: Slot; actions: ShopActions; name?: string }) {
  const { t, formatToman, shopName } = useI18n()
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const hint = actions.cheaper[slot]
  if (!hint || !actions.enabled) return null
  const shop = shopName(hint.shop)
  async function switchNow() {
    setBusy(true)
    try {
      setMessage(await actions.onSwitch(slot))
    } finally {
      setBusy(false)
    }
  }
  return <div className="cheaper-hint" data-testid="cheaper-hint">
    <ShopMark code={hint.shop} />
    <span>{t('builder.price.cheaperAt', { shop, price: formatToman(hint.priceTomans) })}</span>
    <button type="button" className="button secondary small" data-testid="cheaper-switch" disabled={busy} onClick={switchNow}>
      {busy ? t('builder.price.switching') : t('builder.price.switchTo', { shop })}
      {name && <span className="visually-hidden"> — {name}</span>}
    </button>
    {message && <span className="field-error" role="status">{message}</span>}
  </div>
}

/** The shop offer that prices the chosen part: the price, when it was read, and the link to buy it. */
function ShopCard({ offer, partName }: { offer: Offer; partName: string }) {
  const { t, formatToman, formatDate } = useI18n()
  const sold = offer.inStock && offer.priceTomans !== null
  return <div className="shop-card" data-testid="digikala-card">
    <div className="shop-card-price" aria-live="polite">
      <ShopBadge code={offer.shop} testId="shop-tag" />
      {offer.priceTomans !== null
        ? <strong className="price">{formatToman(offer.priceTomans)}</strong>
        : <span className="muted">{t('builder.price.unavailable')}</span>}
      {!offer.inStock && <span className="pill warn">{t('builder.price.outOfStock')}</span>}
      {offer.priceTomans !== null && <span className="field-hint">{t('builder.price.fetchedAt', { date: formatDate(offer.fetchedAt) })}</span>}
      {!offer.inStock && <span className="field-hint">{t('builder.price.checkedAt', { date: formatDate(offer.checkedAt) })}</span>}
    </div>
    <BuyLink shop={offer.shop} url={offer.url} available={sold} strong productName={partName} />
    {offer.title.trim() !== partName.trim() && <p className="shop-card-title"><span>{t('builder.price.listedAs')}</span> <bdi>{offer.title}</bdi></p>}
  </div>
}

/** How many of the chosen memory part, 1–4, with the line total beside it. Prices stay per unit. */
function MemoryCount({ selected, onQuantity }: { selected: DraftPart; onQuantity: (quantity: number) => void }) {
  const { t, formatNumber, formatToman } = useI18n()
  const count = unitsOf(selected)
  const unit = selected.signed ? selected.signed.offer.priceTomans : amountValue(selected.price)
  const id = useId()
  return <div className="count-control">
    <span className="field-label" id={id}>{t('builder.count')}</span>
    <span className="count-stepper" role="group" aria-labelledby={id}>
      <button type="button" className="button secondary icon-button small" data-testid="memory-count-minus" aria-label={t('builder.countDown')}
        disabled={count <= 1} onClick={() => onQuantity(count - 1)}>−</button>
      <output data-testid="memory-count" aria-live="polite">{formatNumber(count)}</output>
      <button type="button" className="button secondary icon-button small" data-testid="memory-count-plus" aria-label={t('builder.countUp')}
        disabled={count >= maxMemoryCount} onClick={() => onQuantity(count + 1)}>+</button>
    </span>
    {typeof unit === 'number' && !Number.isNaN(unit) && <span className="field-hint" data-testid="memory-line-total">
      {t('builder.lineTotal', { amount: formatToman(unit * count) })}
    </span>}
  </div>
}

/** The chosen part's price: from a shop, with the link to buy it and what other shops ask, or typed by the user. */
function PricePanel({ slot, selected, shopActions, onPrice, onFindPrice, onQuantity }: {
  slot: Slot
  selected: DraftPart
  shopActions: ShopActions
  onPrice: (price: string) => void
  /** Opens the shop search for this part's price. */
  onFindPrice: () => void
  /** Memory only: changes the count. */
  onQuantity?: (quantity: number) => void
}) {
  const { t, formatDate } = useI18n()
  const base = useId()
  const signed = selected.signed
  const [wantShop, setWantShop] = useState(false)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const mode = signed || (shopActions.enabled && wantShop) ? 'shop' : 'manual'

  function chooseManual() {
    setWantShop(false)
    setMessage('')
    if (signed) shopActions.onManual(slot)
  }

  /** Switching to a shop with no product picked yet opens the search right away. */
  function chooseShop() {
    setWantShop(true)
    setMessage('')
    if (!signed) onFindPrice()
  }

  async function update() {
    setBusy(true)
    setMessage('')
    try {
      setMessage(await shopActions.onUpdate([slot]))
    } finally {
      setBusy(false)
    }
  }

  return <>
    <section className="chosen-section">
      <div className="chosen-section-head">
        <h4>{t('builder.price.label')}</h4>
        {shopActions.enabled && <fieldset className="segmented">
          <legend className="visually-hidden">{t('builder.price.source')}</legend>
          <div className="segmented-options">
            <label data-testid="price-source-digikala">
              <input type="radio" name={base + '-source'} value="shop" checked={mode === 'shop'} onChange={chooseShop} />
              <span>{t('builder.price.shop')}</span>
            </label>
            <label data-testid="price-source-manual">
              <input type="radio" name={base + '-source'} value="manual" checked={mode === 'manual'} onChange={chooseManual} />
              <span>{t('builder.price.manual')}</span>
            </label>
          </div>
        </fieldset>}
      </div>
      {mode === 'manual'
        ? <AmountField label={t('builder.price.amount')} hint={t('builder.price.hint')} value={selected.price} onChange={onPrice}
          id={slotId(slot) + '-price'}
          note={selected.priceUpdatedAt ? t('builder.price.updated', { date: formatDate(selected.priceUpdatedAt) }) : undefined} />
        : signed
          ? <>
            <ShopCard offer={signed.offer} partName={selected.name} />
            {shopActions.enabled
              ? <button type="button" className="text-button" data-testid="digikala-update" disabled={busy} onClick={update}>
                <Icon name="refresh" size="sm" />{busy ? t('builder.price.updating') : t('builder.price.update')}
              </button>
              : <button type="button" className="text-button" onClick={chooseManual}>{t('builder.price.useManual')}</button>}
          </>
          : <>
            {/* Until a product is picked the part is still priced manually, so that price stays visible and editable. */}
            <button type="button" className="button primary dk-search" aria-haspopup="dialog" onClick={onFindPrice}>
              <Icon name="search" size="sm" />{t('builder.price.searchShops')}
            </button>
            <AmountField label={t('builder.price.amount')} hint={t('builder.price.manualUntilPicked')} value={selected.price} onChange={onPrice}
              id={slotId(slot) + '-price'} />
          </>}
      <p className={message ? 'field-error' : 'visually-hidden'} role="status">{message}</p>
      {signed && <CheaperHint slot={slot} actions={shopActions} />}
      {onQuantity && <MemoryCount selected={selected} onQuantity={onQuantity} />}
    </section>
    {signed && <OtherOffers current={signed.offer} />}
  </>
}

/** The part in the build, shown above every other option: what it is, its price and what can be changed. */
function ChosenPart({ category, slot, selected, image, status, reading, shopActions, panel, onEdit, onPrice, onFindPrice, onChange, onRemove, onQuantity }: {
  category: Category
  slot: Slot
  selected: DraftPart
  image?: string
  /** How it fits the rest of the build, when that can be told. */
  status?: Status
  reading: boolean
  shopActions: ShopActions
  panel: RefObject<HTMLElement | null>
  onEdit: (name: string, specs: Specs) => void
  onPrice: (price: string) => void
  onFindPrice: () => void
  onChange: () => void
  onRemove: () => void
  onQuantity?: (quantity: number) => void
}) {
  const { t } = useI18n()
  const custom = selected.source === 'custom'
  // Specs that could not be read have to be typed, so their form opens by itself.
  const needsSpecs = Boolean(selected.specNote) && !reading
  const [editing, setEditing] = useState(needsSpecs)
  useEffect(() => { if (needsSpecs) setEditing(true) }, [needsSpecs])
  return <section className={'chosen' + (status === 'mismatch' ? ' is-conflict' : '')} data-testid="selected-part" ref={panel} tabIndex={-1} aria-labelledby="chosen-title">
    <header className="chosen-head">
      <h3 id="chosen-title"><Icon name="check" size="sm" />{t('builder.yourChoice')}</h3>
      {status && status !== 'insufficient' && <span className={'chosen-fit fit-' + status}><StatusIcon status={status} />{t(`builder.fit.${status}`)}</span>}
    </header>
    <div className="chosen-product">
      <ProductImage src={selected.signed?.offer.image || image} size={88} />
      <div>
        <bdi className="chosen-name">{selected.name}</bdi>
        {custom ? <PartSpecs category={category} selected={selected} reading={reading} /> : <SpecChips category={category} specs={selected.specs} />}
      </div>
    </div>
    <PricePanel slot={slot} selected={selected} shopActions={shopActions} onPrice={onPrice} onFindPrice={onFindPrice} onQuantity={onQuantity} />
    {custom && editing && <section className="chosen-section" data-testid="edit-part">
      <h4>{t('builder.custom.edit')}</h4>
      {/* Remount when the part changes from outside (a picked product or a finished read) so the form shows it. */}
      <CustomPartForm key={selected.name + JSON.stringify(selected.specs)} category={category} current={selected} reading={reading} onSave={onEdit} />
    </section>}
    <footer className="chosen-actions">
      {shopActions.enabled && <button type="button" className="button secondary small" aria-haspopup="dialog" onClick={onChange}>
        <Icon name="swap" size="sm" />{t('builder.price.changeProduct')}
      </button>}
      {custom && <button type="button" className="button ghost small" data-testid="edit-toggle" aria-expanded={editing} onClick={() => setEditing(open => !open)}>
        <Icon name="edit" size="sm" />{t('builder.custom.edit')}
      </button>}
      <button type="button" className="text-button danger" onClick={onRemove}><Icon name="trash" size="sm" />{t('builder.remove')}</button>
    </footer>
  </section>
}

export function PartStep({ category, slot = category, parts, selected, status, suggestions, stepLabel, nextLabel, shopActions, ai, onChoose, onCustom, onRemove, onPrice, onQuantity, onBack, onNext, isFirst, children }: {
  category: Category
  /** The slot this step edits; a drive slot on the storage step. Defaults to the category. */
  slot?: Slot
  parts: Part[]
  selected?: DraftPart
  /** How the selected part fits the rest of the build. */
  status?: Status
  suggestions?: Suggestion[]
  stepLabel: string
  nextLabel: string
  shopActions: ShopActions
  ai: AiActions
  onChoose: (part: Part) => void
  onCustom: (name: string, specs: Specs) => void
  onRemove: () => void
  onPrice: (price: string) => void
  /** Memory only: changes how many of the part the build holds. */
  onQuantity?: (quantity: number) => void
  onBack: () => void
  onNext: () => void
  isFirst: boolean
  /** Shown above the options, such as the storage step's drive list. */
  children?: ReactNode
}) {
  const { t, tp, locale } = useI18n()
  const [query, setQuery] = useState('')
  const [customOpen, setCustomOpen] = useState(false)
  const [picker, setPicker] = useState<PickerPurpose>()
  const searchId = useId()
  const chosen = useRef<HTMLElement>(null)

  const isSelected = (part: Part) => Boolean(selected) && (selected!.source === part.id || selected!.storedPartId === part.id
    || (Boolean(part.ref) && selected!.signed?.ref === part.ref))
  const stored = parts.find(isSelected)
  // The chosen part is shown above the list, so the list holds only the others.
  const others = parts.filter(part => !isSelected(part))
  const fit = new Map(suggestions?.map(suggestion => [suggestion.partId, suggestion.status || undefined]))
  const needle = query.trim().toLowerCase()
  const matching = others
    .filter(part => !needle || `${part.manufacturer} ${part.model} ${part.modelEn ?? ''}`.toLowerCase().includes(needle))
    .map((part, index) => ({ part, index, status: fit.get(part.id) }))
    .sort((a, b) => (fitOrder[a.status ?? 'insufficient'] - fitOrder[b.status ?? 'insufficient']) || a.index - b.index)
  const firstConflict = matching.findIndex(item => item.status === 'mismatch')
  const conflictCount = matching.length - (firstConflict < 0 ? matching.length : firstConflict)
  const fitCount = matching.filter(item => item.status === 'match' || item.status === 'warning').length
  const { visible, hasMore, showMore } = useLazyList(matching, partsPerPage, needle)
  const optional = !requiredCategories.includes(category)

  /** Brings the chosen part, at the top of the step, into view after a pick made further down. */
  function showChosen() {
    window.requestAnimationFrame(() => window.requestAnimationFrame(() => {
      const element = chosen.current
      if (!element) return
      element.focus({ preventScroll: true })
      const offset = parseFloat(getComputedStyle(element).scrollMarginBlockStart) || 0
      const top = element.getBoundingClientRect().top - offset
      // Scroll the window only vertically: scrollIntoView would also shift an RTL page sideways.
      if (top < 0 || top > window.innerHeight / 2) window.scrollTo({ top: Math.max(0, window.scrollY + top), behavior: 'smooth' })
    }))
  }

  function pick(quote: SignedOffer) {
    // Another shop's offer of the same part only moves its price; anything else is a new part with its own specs.
    const samePart = Boolean(selected?.partId) && quote.partId === selected!.partId
    if (picker === 'price' || samePart) shopActions.onPick(slot, quote)
    else ai.onFind(quote)
    setPicker(undefined)
    setCustomOpen(false)
    showChosen()
  }

  function choose(part: Part) {
    onChoose(part)
    setCustomOpen(false)
    showChosen()
  }

  const findButton = (primary: boolean) => <button type="button" className={'button ' + (primary ? 'primary' : 'secondary')} data-testid="find-on-digikala"
    aria-haspopup="dialog" onClick={() => setPicker(selected ? 'change' : 'add')}>
    <Icon name="search" size="sm" />{t('builder.ai.find')}
  </button>

  return <section className="part-step" aria-labelledby="step-title">
    <header className="step-head">
      <p className="step-count">{stepLabel}{optional && <span className="pill">{t('common.optional')}</span>}</p>
      <h2 id="step-title">{t(`categories.${category}.prompt`)}</h2>
      <p className="step-hint">{t(`categories.${category}.hint`)}</p>
    </header>
    {children}

    {selected && <ChosenPart category={category} slot={slot} selected={selected} image={stored?.image} status={status} reading={ai.reading} shopActions={shopActions} panel={chosen}
      onEdit={onCustom} onPrice={onPrice} onFindPrice={() => setPicker('price')} onChange={() => setPicker('change')} onRemove={onRemove} onQuantity={onQuantity} />}

    <section className="options" aria-labelledby="options-title">
      <header className="options-head">
        <div>
          <h3 id="options-title">{selected ? t('builder.otherOptions') : t('builder.options')}</h3>
          {suggestions && matching.length > 0 && (conflictCount > 0 || fitCount === matching.length) && <p className="fit-summary" role="status">
            <StatusIcon status={conflictCount ? 'warning' : 'match'} />
            {conflictCount ? tp('builder.fitSummaryConflicts', conflictCount, { fit: fitCount }) : t('builder.fitSummaryAll')}
          </p>}
        </div>
        {ai.enabled && others.length > 0 && findButton(!selected)}
      </header>
      {others.length > 4 && <div className="field search-field">
        <label htmlFor={searchId} className="visually-hidden">{t('builder.search')}</label>
        <Icon name="search" />
        <input id={searchId} type="search" value={query} placeholder={t('builder.search')} onChange={event => setQuery(event.target.value)} />
      </div>}

      <ul className="part-list">
        {visible.map(({ part, status: partStatus }, index) => {
          const name = locale === 'en' && part.modelEn ? part.modelEn : part.model
          return <li key={part.id}>
            {index === firstConflict && <h4 className="part-divider">{t('builder.conflictGroup')}</h4>}
            <article className={'part-card' + (partStatus ? ' fit-' + partStatus : '')}>
              <button type="button" className="part-option" onClick={() => choose(part)}>
                <ProductImage src={part.image} size={72} />
                <span className="part-main">
                  <span className="part-brand">{part.manufacturer}</span>
                  <span className="part-model"><bdi dir="auto">{name}</bdi></span>
                  <SpecChips category={category} specs={part.specs} />
                  {partStatus && <span className="part-fit"><StatusIcon status={partStatus} />{t(`builder.fit.${partStatus}`)}</span>}
                </span>
                <span className="part-choose">{t('builder.choose')}</span>
              </button>
              <PartShops part={part} name={name} />
              {part.sourceUrl && <a className="spec-link" href={part.sourceUrl} target="_blank" rel="noreferrer">
                {t('common.manufacturerSpec')}<Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
              </a>}
            </article>
          </li>
        })}
      </ul>
      {hasMore && <LoadMore shown={visible.length} total={matching.length} onMore={showMore} />}
      {/* No stored parts yet: point straight to the shop search, without
          opening the modal on its own (that would block the whole page). */}
      {others.length === 0
        ? <div className="empty-note empty-store" data-testid="empty-store">
          <p>{selected ? t('builder.noOthers') : t('builder.emptyStore')}</p>
          {ai.enabled && findButton(!selected)}
        </div>
        : matching.length === 0 && <p className="empty-note">{t('builder.noResults', { query })}</p>}

      <div className={'custom-box' + (customOpen ? ' is-open' : '')} data-testid="custom-box">
        <button type="button" className="custom-toggle" aria-expanded={customOpen} onClick={() => setCustomOpen(open => !open)}>
          <Icon name={customOpen ? 'chevronUp' : 'plus'} size="sm" />{t('builder.custom.toggle')}
        </button>
        {customOpen && <CustomPartForm category={category} reading={false}
          onSave={(name, specs) => { onCustom(name, specs); setCustomOpen(false); showChosen() }} />}
      </div>
    </section>

    {picker && <ShopPicker purpose={picker} category={category} partName={selected?.name} onPick={pick} onClose={() => setPicker(undefined)} />}

    <div className="step-nav">
      <button type="button" className="button ghost" onClick={onBack} disabled={isFirst}><Icon name="back" />{t('common.back')}</button>
      <button type="button" className={'button ' + (selected ? 'primary' : 'secondary')} onClick={onNext}>{nextLabel}<Icon name="arrow" /></button>
    </div>
  </section>
}
