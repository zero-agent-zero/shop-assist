import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react'
import { SpecChips, SpecSourceLink, StatusIcon } from '../../components/Checks'
import { Icon } from '../../components/Icon'
import { ShopBadge, ShopMark, shopOfRef } from '../../components/Shop'
import { useI18n } from '../../i18n'
import { categoryFields, countFields, driveTypes, requiredCategories, type Category, type Cheaper, type Part, type SignedOffer, type SpecField, type Specs, type Status, type Suggestion } from '../../lib/api'
import { amountValue, categoryOf, maxMemoryCount, slotId, unitsOf, type DraftPart, type Slot } from '../../lib/draft'
import { OtherOffers } from '../../components/OtherOffers'
import { ShopPicker, ProductImage } from './ShopPicker'
import { AmountField } from './fields'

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
  // A field keeps its ✨ only while it still holds the value the AI read.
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
          {aiMarked(field) && <span className="ai-mark" data-testid="ai-field-mark" role="img" title={t('builder.ai.mark')} aria-label={t('builder.ai.mark')}>✨</span>}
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
    <button className="button secondary" type="submit" disabled={reading || !name.trim()}>
      <Icon name="plus" size="sm" />{editing ? t('builder.custom.update') : t('builder.custom.add')}
    </button>
  </form>
}

/** Finding a custom part in the shops; when AI reading is on, its specs are read for the user to check. */
export type AiActions = {
  enabled: boolean
  reading: boolean
  onFind: (quote: SignedOffer) => void
}

/** The selected custom part's specs: the read in progress, its chips with ✨ marks, and any note. */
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

