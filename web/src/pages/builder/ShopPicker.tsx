import { useEffect, useId, useRef, useState } from 'react'
import { Icon } from '../../components/Icon'
import { ShopBadge } from '../../components/Shop'
import { useI18n } from '../../i18n'
import { api, errorCode, type Category, type ErrorCode, type PartOffer, type PartResult, type SignedOffer } from '../../lib/api'

type SearchState =
  | { kind: 'idle' }
  | { kind: 'loading' }
  | { kind: 'done'; parts: PartResult[]; failedShops: string[] }
  | { kind: 'error'; code: ErrorCode }

const debounceMs = 300
const maxQuery = 100

/** A product image from a shop's static host, or an empty square when there is none. */
export function ProductImage({ src, size }: { src?: string; size: number }) {
  return src
    ? <img className="dk-image" src={src} width={size} height={size} loading="lazy" decoding="async" alt="" referrerPolicy="no-referrer" />
    : <span className="dk-image is-empty" style={{ inlineSize: size, blockSize: size }} aria-hidden="true"><Icon name="bag" /></span>
}

/** Searches every shop in a native modal dialog and hands back the signed offer the user picks. */
export function ShopPicker({ open, initialQuery, category, onPick, onClose }: {
  open: boolean
  /** The part's category, so the search can store the offers it finds. */
  category?: Category
  initialQuery: string
  onPick: (offer: SignedOffer) => void
  onClose: () => void
}) {
  const { t, shopName } = useI18n()
  const base = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState(initialQuery.slice(0, maxQuery))
  const [state, setState] = useState<SearchState>({ kind: 'idle' })
  const [retry, setRetry] = useState(0)
  const immediate = useRef(false)

  // Open as a modal so focus is trapped and Escape closes it; give focus back to the opener afterwards.
  useEffect(() => {
    const element = dialog.current
    if (!element) return
    if (open) {
      const opener = document.activeElement instanceof HTMLElement && !element.contains(document.activeElement) ? document.activeElement : null
      if (!element.open) element.showModal()
      input.current?.focus()
      input.current?.select()
      return () => { if (opener?.isConnected) opener.focus() }
    }
    if (!open && element.open) element.close()
  }, [open])

  // Debounced search; a new query aborts the request still in flight.
  useEffect(() => {
    const trimmed = query.trim()
    if (!open || !trimmed) {
      setState({ kind: 'idle' })
      return
    }
    const controller = new AbortController()
    setState({ kind: 'loading' })
    // Enter and Retry search at once; typing waits for a pause.
    const delay = immediate.current ? 0 : debounceMs
    immediate.current = false
    const timer = window.setTimeout(() => {
      api.shopSearch(trimmed, category, controller.signal)
        .then(result => { if (!controller.signal.aborted) setState({ kind: 'done', parts: result.parts, failedShops: result.failedShops }) })
        .catch(failure => { if (!controller.signal.aborted) setState({ kind: 'error', code: errorCode(failure) }) })
    }, delay)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [query, open, retry])

  function searchNow() {
    immediate.current = true
    setRetry(value => value + 1)
  }

  const status = state.kind === 'loading' ? t('common.loading')
    : state.kind === 'done' && state.parts.length === 0 ? t('builder.price.noResults')
      : state.kind === 'error' ? t(`errors.${state.code}`)
        : ''

  return <dialog className="sheet picker" ref={dialog} aria-labelledby={base + '-title'} data-testid="digikala-picker"
    onClose={onClose} onClick={event => { if (event.target === dialog.current) onClose() }}>
    <div className="sheet-body picker-body">
      <header className="sheet-head">
        <h2 id={base + '-title'}>{t('builder.price.searchShops')}</h2>
        <button type="button" className="button ghost icon-button" aria-label={t('common.close')} onClick={onClose}>
          <Icon name="x" />
        </button>
      </header>

      <form className="field search-field" role="search" onSubmit={event => { event.preventDefault(); searchNow() }}>
        <label htmlFor={base + '-query'} className="visually-hidden">{t('builder.price.searchPlaceholder')}</label>
        <Icon name="search" />
        <input ref={input} id={base + '-query'} type="search" dir="auto" value={query} maxLength={maxQuery} autoComplete="off"
          enterKeyHint="search" placeholder={t('builder.price.searchPlaceholder')} aria-describedby={base + '-status'}
          onChange={event => setQuery(event.target.value)} />
      </form>

      <div id={base + '-status'} className="picker-status" role="status" aria-live="polite">
        {state.kind === 'loading' && <p className="loading"><span className="spinner" aria-hidden="true" />{status}</p>}
        {state.kind === 'done' && state.parts.length === 0 && <p className="empty-note">{status}</p>}
        {state.kind === 'error' && <div className={'alert' + (state.code === 'rate_limited' ? ' is-wait' : '')}>
          <Icon name={state.code === 'rate_limited' ? 'clock' : 'alert'} size="sm" />
          <span>{status}</span>
          <button type="button" className="text-button" onClick={searchNow}>{t('common.retry')}</button>
        </div>}
      </div>

      {state.kind === 'done' && state.failedShops.length > 0 && <p className="field-hint" role="status">
        {t('builder.price.failedShops', { shops: state.failedShops.map(shopName).join(', ') })}
      </p>}

      {state.kind === 'done' && state.parts.length > 0 && <ul className="picker-results" aria-label={t('builder.price.results')}>
        {state.parts.map((part, index) => {
          const titleId = `${base}-part-${index}`
          const image = part.offers.find(offer => offer.image)?.image
          return <li key={part.partId ?? `${index}-${part.title}`} className="picker-result picker-part" data-testid="digikala-result">
            <ProductImage src={image} size={64} />
            <div className="picker-info">
              <bdi id={titleId} className="picker-title">{part.title}</bdi>
              <ul className="offer-rows" aria-labelledby={titleId}>
                {part.offers.map((offer, row) => <OfferRow key={offer.ref} offer={offer} cheapest={row === 0 && offer.inStock && offer.priceTomans !== null}
                  titleId={titleId} onPick={onPick} />)}
              </ul>
            </div>
          </li>
        })}
      </ul>}
    </div>
  </dialog>
}

/** One shop's offer of a part: shop, price, stock, link and the pick button. */
function OfferRow({ offer, cheapest, titleId, onPick }: {
  offer: PartOffer
  cheapest: boolean
  titleId: string
  onPick: (offer: SignedOffer) => void
}) {
  const { t, formatToman, formatDate, shopName } = useI18n()
  const priced = offer.priceTomans !== null
  const shop = shopName(offer.shop)
  return <li className={'offer-row' + (priced ? '' : ' is-unpriced')} data-testid="shop-offer" data-shop={offer.shop}>
    <span className="offer-shop"><ShopBadge code={offer.shop} /></span>
    <span className="picker-meta">
      {priced ? <strong className="money small">{formatToman(offer.priceTomans!)}</strong>
        : <span className="muted">{t('builder.price.unavailable')}</span>}
      {cheapest && <span className="pill ok" data-testid="cheapest-offer">{t('builder.price.cheapest')}</span>}
      {!offer.inStock && <span className="pill warn">{t('builder.price.outOfStock')}</span>}
    </span>
    {!offer.inStock && <span className="field-hint">{t('builder.price.checkedAt', { date: formatDate(offer.offer.checkedAt) })}</span>}
    <a className="dk-link" href={offer.url} target="_blank" rel="noopener noreferrer">
      {t('builder.price.viewAtShop', { shop })}<Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
    </a>
    <button type="button" className="button secondary small" disabled={!priced} aria-describedby={titleId} onClick={() => onPick(offer)}>
      {t('builder.price.pick')}
    </button>
  </li>
}
