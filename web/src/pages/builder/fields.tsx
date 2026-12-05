import { useId } from 'react'
import { useI18n } from '../../i18n'
import { amountValue, cleanAmount } from '../../lib/draft'

/** A whole-toman amount input that accepts Persian digits and separators. */
export function AmountField({ label, value, onChange, hint, placeholder, note, disabled, id, hideLabel }: {
  label: string
  value: string
  onChange: (value: string) => void
  hint?: string
  placeholder?: string
  note?: string
  disabled?: boolean
  id?: string
  hideLabel?: boolean
}) {
  const { t, formatNumber } = useI18n()
  const generated = useId()
  const inputId = id ?? generated
  const parsed = amountValue(value)
  const invalid = Number.isNaN(parsed)
  const describedBy = [hint && inputId + '-hint', invalid && inputId + '-error'].filter(Boolean).join(' ') || undefined
  return <div className="field">
    <label htmlFor={inputId} className={hideLabel ? 'visually-hidden' : undefined}>{label}</label>
    <div className="amount-input">
      <input id={inputId} dir="ltr" inputMode="numeric" autoComplete="off" value={value} placeholder={placeholder}
        disabled={disabled} aria-invalid={invalid || undefined} aria-describedby={describedBy}
        onChange={event => onChange(cleanAmount(event.target.value))} />
      <span className="amount-unit" aria-hidden="true">{t('common.tomanUnit')}</span>
    </div>
    {parsed !== null && !invalid && parsed >= 1000 && <span className="field-echo" aria-hidden="true">{formatNumber(parsed)}</span>}
    {hint && <span id={inputId + '-hint'} className="field-hint">{hint}</span>}
    {invalid && <span id={inputId + '-error'} className="field-error">{t('builder.price.invalid')}</span>}
    {note && <span className="field-hint">{note}</span>}
  </div>
}