/** Each shop's price of a stored part, with the cheapest marked when more than one shop sells it. */
function PartShops({ part }: { part: Part }) {
  const { t, formatToman } = useI18n()
  const offers = part.offers?.length ? part.offers : part.ref ? [{ shop: shopOfRef(part.ref), priceTomans: null, inStock: true }] : []
  if (offers.length === 0) return null
  const sellable = (offer: { priceTomans: number | null; inStock: boolean }) => offer.inStock && offer.priceTomans !== null
  const cheapest = offers.filter(sellable).length > 1 ? offers.find(sellable) : undefined
  return <ul className="part-shops" data-testid="part-shops">
    {offers.map((offer, index) => <li key={`${offer.shop}-${index}`} data-shop={offer.shop} data-testid="part-shop">
      <ShopBadge code={offer.shop} />
      {offer.priceTomans !== null && <strong className="money small"><bdi>{formatToman(offer.priceTomans)}</bdi></strong>}
      {!offer.inStock && <span className="pill warn">{t('builder.price.outOfStock')}</span>}
      {offer === cheapest && <span className="pill ok" data-testid="part-cheapest">{t('builder.price.cheapest')}</span>}
    </li>)}
  </ul>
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

function ShopCard({ signed, cardRef, actions }: {
  signed: SignedOffer
  cardRef: RefObject<HTMLDivElement | null>
  actions?: ReactNode
}) {
  const { t, formatToman, formatDate, shopName } = useI18n()
  const titleId = useId()
  const quote = signed.offer
  return <div className="dk-card" data-testid="digikala-card" ref={cardRef} tabIndex={-1} role="group" aria-labelledby={titleId}>
    <ProductImage src={quote.image} size={72} />
    <div className="dk-info">
      <a id={titleId} className="dk-title" href={quote.url} target="_blank" rel="noopener noreferrer">
        <bdi>{quote.title}</bdi><Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
      </a>
      <ShopBadge code={quote.shop} label={t('builder.price.soldBy', { shop: shopName(quote.shop) })} testId="shop-tag" />
      <div className="dk-meta" aria-live="polite">
        {quote.priceTomans !== null
          ? <strong className="money small">{formatToman(quote.priceTomans)}</strong>
          : <span className="muted">{t('builder.price.unavailable')}</span>}
        {!quote.inStock && <span className="pill warn">{t('builder.price.outOfStock')}</span>}
        {quote.priceTomans !== null && <span className="field-hint">{t('builder.price.fetchedAt', { date: formatDate(quote.fetchedAt) })}</span>}
        {!quote.inStock && <span className="field-hint">{t('builder.price.checkedAt', { date: formatDate(quote.checkedAt) })}</span>}
      </div>
    </div>
    {actions && <div className="dk-actions">{actions}</div>}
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

function PricePanel({ slot, label, selected, shopActions, onPrice, onRemove, onQuantity }: {
  slot: Slot
  label: string
  selected: DraftPart
  shopActions: ShopActions
  onPrice: (price: string) => void
  onRemove: () => void
  /** Memory only: changes the count. */
  onQuantity?: (quantity: number) => void
}) {
  const { t, formatDate } = useI18n()
  const base = useId()
  const signed = selected.signed
  const [wantShop, setWantShop] = useState(false)
  const [pickerOpen, setPickerOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const card = useRef<HTMLDivElement>(null)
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
    if (!signed) setPickerOpen(true)
  }

  function pick(quote: SignedOffer) {
    shopActions.onPick(slot, quote)
    setPickerOpen(false)
    setMessage('')
    window.requestAnimationFrame(() => card.current?.focus())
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

  return <div className="price-panel">
    {selected.source === 'custom' && <p className="byline"><Icon name="user" size="sm" />{t('builder.custom.byYou')}: <bdi>{selected.name}</bdi></p>}
    {shopActions.enabled && <fieldset className="segmented">
      <legend>{t('builder.price.source')}</legend>
      <div className="segmented-options">
        <label data-testid="price-source-manual">
          <input type="radio" name={base + '-source'} value="manual" checked={mode === 'manual'} onChange={chooseManual} />
          <span>{t('builder.price.manual')}</span>
        </label>
        <label data-testid="price-source-digikala">
          <input type="radio" name={base + '-source'} value="shop" checked={mode === 'shop'}
            onChange={chooseShop} />
          <span>{t('builder.price.shop')}</span>
        </label>
      </div>
    </fieldset>}

    {mode === 'manual'
      ? <AmountField label={t('builder.price.label')} hint={t('builder.price.hint')} value={selected.price} onChange={onPrice}
        id={slotId(slot) + '-price'}
        note={selected.priceUpdatedAt ? t('builder.price.updated', { date: formatDate(selected.priceUpdatedAt) }) : undefined} />
      : signed
        ? <ShopCard signed={signed} cardRef={card} actions={shopActions.enabled ? <>
          <button type="button" className="button secondary small" data-testid="digikala-update" disabled={busy} onClick={update}>
            {busy ? t('builder.price.updating') : t('builder.price.update')}
          </button>
          <button type="button" className="button ghost small" disabled={busy} onClick={() => setPickerOpen(true)}>{t('builder.price.changeProduct')}</button>
        </> : <button type="button" className="text-button" onClick={chooseManual}>{t('builder.price.useManual')}</button>} />
        : <>
          {/* Until a product is picked the part is still priced manually, so that price stays visible and editable. */}
          <button type="button" className="button secondary dk-search" aria-haspopup="dialog" onClick={() => setPickerOpen(true)}>
            <Icon name="search" size="sm" />{t('builder.price.searchShops')}
          </button>
          <AmountField label={t('builder.price.label')} hint={t('builder.price.manualUntilPicked')} value={selected.price} onChange={onPrice}
            id={slotId(slot) + '-price'} />
        </>}
    {signed && <CheaperHint slot={slot} actions={shopActions} />}
    {signed && <OtherOffers current={signed.offer} />}
    <p className={message ? 'field-error' : 'visually-hidden'} role="status">{message}</p>

    {pickerOpen && <ShopPicker open initialQuery={label} category={categoryOf(slot)} onPick={pick} onClose={() => setPickerOpen(false)} />}
    {onQuantity && <MemoryCount selected={selected} onQuantity={onQuantity} />}
    <button type="button" className="text-button danger" onClick={onRemove}><Icon name="trash" size="sm" />{t('builder.remove')}</button>
  </div>
}

export function PartStep({ category, slot = category, parts, selected, suggestions, stepLabel, nextLabel, shopActions, ai, onChoose, onCustom, onRemove, onPrice, onQuantity, onBack, onNext, isFirst, children }: {
  category: Category
  /** The slot this step edits; a drive slot on the storage step. Defaults to the category. */
  slot?: Slot
  parts: Part[]
  selected?: DraftPart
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
  const [customOpen, setCustomOpen] = useState(selected?.source === 'custom')
  const [findOpen, setFindOpen] = useState(false)
  const searchId = useId()
  useEffect(() => setCustomOpen(selected?.source === 'custom'), [category, selected?.source])

  const fit = new Map(suggestions?.map(suggestion => [suggestion.partId, suggestion.status]))
  const needle = query.trim().toLowerCase()
  const visible = parts
    .filter(part => !needle || `${part.manufacturer} ${part.model} ${part.modelEn ?? ''}`.toLowerCase().includes(needle))
    .map((part, index) => ({ part, index, status: fit.get(part.id) }))
    .sort((a, b) => (fitOrder[a.status ?? 'insufficient'] - fitOrder[b.status ?? 'insufficient']) || a.index - b.index)
  const firstConflict = visible.findIndex(item => item.status === 'mismatch')
  const conflictCount = visible.length - (firstConflict < 0 ? visible.length : firstConflict)
  const fitCount = visible.filter(item => item.status === 'match' || item.status === 'warning').length
  const optional = !requiredCategories.includes(category)

  function find(quote: SignedOffer) {
    setFindOpen(false)
    setCustomOpen(true)
    ai.onFind(quote)
  }

  return <section className="part-step" aria-labelledby="step-title">
    <header className="step-head">
      <p className="step-count">{stepLabel}{optional && <span className="pill">{t('common.optional')}</span>}</p>
      <h2 id="step-title">{t(`categories.${category}.prompt`)}</h2>
      <p className="step-hint">{t(`categories.${category}.hint`)}</p>
    </header>
    {children}

    <div className="step-toolbar">
      {parts.length > 4 && <div className="field search-field">
        <label htmlFor={searchId} className="visually-hidden">{t('builder.search')}</label>
        <Icon name="search" />
        <input id={searchId} type="search" value={query} placeholder={t('builder.search')} onChange={event => setQuery(event.target.value)} />
      </div>}
      {suggestions && visible.length > 0 && <p className="fit-summary" role="status">
        <StatusIcon status={conflictCount ? 'warning' : 'match'} />
        {conflictCount ? tp('builder.fitSummaryConflicts', conflictCount, { fit: fitCount }) : t('builder.fitSummaryAll')}
      </p>}
    </div>

    <ul className="part-list">
      {visible.map(({ part, status }, index) => {
        const isSelected = selected?.source === part.id || selected?.storedPartId === part.id || (Boolean(part.ref) && selected?.signed?.ref === part.ref)
        return <li key={part.id} className={isSelected ? 'is-selected' : undefined}>
          {index === firstConflict && <h3 className="part-divider">{t('builder.conflictGroup')}</h3>}
          <div className="part-card">
            <button type="button" className={'part-option' + (isSelected ? ' is-selected' : '') + (status ? ' fit-' + status : '')}
              aria-pressed={isSelected} onClick={() => onChoose(part)}>
              <span className="part-radio" aria-hidden="true">{isSelected && <Icon name="check" size="sm" />}</span>
              <span className="part-main">
                <span className="part-brand">{part.manufacturer}</span>
                <span className="part-model"><bdi dir="auto">{locale === 'en' && part.modelEn ? part.modelEn : part.model}</bdi></span>
                <SpecChips category={category} specs={part.specs} />
                <PartShops part={part} />
              </span>
              <span className="part-fit">
                {status && <><StatusIcon status={status} />{t(`builder.fit.${status}`)}</>}
              </span>
              <span className="visually-hidden">{isSelected ? t('builder.selected') : t('builder.choose')}</span>
            </button>
            {part.sourceUrl && <a className="spec-link" href={part.sourceUrl} target="_blank" rel="noreferrer">
              {t('common.manufacturerSpec')}<Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
            </a>}
          </div>
        </li>
      })}
    </ul>
    {/* No stored parts yet: point straight to the shop search, without
        opening the modal on its own (that would block the whole page). */}
    {parts.length === 0
      ? <div className="empty-note empty-store" data-testid="empty-store">
        <p>{t('builder.emptyStore')}</p>
        {shopActions.enabled && <button type="button" className="button primary" aria-haspopup="dialog" onClick={() => setFindOpen(true)}>
          <Icon name="search" size="sm" />{t('builder.ai.find')}
        </button>}
      </div>
      : visible.length === 0 && <p className="empty-note">{t('builder.noResults', { query })}</p>}

    <div className={'custom-box' + (customOpen ? ' is-open' : '')}>
      <div className="custom-actions">
        <button type="button" className="custom-toggle" aria-expanded={customOpen} onClick={() => setCustomOpen(open => !open)}>
          <Icon name="plus" size="sm" />{t('builder.custom.toggle')}
        </button>
        {ai.enabled && <button type="button" className="custom-toggle" data-testid="find-on-digikala" aria-haspopup="dialog" onClick={() => setFindOpen(true)}>
          <Icon name="search" size="sm" />{t('builder.ai.find')}
        </button>}
      </div>
      {findOpen && <ShopPicker open initialQuery={t(`categories.${category}.name`)} category={category} onPick={find} onClose={() => setFindOpen(false)} />}
      {/* Remount when the part changes from outside (a picked product or a finished read) so the form shows it. */}
      {customOpen && <CustomPartForm key={category + (selected?.source ?? '') + (selected?.name ?? '') + JSON.stringify(selected?.specs ?? {})}
        category={category} current={selected} reading={ai.reading} onSave={onCustom} />}
      {selected?.source === 'custom' && <div className="part-card is-selected">
        <PartSpecs category={category} selected={selected} reading={ai.reading} />
        <PricePanel slot={slot} label={selected.name} selected={selected} shopActions={shopActions} onPrice={onPrice} onRemove={onRemove} onQuantity={onQuantity} />
      </div>}
    </div>

    {selected && selected.source !== 'custom' && <div className="part-card is-selected">
      <bdi>{selected.name}</bdi>
      <SpecChips category={category} specs={selected.specs} />
      <PricePanel slot={slot} label={selected.name} selected={selected} shopActions={shopActions}
        onPrice={onPrice} onRemove={onRemove} onQuantity={onQuantity} />
    </div>}

    <div className="step-nav">
      <button type="button" className="button ghost" onClick={onBack} disabled={isFirst}><Icon name="back" />{t('common.back')}</button>
      <button type="button" className={'button ' + (selected ? 'primary' : 'secondary')} onClick={onNext}>{nextLabel}<Icon name="arrow" /></button>
    </div>
  </section>
}
