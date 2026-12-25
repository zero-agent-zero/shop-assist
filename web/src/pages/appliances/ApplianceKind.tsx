import { useEffect, useId, useRef, useState } from 'react'
import { Icon } from '../../components/Icon'
import { LoadMore } from '../../components/LoadMore'
import { OfferLine } from '../../components/Offers'
import { useI18n } from '../../i18n'
import { api, errorCode, type Appliance, type ApplianceKind as Kind, type ApplianceOffer, type ErrorCode } from '../../lib/api'
import { amountValue, cleanAmount } from '../../lib/draft'
import { compareAgainMs, compareAgainTimes, mergeResults, sells } from '../../lib/results'
import { Link, navigate, useLocation } from '../../lib/router'
import { compareHref, keep, maxKept, useShortlist } from '../../lib/shortlist'
import { ProductImage } from '../builder/ShopPicker'
import { choiceKey, kindName, kinds } from './kinds'
import { AddToSet, ListSelect } from './SetParts'
import { useSyncedHomeSet } from '../../lib/homeSet'

type SearchState =
  | { kind: 'loading' }
  | { kind: 'done'; products: Appliance[]; failedShops: string[]; page: number; hasMore: boolean; comparing: boolean; more: 'idle' | 'loading' | ErrorCode }
  | { kind: 'error'; code: ErrorCode }

const maxQuery = 100
const sorts = ['suggested', 'cheap', 'expensive'] as const
type Sort = (typeof sorts)[number]

/** An error in words that fit a page with no price to type in. */
export function useApplianceError() {
  const { t } = useI18n()
  return (code: ErrorCode) => code === 'shop_unavailable' || code === 'shops_disabled' ? t('appliances.unavailable') : t(`errors.${code}`)
}

