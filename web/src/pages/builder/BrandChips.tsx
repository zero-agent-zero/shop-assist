import { useState, type ReactNode } from 'react'
import { useI18n } from '../../i18n'

export type Brand = { id: string; name: string; nameFa?: string }

/** How many brands show before the list is long enough to search and unfold. */
const shortList = 8

/**
 * Brand chips in two modes. "One brand" picks a single maker, with "no preference" first. "All except" marks the
 * makers the visitor does not want; at least one stays allowed. The shops' most common brands come first; a long
 * list shows those, with a search box (English or Persian) and a button for the rest. Chosen brands always show.
 */
export function BrandChips({ brands, value, excluded, disabled, onChange, chip }: {
  brands: Brand[]
  value: string
  excluded: string[]
  disabled: boolean
  /** One of the two is always empty. */
  onChange: (value: string, excluded: string[]) => void
  chip: (label: string, pressed: boolean, onClick: () => void, disabled?: boolean) => ReactNode
}) {
  const { t, formatNumber } = useI18n()
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [except, setExcept] = useState(excluded.length > 0)
  const long = brands.length > shortList
  const wanted = query.trim().toLowerCase()
  const chosen = (id: string) => id === value || excluded.includes(id)
  const shown = wanted
    ? brands.filter(brand => `${brand.name} ${brand.nameFa ?? ''} ${brand.id}`.toLowerCase().includes(wanted))
    : long && !open ? brands.filter((brand, i) => i < shortList || chosen(brand.id)) : brands
  const lastAllowed = brands.filter(brand => !excluded.includes(brand.id)).length <= 1

  function setMode(next: boolean) {
    if (next === except) return
    setExcept(next)
    if (value || excluded.length) onChange('', [])
  }

  function mode(next: boolean, label: string) {
    return <button type="button" className="button ghost step-mode" data-testid={`step-brand-mode-${next ? 'except' : 'one'}`}
      aria-pressed={except === next} disabled={disabled} onClick={() => setMode(next)}>{label}</button>
  }

  return <>
    {brands.length > 1 && <div className="step-options">
      {mode(false, t('interview.steps.brandOne'))}
      {mode(true, t('interview.steps.brandExcept'))}
    </div>}
    {except && <p className="field-hint">{t('interview.steps.brandExceptHint')}</p>}
    {long && <input type="search" className="step-search" data-testid="step-brand-search" value={query}
      onChange={event => setQuery(event.target.value)}
      placeholder={t('interview.steps.brandSearch')} aria-label={t('interview.steps.brandSearch')} />}
    <div className={`step-options${open || wanted ? ' step-options-long' : ''}${except ? ' step-options-except' : ''}`}>
      {!except && chip(t('interview.steps.noPreference'), value === '', () => onChange('', []))}
      {shown.map(brand => {
        if (!except) return chip(brand.name, value === brand.id, () => onChange(brand.id, []))
        const out = excluded.includes(brand.id)
        return chip(brand.name, out,
          () => onChange('', out ? excluded.filter(id => id !== brand.id) : [...excluded, brand.id]), !out && lastAllowed)
      })}
    </div>
    {wanted && shown.length === 0 && <p className="field-hint" role="status">{t('interview.steps.brandNoMatch')}</p>}
    {long && !wanted && <button type="button" className="button secondary step-more" data-testid="step-brand-more" aria-expanded={open}
      onClick={() => setOpen(!open)}>
      {open ? t('interview.steps.brandLess') : t('interview.steps.brandAll', { n: formatNumber(brands.length) })}
    </button>}
  </>
}
