import { CheckList } from '../../components/Checks'
import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import { shopSubtotal, type Review } from '../../lib/api'
import { amountValue } from '../../lib/draft'
import { AmountField } from './fields'

/** Running total, budget, power and compatibility. Shown beside every step. */
export function Summary({ idPrefix, review, reviewError, budget, onBudget, partCount, rowCount, totalParts, psuWattage }: {
  idPrefix: string
  review?: Review
  reviewError: string
  budget: string
  onBudget: (value: string) => void
  /** Categories filled, for the "n of 8" progress. */
  partCount: number
  /** Parts sent for review (each drive is one), which missing prices are counted against. */
  rowCount: number
  totalParts: number
  psuWattage?: number
}) {
  const { t, tp, formatToman, formatWatts } = useI18n()
  const budgetValue = amountValue(budget)
  const total = review?.totalTomans ?? 0
  const hasBudget = typeof budgetValue === 'number' && !Number.isNaN(budgetValue) && budgetValue > 0
  const used = hasBudget ? Math.min(total / budgetValue, 1) : 0
  const over = hasBudget && total > budgetValue
  const power = review?.power
  const powerScale = Math.max(psuWattage ?? 0, power?.recommendedWatts ?? 0, 1)
  // Split the total by source only when both kinds of price are in it.
  const split = review?.prices && shopSubtotal(review.prices).count > 0 && review.prices.manualCount > 0 ? review.prices : undefined

  return <div className="summary card">
    <div className="summary-total" aria-live="polite">
      <span className="summary-label"><Icon name="wallet" size="sm" />{t('summary.total')}</span>
      <strong className="money">{review && review.missingPrices < rowCount ? formatToman(total) : '—'}</strong>
      <span className="summary-sub">
        {t('summary.progress', { count: partCount, total: totalParts })}
        {review && review.missingPrices > 0 && <> · {tp('summary.missingPrices', review.missingPrices)}</>}
      </span>
      {split && <span className="summary-split" data-testid="summary-split">
        <span>{t('summary.shopsSubtotal')}: <strong className="num">{formatToman(shopSubtotal(split).tomans)}</strong></span>
        <span>{t('summary.manualSubtotal')}: <strong className="num">{formatToman(split.manualTomans)}</strong></span>
      </span>}
    </div>

    <div className="summary-block">
      <AmountField label={t('summary.budget')} placeholder={t('summary.budgetPlaceholder')} value={budget} onChange={onBudget} id={idPrefix + '-budget'} />
      {hasBudget && <>
        <div className={'meter' + (over ? ' is-over' : '')} role="presentation"><i style={{ inlineSize: used * 100 + '%' }} /></div>
        <p className={'meter-caption' + (over ? ' is-over' : '')}>
          {over ? t('summary.budgetOver', { amount: formatToman(total - budgetValue) }) : t('summary.budgetLeft', { amount: formatToman(budgetValue - total) })}
        </p>
      </>}
    </div>

    <div className="summary-block">
      <span className="summary-label"><Icon name="bolt" size="sm" />{t('summary.power')}</span>
      {power ? <>
        <strong className="power-value num">{formatWatts(power.estimatedWatts)}</strong>
        <div className="meter power-meter" role="presentation">
          <i style={{ inlineSize: Math.min(power.estimatedWatts / powerScale, 1) * 100 + '%' }} />
          {psuWattage ? <b style={{ insetInlineStart: Math.min(psuWattage / powerScale, 1) * 100 + '%' }} /> : null}
        </div>
        <p className="meter-caption">{t('summary.powerRecommended', { value: formatWatts(power.recommendedWatts) })}</p>
      </> : <p className="meter-caption">{t('summary.powerUnknown')}</p>}
    </div>

    <div className="summary-block">
      <span className="summary-label"><Icon name="shield" size="sm" />{t('checks.title')}</span>
      {reviewError && <p className="field-error" role="alert">{reviewError}</p>}
      {review ? <CheckList checks={review.checks} /> : !reviewError && <p className="meter-caption">{t('common.loading')}</p>}
    </div>
  </div>
}