export function ApplianceKind({ kind }: { kind: Kind }) {
  const { t, tp, shopName, formatNumber, formatToman } = useI18n()
  const base = useId()
  const errorText = useApplianceError()
  const { query } = useLocation()
  // Everything that shapes the list is in the address, so it can be shared and survives going back.
  const choice = kinds[kind].choices.find(code => code === query.get('choice')) ?? ''
  const words = (query.get('q') ?? '').trim().slice(0, maxQuery)
  const sort: Sort = sorts.find(option => option === query.get('sort')) ?? 'suggested'
  const maker = query.get('maker') ?? ''
  const max = amountValue(query.get('max') ?? '')
  const withSoldOut = query.get('all') === '1'

  const [typed, setTyped] = useState(words)
  const [typedMax, setTypedMax] = useState(query.get('max') ?? '')
  const [state, setState] = useState<SearchState>({ kind: 'loading' })
  const [retry, setRetry] = useState(0)
  const search = useRef<AbortController | undefined>(undefined)
  const kept = useShortlist(kind)
  const inSet = useSyncedHomeSet().items.find(item => item.kind === kind)

  function change(values: Record<string, string>) {
    const next = new URLSearchParams(location.search)
    for (const [name, value] of Object.entries(values)) {
      if (value) next.set(name, value)
      else next.delete(name)
    }
    const text = next.toString()
    navigate(`/appliances/${kind}${text ? '?' + text : ''}`, { replace: true })
  }

  // Going back changes the address without typing.
  useEffect(() => setTyped(words), [words])

  /** Asks for a page again while its models were not all looked up in the other shops. */
  function compareAgain(page: number, controller: AbortController, left = compareAgainTimes) {
    window.setTimeout(() => {
      if (controller.signal.aborted) return
      api.applianceSearch(kind, choice, words, page, controller.signal).then(result => {
        if (controller.signal.aborted) return
        const again = Boolean(result.comparing) && left > 1
        setState(current => current.kind === 'done' ? { ...current, products: mergeResults(current.products, result.products), comparing: again } : current)
        if (again) compareAgain(page, controller, left - 1)
      }).catch(() => {
        if (!controller.signal.aborted) setState(current => current.kind === 'done' ? { ...current, comparing: false } : current)
      })
    }, compareAgainMs)
  }

  useEffect(() => {
    const controller = new AbortController()
    search.current = controller
    setState({ kind: 'loading' })
    api.applianceSearch(kind, choice, words, 1, controller.signal).then(result => {
      if (controller.signal.aborted) return
      setState({ kind: 'done', products: result.products, failedShops: result.failedShops, page: 1, hasMore: Boolean(result.hasMore), comparing: Boolean(result.comparing), more: 'idle' })
      if (result.comparing) compareAgain(1, controller)
    }).catch(failure => { if (!controller.signal.aborted) setState({ kind: 'error', code: errorCode(failure) }) })
    return () => controller.abort()
    // compareAgain reads only what this effect depends on.
  }, [kind, choice, words, retry])

  function loadMore() {
    const controller = search.current
    if (!controller || state.kind !== 'done' || state.more === 'loading') return
    const page = state.page + 1
    setState({ ...state, more: 'loading' })
    api.applianceSearch(kind, choice, words, page, controller.signal).then(result => {
      if (controller.signal.aborted) return
      setState(current => current.kind !== 'done' ? current : {
        ...current, products: mergeResults(current.products, result.products), page, hasMore: Boolean(result.hasMore), more: 'idle',
        comparing: current.comparing || Boolean(result.comparing),
        failedShops: [...new Set([...current.failedShops, ...result.failedShops])],
      })
      if (result.comparing) compareAgain(page, controller)
    }).catch(failure => {
      if (!controller.signal.aborted) setState(current => current.kind === 'done' ? { ...current, more: errorCode(failure) } : current)
    })
  }

  const products = state.kind === 'done' ? state.products : []
  const makers = [...new Set(products.flatMap(product => product.maker ?? []))].sort((a, b) => a.localeCompare(b, 'fa'))
  if (maker && !makers.includes(maker)) makers.unshift(maker)
  const shown = products.filter(product => {
    const price = cheapest(product)
    return (withSoldOut || price !== null) && (!maker || product.maker === maker)
      && (max === null || Number.isNaN(max) || (price !== null && price <= max))
  })
  if (sort !== 'suggested') {
    shown.sort((a, b) => {
      const [x, y] = [cheapest(a), cheapest(b)]
      if (x === null || y === null) return Number(x === null) - Number(y === null)
      return sort === 'cheap' ? x - y : y - x
    })
  }
  const filtered = Boolean(maker || max !== null || withSoldOut)
  const soldOut = products.filter(product => cheapest(product) === null).length

  function clearFilters() {
    setTypedMax('')
    change({ maker: '', max: '', all: '' })
  }

  // What narrows the list right now, each with its way out.
  const applied = [
    maker && { name: 'maker', text: maker, clear: () => change({ maker: '' }) },
    max !== null && !Number.isNaN(max) && { name: 'max', text: t('appliances.upTo', { amount: formatToman(max) }), clear: () => { setTypedMax(''); change({ max: '' }) } },
    withSoldOut && { name: 'all', text: t('appliances.soldOutToo'), clear: () => change({ all: '' }) },
  ].filter(filter => filter !== false && filter !== '')

  return <section className="container page appliances-page">
    <Link className="text-button" href="/appliances"><Icon name="back" size="sm" />{t('appliances.allKinds')}</Link>
    <header className="appliances-head">
      <h1>{t(kindName(kind))}</h1>
      <p className="lede">{t(`appliances.kinds.${kind}.question`)}</p>
      {inSet && <Link className="set-current" href="/appliances/set" data-testid="set-current"><Icon name="check" size="sm" /><span>{t('homeSet.current')} <bdi>{inSet.name}</bdi></span></Link>}
      <ListSelect label={t('homeSet.addTo')} />
    </header>

    <div className="choice-grid" role="group" aria-label={t(`appliances.kinds.${kind}.question`)}>
      {['', ...kinds[kind].choices].map(code => <button key={code} type="button" className="choice" aria-pressed={choice === code}
        data-testid={`choice-${code || 'any'}`} onClick={() => change({ choice: code })}>
        <strong>{code ? t(choiceKey(kind, code, 'name')) : t('appliances.any')}</strong>
        <span>{code ? t(choiceKey(kind, code, 'hint')) : t('appliances.anyHint')}</span>
      </button>)}
    </div>
    <details className="buying-tips">
      <summary><Icon name="info" size="sm" />{t('appliances.tipsTitle')}</summary>
      <ul>
        <li>{t(`appliances.kinds.${kind}.tip1`)}</li>
        <li>{t(`appliances.kinds.${kind}.tip2`)}</li>
      </ul>
    </details>

    <div className="catalog-bar">
      <form className="appliance-search" role="search" onSubmit={event => { event.preventDefault(); change({ q: typed.trim() }) }}>
        <div className="field search-field">
          <label htmlFor={base + '-q'} className="visually-hidden">{t('appliances.searchLabel', { kind: t(kindName(kind)) })}</label>
          <Icon name="search" />
          <input id={base + '-q'} type="search" dir={typed ? 'auto' : undefined} value={typed} maxLength={maxQuery} autoComplete="off" enterKeyHint="search"
            placeholder={t('appliances.searchPlaceholder')}
            onChange={event => { setTyped(event.target.value); if (!event.target.value && words) change({ q: '' }) }} />
        </div>
        <button type="submit" className="button secondary">{t('appliances.search')}</button>
      </form>
      <div className="sort-field">
        <label className="field-label" htmlFor={base + '-sort'}>{t('appliances.sort')}</label>
        <select id={base + '-sort'} value={sort} onChange={event => change({ sort: event.target.value === 'suggested' ? '' : event.target.value })}>
          {sorts.map(option => <option key={option} value={option}>{t(`appliances.sorts.${option}`)}</option>)}
        </select>
      </div>
    </div>
    <div className="catalog">
      <aside className="panel appliance-filters" aria-labelledby={base + '-filters'}>
        <h2 id={base + '-filters'}>{t('appliances.filters')}</h2>
        <div className="filter-row">
          <div className="field">
            <label htmlFor={base + '-max'}>{t('appliances.maxPrice')}</label>
            <div className="amount-input">
              <input id={base + '-max'} inputMode="numeric" dir="ltr" value={typedMax && amountValue(typedMax) ? formatNumber(amountValue(typedMax)!) : typedMax}
                onChange={event => {
                  const value = cleanAmount(event.target.value).replace(/[^0-9]/g, '').slice(0, 12)
                  setTypedMax(value)
                  change({ max: value })
                }} />
              <span className="amount-unit">{t('common.tomanUnit')}</span>
            </div>
          </div>
          <div className="field">
            <label htmlFor={base + '-maker'}>{t('appliances.maker')}</label>
            <select id={base + '-maker'} value={maker} onChange={event => change({ maker: event.target.value })}>
              <option value="">{t('appliances.allMakers')}</option>
              {makers.map(name => <option key={name} value={name}>{name}</option>)}
            </select>
          </div>
        </div>
        <label className="check-field">
          <input type="checkbox" checked={withSoldOut} onChange={event => change({ all: event.target.checked ? '1' : '' })} />
          {t('appliances.withSoldOut')}
        </label>
      </aside>

      <div className="catalog-results">
        {applied.length > 0 && <div className="applied" role="group" aria-label={t('appliances.applied')}>
          {applied.map(filter => <button key={filter.name} type="button" aria-label={t('appliances.removeFilter', { name: filter.text })} onClick={filter.clear}>
            <bdi>{filter.text}</bdi><Icon name="x" size="sm" />
          </button>)}
          {applied.length > 1 && <button type="button" className="text-button" onClick={clearFilters}>{t('appliances.clearFilters')}</button>}
        </div>}
        <div className="appliance-status" role="status" aria-live="polite">
          {state.kind === 'loading' && <p className="loading"><span className="spinner" aria-hidden="true" />{t('appliances.searching')}</p>}
          {state.kind === 'done' && shown.length > 0 && <p className="picker-scope" data-testid="appliance-count">{tp('appliances.count', shown.length)}</p>}
          {state.kind === 'done' && state.comparing && <p className="loading" data-testid="comparing"><span className="spinner" aria-hidden="true" />{t('appliances.comparing')}</p>}
          {state.kind === 'done' && state.failedShops.length > 0 && <p className="field-hint">{t('builder.price.failedShops', { shops: state.failedShops.map(shopName).join(', ') })}</p>}
        </div>
        {state.kind === 'error' && <div className="alert" role="alert">
          <Icon name="alert" size="sm" /><span>{errorText(state.code)}</span>
          <button type="button" className="text-button" onClick={() => setRetry(value => value + 1)}>{t('common.retry')}</button>
        </div>}
        {state.kind === 'loading' && <div className="appliance-grid" aria-hidden="true">
          {[0, 1, 2, 3].map(index => <div key={index} className="skeleton picker-skeleton" />)}
        </div>}

        {state.kind === 'done' && shown.length === 0 && <div className="empty-note empty-store" data-testid="appliances-empty">
          <p>{products.length === 0 ? t('appliances.none') : soldOut === products.length && !withSoldOut ? t('appliances.allSoldOut') : t('appliances.noneFiltered')}</p>
          {products.length > 0 && soldOut === products.length && !withSoldOut
            ? <button type="button" className="button secondary" onClick={() => change({ all: '1' })}>{t('appliances.showSoldOut')}</button>
            : products.length > 0 && filtered
              ? <button type="button" className="button secondary" onClick={clearFilters}>{t('appliances.clearFilters')}</button>
              : (choice || words) && <button type="button" className="button secondary" onClick={() => change({ choice: '', q: '' })}>{t('appliances.showAll')}</button>}
        </div>}

        <ul className="appliance-grid" aria-label={t(kindName(kind))}>
          {shown.map(product => <ApplianceCard key={product.offers.map(offer => offer.ref).sort()[0]} kind={kind} product={product} comparing={state.kind === 'done' && state.comparing}
            full={kept.length >= maxKept} kept={kept.some(item => product.offers.some(offer => offer.ref === item.ref))}
            onKeep={on => keep(kind, on
              ? [...kept, { ref: product.ref, title: product.title, image: product.offers.find(offer => offer.image)?.image }]
              : kept.filter(item => !product.offers.some(offer => offer.ref === item.ref)))} />)}
        </ul>
        {/* With nothing to show it would go through every page by itself, so it waits for a click. */}
        {state.kind === 'done' && state.hasMore && shown.length === 0 && <button type="button" className="button secondary" disabled={state.more === 'loading'} onClick={loadMore}>
          {state.more === 'loading' ? t('common.loadingMore') : t('common.showMore')}
        </button>}
        {state.kind === 'done' && state.hasMore && shown.length > 0 && <LoadMore shown={state.page} busy={state.more === 'loading'}
          error={state.more !== 'idle' && state.more !== 'loading' ? errorText(state.more) : undefined} onMore={loadMore} />}
      </div>
    </div>

    {kept.length > 0 && <aside className="compare-bar" aria-label={t('appliances.shortlist')} data-testid="compare-bar">
      <ul className="compare-thumbs">
        {kept.map(item => <li key={item.ref}>
          <ProductImage src={item.image} size={40} />
          <button type="button" aria-label={t('appliances.removeNamed', { name: item.title })} onClick={() => keep(kind, kept.filter(other => other.ref !== item.ref))}><Icon name="x" size="sm" /></button>
        </li>)}
      </ul>
      <span className="compare-count" role="status">{kept.length > 1 ? t('appliances.keptOf', { count: kept.length, max: maxKept }) : t('appliances.keepOneMore')}</span>
      {kept.length > 1 && <Link className="button primary" href={compareHref(kind, kept.map(item => item.ref))}>{t('appliances.compare')}</Link>}
    </aside>}
  </section>
}

