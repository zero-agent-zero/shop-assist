import { useEffect, useId, useRef, useState, type CSSProperties } from 'react'
import { Icon } from '../../components/Icon'
import { LoadMore } from '../../components/LoadMore'
import { OfferLine } from '../../components/Offers'
import { useI18n } from '../../i18n'
import { api, errorCode, type Category, type ErrorCode, type PartOffer, type PartResult, type SignedOffer } from '../../lib/api'
import { compareAgainMs, compareAgainTimes, mergeResults, sells } from '../../lib/results'

type SearchState =
  | { kind: 'loading' }
  | { kind: 'done'; parts: PartResult[]; failedShops: string[]; page: number; hasMore: boolean; comparing: boolean; more: 'idle' | 'loading' | ErrorCode }
  | { kind: 'error'; code: ErrorCode }

const debounceMs = 300
const maxQuery = 100

/** Model words to start a search from. Some mean little without the part's name, so it is put before them. */
const ideas: Record<Category, { words: string[]; named?: boolean }> = {
  case: { words: ['ATX', 'Micro ATX', 'Mini ITX'], named: true },
  motherboard: { words: ['B650', 'B850', 'B760', 'Z790'], named: true },
  cpu: { words: ['Ryzen 5', 'Ryzen 7', 'Core i5', 'Core i7'] },
  cooler: { words: ['120', '240', '360'], named: true },
  memory: { words: ['DDR5 16GB', 'DDR5 32GB', 'DDR4 16GB'] },
  storage: { words: ['SSD 1TB', 'SSD 2TB', 'HDD 2TB'] },
  graphics: { words: ['RTX 4060', 'RTX 5060', 'RTX 5070', 'RX 9060 XT'] },
  power: { words: ['650W', '750W', '850W'], named: true },
}

/** One stored part; two listings can also be joined by a shared offer, see mergeResults. */
const samePart = (a: PartResult, b: PartResult) => a.partId !== undefined && a.partId === b.partId

/** A product image from a shop's static host, or an empty square when there is none or it fails to load. */
export function ProductImage({ src, size }: { src?: string; size: number }) {
  // The address that failed, so a new one gets its own try.
  const [failed, setFailed] = useState<string>()
  return src && src !== failed
    ? <img className="product-image" src={src} onError={() => setFailed(src)} width={size} height={size} loading="lazy" decoding="async" alt="" referrerPolicy="no-referrer" />
    : <span className="product-image is-empty" style={{ '--image-size': `${size}px` } as CSSProperties} aria-hidden="true"><Icon name="bag" /></span>
}

/**
 * Why the shops are searched:
 * - add: an empty slot needs a part;
 * - change: another part should replace the chosen one, so the old name is not searched again;
 * - price: the chosen part stays, and its name is searched to find who sells it.
 */
export type PickerPurpose = 'add' | 'change' | 'price'

