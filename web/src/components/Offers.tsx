import type { ReactNode } from 'react'
import { useI18n } from '../i18n'
import { Icon } from './Icon'
import { ShopBadge } from './Shop'

/** The price tag that marks the lowest price among shops or models. */
export function BestTag({ children, testId }: { children: ReactNode; testId?: string }) {
  return <span className="best-tag" data-testid={testId}>{children}</span>
}

/** Opens the product at its shop: "Buy at" when the shop sells it now, "View at" when it does not. */
export function BuyLink({ shop, url, available, strong, productName, testId = 'buy-link', children }: {
  shop: string
  url: string
  available: boolean
  /** The main action of its card. */
  strong?: boolean
  /** Read by screen readers, where several buy links are on one page. */
  productName?: string
  testId?: string
  children?: ReactNode
}) {
  const { t, shopName } = useI18n()
  if (!url) return null
  return <a className={'button small buy-link ' + (available ? strong ? 'buy' : 'buy-soft' : 'ghost')} data-testid={testId}
    href={url} target="_blank" rel="noopener noreferrer">
    {children}
    {t(available ? 'builder.price.buyAt' : 'builder.price.viewAtShop', { shop: shopName(shop) })}
    <Icon name="external" size="sm" />
    <span className="visually-hidden">{productName && <> — <bdi>{productName}</bdi></>} {t('common.opensNewTab')}</span>
  </a>
}

/** How another price differs from the one in the build. */
function PriceDifference({ amount }: { amount: number }) {
  const { t, formatToman } = useI18n()
  return <span className={'offer-diff' + (amount < 0 ? ' is-less' : '')}>
    <bdi>{amount === 0 ? t('builder.price.samePrice')
      : t(amount > 0 ? 'builder.price.priceMore' : 'builder.price.priceLess', { amount: formatToman(Math.abs(amount)) })}</bdi>
  </span>
}

/** One shop's price of a part, as a row of an `offer-list`: the shop, the price and the shop's own title, then what can be done with it. */
export function OfferLine({ shop, title, priceTomans, inStock, url, cheapest, difference, note, children, testId, cheapestTestId, outTestId }: {
  shop: string
  /** The shop's own title: one part's listings can differ in colour, which only the title tells. */
  title: string
  priceTomans: number | null
  inStock: boolean
  url?: string
  cheapest?: boolean
  /** Compared with the price in the build. */
  difference?: number | null
  note?: string
  /** Other actions, shown before the buy link. */
  children?: ReactNode
  testId?: string
  cheapestTestId?: string
  outTestId?: string
}) {
  const { t, formatToman } = useI18n()
  return <li className={'offer' + (cheapest ? ' is-cheapest' : '')} data-testid={testId} data-shop={shop}>
    <ShopBadge code={shop} />
    <span className="offer-price">
      {priceTomans !== null ? <strong><bdi>{formatToman(priceTomans)}</bdi></strong>
        : inStock && <span className="muted">{t('builder.price.unavailable')}</span>}
      {difference !== undefined && difference !== null && <PriceDifference amount={difference} />}
      {cheapest && <BestTag testId={cheapestTestId}>{t('builder.price.cheapest')}</BestTag>}
      {!inStock && <span className="pill warn" data-testid={outTestId}>{t('builder.price.outOfStock')}</span>}
      {note && <span className="offer-note">{note}</span>}
      <span className="offer-name" data-testid="offer-title"><bdi>{title}</bdi></span>
    </span>
    <span className="offer-actions">
      {children}
      {url && <BuyLink shop={shop} url={url} available={inStock && priceTomans !== null} productName={title} />}
    </span>
  </li>
}