function cheapest(product: Appliance): number | null {
  return product.offers.filter(sells).reduce<number | null>((least, offer) => least === null || offer.priceTomans! < least ? offer.priceTomans : least, null)
}

/** A model's offers: each shop's best one, and its other listings (mostly other colours) folded away. */
export function ApplianceOffers({ offers, labelledBy }: { offers: ApplianceOffer[]; labelledBy: string }) {
  const { tp } = useI18n()
  const best = offers.filter((offer, index) => offers.findIndex(other => other.shop === offer.shop) === index)
  const rest = offers.filter(offer => !best.includes(offer))
  const compared = new Set(offers.filter(sells).map(offer => offer.shop)).size > 1
  const line = (offer: ApplianceOffer, cheapestOffer: boolean) => <OfferLine key={offer.ref} testId="appliance-offer" cheapestTestId="appliance-cheapest"
    shop={offer.shop} url={offer.url} title={offer.title} priceTomans={offer.priceTomans} inStock={offer.inStock} cheapest={cheapestOffer} />
  return <>
    <ul className="offer-list" aria-labelledby={labelledBy}>{best.map((offer, index) => line(offer, compared && index === 0 && sells(offer)))}</ul>
    {rest.length > 0 && <details className="more-offers">
      <summary>{tp('appliances.moreOffers', rest.length)}</summary>
      <ul className="offer-list" aria-labelledby={labelledBy}>{rest.map(offer => line(offer, false))}</ul>
    </details>}
  </>
}