/** Searches every shop in a native modal dialog and hands back the signed offer the user picks. */
export function ShopPicker({ purpose, category, partName = '', onPick, onClose }: {
  purpose: PickerPurpose
  category: Category
  /** The chosen part, for changing or pricing it. */
  partName?: string
  onPick: (offer: SignedOffer) => void
  onClose: () => void
}) {
  const { t, shopName } = useI18n()
  const base = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const [query, setQuery] = useState(purpose === 'price' ? partName.slice(0, maxQuery) : '')
  const [state, setState] = useState<SearchState>({ kind: 'loading' })
  const [retry, setRetry] = useState(0)
  const immediate = useRef(true)
  const search = useRef<AbortController | undefined>(undefined)

  const categoryName = t(`categories.${category}.name`)
  const typed = query.trim()
  // With nothing typed the shops' products of this category are listed, so there is always something to pick.
  const wanted = typed || categoryName

  // Open as a modal so focus is trapped and Escape closes it; give focus back to the opener afterwards.
  useEffect(() => {
    const element = dialog.current
    if (!element) return
    const opener = document.activeElement instanceof HTMLElement && !element.contains(document.activeElement) ? document.activeElement : null
    if (!element.open) element.showModal()
    // On a touch screen the keyboard would cover half of the results, so the list is shown first and the box is tapped to type.
    if (!window.matchMedia('(pointer: coarse)').matches) {
      input.current?.focus()
      input.current?.select()
    }
    return () => { if (opener?.isConnected) opener.focus({ preventScroll: true }) }
  }, [])

  /** Asks for a page again while its parts were not all looked up in the other shops; the list stays in place. */
  function compareAgain(page: number, controller: AbortController, left = compareAgainTimes) {
    window.setTimeout(() => {
      if (controller.signal.aborted) return
      api.shopSearch(wanted, category, page, controller.signal).then(result => {
        if (controller.signal.aborted) return
        const again = Boolean(result.comparing) && left > 1
        setState(current => current.kind === 'done' ? { ...current, parts: mergeResults(current.parts, result.parts, samePart), comparing: again } : current)
        if (again) compareAgain(page, controller, left - 1)
      }).catch(() => {
        if (!controller.signal.aborted) setState(current => current.kind === 'done' ? { ...current, comparing: false } : current)
      })
    }, compareAgainMs)
  }

  // Debounced search; a new query aborts the request still in flight.
  useEffect(() => {
    const controller = new AbortController()
    search.current = controller
    setState({ kind: 'loading' })
    // New results start at their top, not where the last list was scrolled to.
    list.current?.scrollTo({ top: 0 })
    // Opening, Enter, an idea and Retry search at once; typing waits for a pause.
    const delay = immediate.current ? 0 : debounceMs
    immediate.current = false
    const timer = window.setTimeout(() => {
      api.shopSearch(wanted, category, 1, controller.signal)
        .then(result => {
          if (controller.signal.aborted) return
          setState({ kind: 'done', parts: result.parts, failedShops: result.failedShops, page: 1, hasMore: Boolean(result.hasMore), comparing: Boolean(result.comparing), more: 'idle' })
          if (result.comparing) compareAgain(1, controller)
        })
        .catch(failure => { if (!controller.signal.aborted) setState({ kind: 'error', code: errorCode(failure) }) })
    }, delay)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [wanted, category, retry])

  function loadMore() {
    const controller = search.current
    if (!controller || state.kind !== 'done' || state.more === 'loading') return
    const page = state.page + 1
    setState({ ...state, more: 'loading' })
    api.shopSearch(wanted, category, page, controller.signal)
      .then(result => {
        if (controller.signal.aborted) return
        setState(current => current.kind !== 'done' ? current : {
          ...current, parts: mergeResults(current.parts, result.parts, samePart), page, comparing: current.comparing || Boolean(result.comparing), hasMore: Boolean(result.hasMore), more: 'idle',
          failedShops: [...new Set([...current.failedShops, ...result.failedShops])],
        })
        if (result.comparing) compareAgain(page, controller)
      })
      .catch(failure => {
        if (!controller.signal.aborted) setState(current => current.kind === 'done' ? { ...current, more: errorCode(failure) } : current)
      })
  }

  function searchNow() {
    immediate.current = true
    setRetry(value => value + 1)
  }

  function searchFor(text: string) {
    immediate.current = true
    setQuery(text)
    input.current?.focus()
  }

  const placeholder = purpose === 'price' ? t('builder.price.searchPlaceholder') : t(`categories.${category}.searchExample`)
  // Only once the comparing is over, and only where another shop answered at all.
  const compares = state.kind === 'done' && !state.comparing && new Set(state.parts.flatMap(part => part.offers.map(offer => offer.shop))).size > 1
  const empty = state.kind === 'done' && state.parts.length === 0 && !state.hasMore

  return <dialog className="sheet picker" ref={dialog} aria-labelledby={base + '-title'} data-testid="digikala-picker"
    onClose={onClose} onClick={event => { if (event.target === dialog.current) onClose() }}>
    <div className="picker-body">
      <header className="picker-head">
        <div className="picker-heading">
          <h2 id={base + '-title'}>{t(`builder.picker.${purpose}Title`, { category: categoryName })}</h2>
          {purpose !== 'add' && partName && <p className="picker-current">
            <span>{t(purpose === 'change' ? 'builder.picker.current' : 'builder.picker.pricing')}</span> <bdi>{partName}</bdi>
          </p>}
        </div>
        <button type="button" className="button ghost icon-button" aria-label={t('common.close')} onClick={onClose}>
          <Icon name="x" />
        </button>
        <form className="field search-field" role="search" onSubmit={event => {
          event.preventDefault()
          searchNow()
          // The keyboard's Search key puts it away on a touch screen, so the results show.
          if (window.matchMedia('(pointer: coarse)').matches) input.current?.blur()
        }}>
          <label htmlFor={base + '-query'} className="visually-hidden">{t('builder.picker.searchLabel', { category: categoryName })}</label>
          <Icon name="search" />
          <input ref={input} id={base + '-query'} type="search" dir={query ? 'auto' : undefined} value={query} maxLength={maxQuery} autoComplete="off"
            enterKeyHint="search" placeholder={placeholder} aria-describedby={base + '-status'}
            onChange={event => setQuery(event.target.value)} />
        </form>
        {purpose !== 'price' && <div className="picker-ideas" role="group" aria-label={t('builder.picker.ideas')}>
          <span className="field-hint">{t('builder.picker.ideas')}</span>
          {ideas[category].words.map(word => {
            const text = ideas[category].named ? `${categoryName} ${word}` : word
            return <button key={word} type="button" className="idea" data-testid="search-idea" aria-pressed={typed === text} onClick={() => searchFor(typed === text ? '' : text)}>
              <bdi>{word}</bdi>
            </button>
          })}
        </div>}
      </header>

      {/* Scrolling the results puts the touch keyboard away, so it stops covering them. */}
      <div className="picker-list" ref={list}
        onTouchMove={() => { if (document.activeElement === input.current) input.current?.blur() }}>
        <div id={base + '-status'} className="picker-status" role="status" aria-live="polite">
          {state.kind === 'loading' && <p className="loading"><span className="spinner" aria-hidden="true" />{t('builder.picker.searching')}</p>}
          {state.kind === 'done' && !empty && <p className="picker-scope">
            {typed ? t('builder.picker.resultsFor', { query: typed }) : t('builder.picker.browsing', { category: categoryName })}
          </p>}
          {state.kind === 'done' && state.comparing && <p className="loading" data-testid="comparing"><span className="spinner" aria-hidden="true" />{t('builder.picker.comparing')}</p>}
          {empty && <p className="empty-note">{t('builder.price.noResults')}</p>}
          {state.kind === 'error' && <div className={'alert' + (state.code === 'rate_limited' ? ' is-wait' : '')}>
            <Icon name={state.code === 'rate_limited' ? 'clock' : 'alert'} size="sm" />
            <span>{t(`errors.${state.code}`)}</span>
            <button type="button" className="text-button" onClick={searchNow}>{t('common.retry')}</button>
          </div>}
        </div>
        {state.kind === 'loading' && <div className="picker-results" aria-hidden="true">
          {[0, 1, 2].map(index => <div key={index} className="skeleton picker-skeleton" />)}
        </div>}

        {state.kind === 'done' && state.failedShops.length > 0 && <p className="field-hint" role="status">
          {t('builder.price.failedShops', { shops: state.failedShops.map(shopName).join(', ') })}
        </p>}

        {state.kind === 'done' && <ul className="picker-results" aria-label={t('builder.price.results')}>
          {state.parts.map((part, index) => {
            const titleId = `${base}-part-${index}`
            const compared = part.offers.filter(sells).length > 1
            return <li key={part.offers[0]?.ref ?? index} className="product-card" data-testid="digikala-result">
              <div className="product-head">
                <ProductImage src={part.offers.find(offer => offer.image)?.image} size={72} />
                <bdi id={titleId} className="product-name">{part.title}</bdi>
              </div>
              <ul className="offer-list" aria-labelledby={titleId}>
                {part.offers.map((offer, row) => <PickerOffer key={offer.ref} offer={offer} cheapest={compared && row === 0 && sells(offer)}
                  purpose={purpose} titleId={titleId} onPick={onPick} />)}
              </ul>
              {compares && new Set(part.offers.map(offer => offer.shop)).size === 1 &&
                <p className="field-hint" data-testid="only-at">{t('builder.picker.onlyAt', { shop: shopName(part.offers[0].shop) })}</p>}
            </li>
          })}
        </ul>}
        {state.kind === 'done' && state.hasMore && <LoadMore shown={state.page} busy={state.more === 'loading'}
          error={state.more !== 'idle' && state.more !== 'loading' ? t(`errors.${state.more}`) : undefined} onMore={loadMore} />}
      </div>
    </div>
  </dialog>
}

/** One shop's offer of a part, with the button that picks it. */
function PickerOffer({ offer, cheapest, purpose, titleId, onPick }: {
  offer: PartOffer
  cheapest: boolean
  purpose: PickerPurpose
  titleId: string
  onPick: (offer: SignedOffer) => void
}) {
  const { t, formatDate } = useI18n()
  return <OfferLine testId="shop-offer" cheapestTestId="cheapest-offer" shop={offer.shop} url={offer.url} title={offer.title}
    priceTomans={offer.priceTomans} inStock={offer.inStock} cheapest={cheapest}
    note={offer.inStock ? undefined : t('builder.price.checkedAt', { date: formatDate(offer.offer.checkedAt) })}>
    <button type="button" className="button primary small" data-testid="pick-offer" disabled={offer.priceTomans === null} aria-describedby={titleId} onClick={() => onPick(offer)}>
      {t(`builder.picker.${purpose}Pick`)}
    </button>
  </OfferLine>
}
