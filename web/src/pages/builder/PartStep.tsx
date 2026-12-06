import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react'
import { SpecChips, StatusIcon } from '../../components/Checks'
import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import { requiredCategories, type Category, type Part, type SignedQuote, type Specs, type Status, type Suggestion } from '../../lib/api'
import type { DraftPart } from '../../lib/draft'
import { DigikalaPicker, ProductImage } from './DigikalaPicker'
import { AmountField } from './fields'

type SpecField = 'socket' | 'memory' | 'formFactor' | 'formFactors' | 'sockets' | 'powerWatts' | 'wattage'

const customFields: Record<Category, SpecField[]> = {
  case: ['formFactors'],
  motherboard: ['socket', 'memory', 'formFactor'],
  cpu: ['socket', 'powerWatts'],
  cooler: ['sockets'],
  memory: ['memory'],
  storage: [],
  graphics: ['powerWatts'],
  power: ['wattage'],
}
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
  } else if (field === 'powerWatts' || field === 'wattage') {
    const digits = raw.replace(/[^0-9۰-۹٠-٩]/g, '').replace(/[۰-۹]/g, d => String(d.charCodeAt(0) - 0x06f0)).replace(/[٠-٩]/g, d => String(d.charCodeAt(0) - 0x0660))
    if (digits) next[field] = Math.min(Number(digits), 5000)
    else delete next[field]
  } else if (raw.trim()) {
    next[field] = raw
  } else {
    delete next[field]
  }
  return next
}

function CustomPartForm({ category, current, onSave }: {
  category: Category
  current?: DraftPart
  onSave: (name: string, specs: Specs) => void
}) {
  const { t } = useI18n()
  const base = useId()
  const editing = current?.source === 'custom'
  const [name, setName] = useState(editing ? current.name : '')
  const [specs, setSpecs] = useState<Specs>(editing ? current.specs : {})
  const fields = customFields[category]
  const placeholders: Partial<Record<SpecField, string>> = {
    socket: t('specs.socketPlaceholder'), sockets: t('specs.socketsPlaceholder'), formFactors: t('specs.listPlaceholder'),
    powerWatts: t('specs.wattsPlaceholder'), wattage: t('specs.wattsPlaceholder'),
  }

  function submit(event: FormEvent) {
    event.preventDefault()
    if (name.trim()) onSave(name.trim(), specs)
  }

  return <form className="custom-form" onSubmit={submit}>
    <p className="field-hint">{t('builder.custom.intro')}</p>
    <div className="field">
      <label htmlFor={base + '-name'}>{t('builder.custom.name')}</label>
      <input id={base + '-name'} value={name} dir="auto" maxLength={160} required
        placeholder={t('builder.custom.namePlaceholder')} onChange={event => setName(event.target.value)} />
    </div>
    {fields.length > 0 && <div className="field-row">
      {fields.map(field => <div className="field" key={field}>
        <label htmlFor={base + field}>{t(`specs.${field}`)} <small>{t('common.optional')}</small></label>
        {field === 'memory' || field === 'formFactor'
          ? <select id={base + field} value={specText(specs, field)} onChange={event => setSpecs(withSpec(specs, field, event.target.value))}>
            <option value="">{t('common.unknown')}</option>
            {(field === 'memory' ? memoryOptions : formFactorOptions).map(option => <option key={option} value={option}>{option}</option>)}
          </select>
          : <input id={base + field} dir="ltr" value={specText(specs, field)} placeholder={placeholders[field]}
            inputMode={field === 'powerWatts' || field === 'wattage' ? 'numeric' : undefined} maxLength={120}
            onChange={event => setSpecs(withSpec(specs, field, event.target.value))} />}
      </div>)}
    </div>}
    <button className="button secondary" type="submit" disabled={!name.trim()}>
      <Icon name="plus" size="sm" />{editing ? t('builder.custom.update') : t('builder.custom.add')}
    </button>
  </form>
}

/** What the builder can do with Digikala prices. When disabled, existing Digikala prices still show. */
export type DigikalaActions = {
  enabled: boolean
  onPick: (category: Category, quote: SignedQuote) => void
  onManual: (category: Category) => void
  /** Refreshes the parts' quotes and resolves to an error message, or '' when every price updated. */
  onUpdate: (categories: Category[]) => Promise<string>
}

