import { Icon } from '../../components/Icon'
import { ShopBadge } from '../../components/Shop'
import { useI18n } from '../../i18n'
import { type PriceBreakdown as Prices, shopSubtotal } from '../../lib/api'

/** Subtotals by price source, the oldest shop price and the parts still without a price. */
export function PriceBreakdown({ prices, missing }: { prices: Prices; missing: number }) {
  const { t, tp, formatToman, formatDate, shopName } = useI18n()
  const shops = shopSubtotal(prices)
  if (shops.count === 0 && prices.manualCount === 0 && missing === 0) return null
  return <section className="price-breakdown" data-testid="price-breakdown" aria-label={t('summary.priceSplit')}>
    <dl>
      {Object.entries(prices.shops ?? {}).filter(([, total]) => total.count > 0).sort(([a], [b]) => a.localeCompare(b)).map(([code, total]) =>
        <div key={code} data-testid={`subtotal-${code}`}>
          <dt><ShopBadge code={code} label={t('summary.shopSubtotal', { shop: shopName(code) })} /><span className="muted">{tp('summary.partCount', total.count)}</span></dt>
          <dd className="money small">{formatToman(total.tomans)}</dd>
        </div>)}
      {prices.manualCount > 0 && <div data-testid="subtotal-manual">
        <dt><span className="source-tag">{t('summary.manualSubtotal')}</span><span className="muted">{tp('summary.partCount', prices.manualCount)}</span></dt>
        <dd className="money small">{formatToman(prices.manualTomans)}</dd>
      </div>}
    </dl>
    {(shops.oldestAt || missing > 0) && <p className="price-breakdown-notes">
      {shops.oldestAt && <span><Icon name="clock" size="sm" />{t('summary.oldestUpdate', { date: formatDate(shops.oldestAt) })}</span>}
      {missing > 0 && <span><Icon name="info" size="sm" />{tp('summary.missingPrices', missing)}</span>}
    </p>}
  </section>
}
