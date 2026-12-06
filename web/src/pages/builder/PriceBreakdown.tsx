import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import type { PriceBreakdown as Prices } from '../../lib/api'

/** Subtotals by price source, the oldest Digikala price and the parts still without a price. */
export function PriceBreakdown({ prices, missing }: { prices: Prices; missing: number }) {
  const { t, tp, formatToman, formatDate } = useI18n()
  if (prices.digikalaCount === 0 && prices.manualCount === 0 && missing === 0) return null
  return <section className="price-breakdown" data-testid="price-breakdown" aria-label={t('summary.priceSplit')}>
    <dl>
      {prices.digikalaCount > 0 && <div data-testid="subtotal-digikala">
        <dt><span className="source-tag is-digikala">{t('summary.digikalaSubtotal')}</span><span className="muted">{tp('summary.partCount', prices.digikalaCount)}</span></dt>
        <dd className="money small">{formatToman(prices.digikalaTomans)}</dd>
      </div>}
      {prices.manualCount > 0 && <div data-testid="subtotal-manual">
        <dt><span className="source-tag">{t('summary.manualSubtotal')}</span><span className="muted">{tp('summary.partCount', prices.manualCount)}</span></dt>
        <dd className="money small">{formatToman(prices.manualTomans)}</dd>
      </div>}
    </dl>
    {(prices.oldestDigikalaAt || missing > 0) && <p className="price-breakdown-notes">
      {prices.oldestDigikalaAt && <span><Icon name="clock" size="sm" />{t('summary.oldestUpdate', { date: formatDate(prices.oldestDigikalaAt) })}</span>}
      {missing > 0 && <span><Icon name="info" size="sm" />{tp('summary.missingPrices', missing)}</span>}
    </p>}
  </section>
}