function ApplianceCard({ kind, product, comparing, kept, full, onKeep }: {
  kind: Kind
  product: Appliance
  comparing: boolean
  kept: boolean
  /** The shortlist has no room left. */
  full: boolean
  onKeep: (on: boolean) => void
}) {
  const { t, shopName } = useI18n()
  const id = useId()
  const unit = kinds[kind].unit
  return <li className={'product-card appliance-card' + (kept ? ' is-kept' : '')} data-testid="appliance">
    <div className="product-head">
      <ProductImage src={product.offers.find(offer => offer.image)?.image} size={88} />
      <div className="appliance-name">
        <h2 id={id} className="product-name"><bdi>{product.title}</bdi></h2>
        {unit && <span className={'pill' + (product.size ? ' info' : '')}>{product.size ? t(unit, { size: product.size }) : t('appliances.sizeUnknown')}</span>}
      </div>
    </div>
    <ApplianceOffers offers={product.offers} labelledBy={id} />
    {product.missing?.length && !comparing ? <p className="field-hint" data-testid="missing-shop">{t('appliances.notAt', { shops: product.missing.map(shopName).join(', ') })}</p> : null}
    <div className="card-actions">
    <AddToSet kind={kind} product={product} describedBy={id} />
    <button type="button" className={'button small keep-button ' + (kept ? 'secondary' : 'ghost')} aria-pressed={kept} aria-describedby={id} data-testid="keep"
      disabled={full && !kept} title={full && !kept ? t('appliances.full', { max: maxKept }) : undefined} onClick={() => onKeep(!kept)}>
      <Icon name={kept ? 'check' : 'plus'} size="sm" />{t(kept ? 'appliances.keptOne' : 'appliances.keep')}
    </button>
    </div>
  </li>
}
