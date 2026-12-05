import { useEffect, useId, useState, type FormEvent } from 'react'
import { SpecChips, StatusIcon } from '../../components/Checks'
import { useI18n } from '../../i18n'
import { requiredCategories, type Category, type Part, type Specs, type Status, type Suggestion } from '../../lib/api'
import type { DraftPart } from '../../lib/draft'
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
    <h3>{t('builder.custom.title')}</h3>
    <div className="field">
      <label htmlFor={base + '-name'}>{t('builder.custom.name')}</label>
      <input id={base + '-name'} value={name} dir="auto" maxLength={160} required
        placeholder={t('builder.custom.namePlaceholder')} onChange={event => setName(event.target.value)} />
    </div>
    <div className="field-row">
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
    </div>
    <button className="button secondary" type="submit" disabled={!name.trim()}>
      {editing ? t('builder.custom.update') : t('builder.custom.add')}
    </button>
  </form>
}

export function PartStep({ category, parts, selected, suggestions, stepLabel, onChoose, onCustom, onRemove, onPrice, onBack, onNext, isFirst }: {
  category: Category
  parts: Part[]
  selected?: DraftPart
  suggestions?: Suggestion[]
  stepLabel: string
  onChoose: (part: Part) => void
  onCustom: (name: string, specs: Specs) => void
  onRemove: () => void
  onPrice: (price: string) => void
  onBack: () => void
  onNext: () => void
  isFirst: boolean
}) {
  const { t, formatDate } = useI18n()
  const [query, setQuery] = useState('')
  const [customOpen, setCustomOpen] = useState(selected?.source === 'custom')
  const searchId = useId()
  useEffect(() => setCustomOpen(selected?.source === 'custom'), [category, selected?.source])

  const fit = new Map(suggestions?.map(suggestion => [suggestion.partId, suggestion.status]))
  const needle = query.trim().toLowerCase()
  const visible = parts.filter(part => !needle || `${part.manufacturer} ${part.model}`.toLowerCase().includes(needle))
  const optional = !requiredCategories.includes(category)

  return <section className="part-step" aria-labelledby="step-title">
    <header className="step-head">
      <p className="step-count">{stepLabel}{optional && <span className="pill">{t('common.optional')}</span>}</p>
      <h2 id="step-title">{t(`categories.${category}.prompt`)}</h2>
      <p className="step-hint">{t(`categories.${category}.hint`)}</p>
    </header>

    {parts.length > 4 && <div className="field search-field">
      <label htmlFor={searchId} className="visually-hidden">{t('builder.search')}</label>
      <input id={searchId} type="search" value={query} placeholder={t('builder.search')} onChange={event => setQuery(event.target.value)} />
    </div>}

    <ul className="part-list">
      {visible.map(part => {
        const isSelected = selected?.source === part.id
        const status: Status | undefined = fit.get(part.id)
        return <li key={part.id}>
          <button type="button" className={'part-option' + (isSelected ? ' is-selected' : '') + (status ? ' fit-' + status : '')}
            aria-pressed={isSelected} onClick={() => onChoose(part)}>
            <span className="part-brand">{part.manufacturer}</span>
            <span className="part-model" dir="ltr">{part.model}</span>
            <SpecChips category={category} specs={part.specs} />
            <span className="part-fit">
              {status && <><StatusIcon status={status} />{t(`builder.fit.${status}`)}</>}
            </span>
            <span className="part-action">{isSelected ? t('builder.selected') : t('builder.choose')}</span>
          </button>
          <a className="spec-link" href={part.sourceUrl} target="_blank" rel="noreferrer">
            {t('common.manufacturerSpec')}<span className="visually-hidden"> {t('common.opensNewTab')}</span>
          </a>
        </li>
      })}
    </ul>
    {visible.length === 0 && <p className="empty-note">{t('builder.noResults', { query })}</p>}

    <div className="custom-toggle">
      <button type="button" className="text-button" aria-expanded={customOpen} onClick={() => setCustomOpen(open => !open)}>
        {t('builder.custom.toggle')}
      </button>
      {customOpen && <CustomPartForm key={category + (selected?.source ?? '')} category={category} current={selected} onSave={onCustom} />}
    </div>

    {selected && <div className="selected-box">
      {selected.source === 'custom' && <p className="byline">{t('builder.custom.byYou')}: <bdi>{selected.name}</bdi></p>}
      <AmountField label={t('builder.price.label')} hint={t('builder.price.hint')} value={selected.price} onChange={onPrice}
        id={category + '-price'}
        note={selected.priceUpdatedAt ? t('builder.price.updated', { date: formatDate(selected.priceUpdatedAt) }) : undefined} />
      <button type="button" className="text-button danger" onClick={onRemove}>{t('builder.remove')}</button>
    </div>}

    <div className="step-nav">
      <button type="button" className="button ghost" onClick={onBack} disabled={isFirst}>{t('common.back')}</button>
      <button type="button" className="button primary" onClick={onNext}>
        {selected ? t('builder.continue') : optional ? t('builder.skip') : t('common.next')}
      </button>
    </div>
  </section>
}