function DigikalaCard({ signed, cardRef, actions }: {
  signed: SignedQuote
  cardRef: RefObject<HTMLDivElement | null>
  actions?: ReactNode
}) {
  const { t, formatToman, formatDate } = useI18n()
  const titleId = useId()
  const { quote } = signed
  return <div className="dk-card" data-testid="digikala-card" ref={cardRef} tabIndex={-1} role="group" aria-labelledby={titleId}>
    <ProductImage src={quote.image} size={72} />
    <div className="dk-info">
      <a id={titleId} className="dk-title" href={quote.url} target="_blank" rel="noopener noreferrer">
        <bdi>{quote.title}</bdi><Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
      </a>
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

function PricePanel({ category, label, selected, digikala, onPrice, onRemove }: {
  category: Category
  label: string
  selected: DraftPart
  digikala: DigikalaActions
  onPrice: (price: string) => void
  onRemove: () => void
}) {
  const { t, formatDate } = useI18n()
  const base = useId()
  const signed = selected.priceSource === 'digikala' ? selected.digikala : undefined
  const [wantDigikala, setWantDigikala] = useState(false)
  const [pickerOpen, setPickerOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const card = useRef<HTMLDivElement>(null)
  const mode = signed || (digikala.enabled && wantDigikala) ? 'digikala' : 'manual'

  function chooseManual() {
    setWantDigikala(false)
    setMessage('')
    if (signed) digikala.onManual(category)
  }

  /** Switching to Digikala with no product picked yet opens the search right away. */
  function chooseDigikala() {
    setWantDigikala(true)
    setMessage('')
    if (!signed) setPickerOpen(true)
  }

  function pick(quote: SignedQuote) {
    digikala.onPick(category, quote)
    setPickerOpen(false)
    setMessage('')
    window.requestAnimationFrame(() => card.current?.focus())
  }

  async function update() {
    setBusy(true)
    setMessage('')
    try {
      setMessage(await digikala.onUpdate([category]))
    } finally {
      setBusy(false)
    }
  }

  return <div className="price-panel">
    {selected.source === 'custom' && <p className="byline"><Icon name="user" size="sm" />{t('builder.custom.byYou')}: <bdi>{selected.name}</bdi></p>}
    {digikala.enabled && <fieldset className="segmented">
      <legend>{t('builder.price.source')}</legend>
      <div className="segmented-options">
        <label data-testid="price-source-manual">
          <input type="radio" name={base + '-source'} value="manual" checked={mode === 'manual'} onChange={chooseManual} />
          <span>{t('builder.price.manual')}</span>
        </label>
        <label data-testid="price-source-digikala">
          <input type="radio" name={base + '-source'} value="digikala" checked={mode === 'digikala'}
            onChange={chooseDigikala} />
          <span>{t('builder.price.digikala')}</span>
        </label>
      </div>
    </fieldset>}

    {mode === 'manual'
      ? <AmountField label={t('builder.price.label')} hint={t('builder.price.hint')} value={selected.price} onChange={onPrice}
        id={category + '-price'}
        note={selected.priceUpdatedAt ? t('builder.price.updated', { date: formatDate(selected.priceUpdatedAt) }) : undefined} />
      : signed
        ? <DigikalaCard signed={signed} cardRef={card} actions={digikala.enabled ? <>
          <button type="button" className="button secondary small" data-testid="digikala-update" disabled={busy} onClick={update}>
            {busy ? t('builder.price.updating') : t('builder.price.update')}
          </button>
          <button type="button" className="button ghost small" disabled={busy} onClick={() => setPickerOpen(true)}>{t('builder.price.changeProduct')}</button>
        </> : <button type="button" className="text-button" onClick={chooseManual}>{t('builder.price.useManual')}</button>} />
        : <>
          {/* Until a product is picked the part is still priced manually, so that price stays visible and editable. */}
          <button type="button" className="button secondary dk-search" aria-haspopup="dialog" onClick={() => setPickerOpen(true)}>
            <Icon name="search" size="sm" />{t('builder.price.searchDigikala')}
          </button>
          <AmountField label={t('builder.price.label')} hint={t('builder.price.manualUntilPicked')} value={selected.price} onChange={onPrice}
            id={category + '-price'} />
        </>}
    <p className={message ? 'field-error' : 'visually-hidden'} role="status">{message}</p>

    {pickerOpen && <DigikalaPicker open initialQuery={label} onPick={pick} onClose={() => setPickerOpen(false)} />}
    <button type="button" className="text-button danger" onClick={onRemove}><Icon name="trash" size="sm" />{t('builder.remove')}</button>
  </div>
}

export function PartStep({ category, parts, selected, suggestions, stepLabel, nextLabel, digikala, onChoose, onCustom, onRemove, onPrice, onBack, onNext, isFirst }: {
  category: Category
  parts: Part[]
  selected?: DraftPart
  suggestions?: Suggestion[]
  stepLabel: string
  nextLabel: string
  digikala: DigikalaActions
  onChoose: (part: Part) => void
  onCustom: (name: string, specs: Specs) => void
  onRemove: () => void
  onPrice: (price: string) => void
  onBack: () => void
  onNext: () => void
  isFirst: boolean
}) {
  const { t, tp } = useI18n()
  const [query, setQuery] = useState('')
  const [customOpen, setCustomOpen] = useState(selected?.source === 'custom')
  const searchId = useId()
  useEffect(() => setCustomOpen(selected?.source === 'custom'), [category, selected?.source])

  const fit = new Map(suggestions?.map(suggestion => [suggestion.partId, suggestion.status]))
  const needle = query.trim().toLowerCase()
  const visible = parts
    .filter(part => !needle || `${part.manufacturer} ${part.model}`.toLowerCase().includes(needle))
    .map((part, index) => ({ part, index, status: fit.get(part.id) }))
    .sort((a, b) => (fitOrder[a.status ?? 'insufficient'] - fitOrder[b.status ?? 'insufficient']) || a.index - b.index)
  const firstConflict = visible.findIndex(item => item.status === 'mismatch')
  const conflictCount = visible.length - (firstConflict < 0 ? visible.length : firstConflict)
  const fitCount = visible.filter(item => item.status === 'match' || item.status === 'warning').length
  const optional = !requiredCategories.includes(category)

  return <section className="part-step" aria-labelledby="step-title">
    <header className="step-head">
      <p className="step-count">{stepLabel}{optional && <span className="pill">{t('common.optional')}</span>}</p>
      <h2 id="step-title">{t(`categories.${category}.prompt`)}</h2>
      <p className="step-hint">{t(`categories.${category}.hint`)}</p>
    </header>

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
        const isSelected = selected?.source === part.id
        return <li key={part.id} className={isSelected ? 'is-selected' : undefined}>
          {index === firstConflict && <h3 className="part-divider">{t('builder.conflictGroup')}</h3>}
          <div className="part-card">
            <button type="button" className={'part-option' + (isSelected ? ' is-selected' : '') + (status ? ' fit-' + status : '')}
              aria-pressed={isSelected} onClick={() => onChoose(part)}>
              <span className="part-radio" aria-hidden="true">{isSelected && <Icon name="check" size="sm" />}</span>
              <span className="part-main">
                <span className="part-brand">{part.manufacturer}</span>
                <span className="part-model"><bdi dir="ltr">{part.model}</bdi></span>
                <SpecChips category={category} specs={part.specs} />
              </span>
              <span className="part-fit">
                {status && <><StatusIcon status={status} />{t(`builder.fit.${status}`)}</>}
              </span>
              <span className="visually-hidden">{isSelected ? t('builder.selected') : t('builder.choose')}</span>
            </button>
            <a className="spec-link" href={part.sourceUrl} target="_blank" rel="noreferrer">
              {t('common.manufacturerSpec')}<Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
            </a>
            {isSelected && selected && <PricePanel category={category} label={`${part.manufacturer} ${part.model}`} selected={selected}
              digikala={digikala} onPrice={onPrice} onRemove={onRemove} />}
          </div>
        </li>
      })}
    </ul>
    {visible.length === 0 && <p className="empty-note">{t('builder.noResults', { query })}</p>}

    <div className={'custom-box' + (customOpen ? ' is-open' : '')}>
      <button type="button" className="custom-toggle" aria-expanded={customOpen} onClick={() => setCustomOpen(open => !open)}>
        <Icon name="plus" size="sm" />{t('builder.custom.toggle')}
      </button>
      {customOpen && <CustomPartForm key={category + (selected?.source ?? '')} category={category} current={selected} onSave={onCustom} />}
      {selected?.source === 'custom' && <div className="part-card is-selected">
        <PricePanel category={category} label={selected.name} selected={selected} digikala={digikala} onPrice={onPrice} onRemove={onRemove} />
      </div>}
    </div>

    <div className="step-nav">
      <button type="button" className="button ghost" onClick={onBack} disabled={isFirst}><Icon name="back" />{t('common.back')}</button>
      <button type="button" className={'button ' + (selected ? 'primary' : 'secondary')} onClick={onNext}>{nextLabel}<Icon name="arrow" /></button>
    </div>
  </section>
}
