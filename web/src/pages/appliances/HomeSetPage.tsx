import { useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { BuyLink } from '../../components/Offers'
import { Icon } from '../../components/Icon'
import { shopOfRef, ShopBadge } from '../../components/Shop'
import { useI18n } from '../../i18n'
import { api, applianceKinds, type HomeItem } from '../../lib/api'
import { amountValue } from '../../lib/draft'
import { connectHomeSet, homeSet, keepHomeSet, maxLists, maxOwnItems, maxQuantity, retryHomeSet, totalsOf, useHomeSet, useSyncedHomeSet } from '../../lib/homeSet'
import { Link, navigate, useLocation } from '../../lib/router'
import { AmountField } from '../builder/fields'
import { ProductImage } from '../builder/ShopPicker'
import { SignInForm } from '../SignIn'
import { kindName, kinds } from './kinds'
import { ListNameForm, ListSelect, useListName } from './SetParts'

/** Prices older than this are read again when the page opens. */
const staleMs = 60 * 60 * 1000

const hrefOf = (id: string) => '/appliances/set?id=' + id

/** The open list, or the one the address names. */
export function HomeSetPage() {
  const { id, lists } = useSyncedHomeSet()
  const asked = useLocation().query.get('id')
  // Once for an address: opening another list elsewhere is not undone.
  const opened = useRef<string | null>(null)
  useLayoutEffect(() => {
    if (!asked || opened.current === asked || !lists.some(list => list.id === asked)) return
    opened.current = asked
    homeSet.open(asked)
  }, [asked, lists])
  return <OpenList key={id} />
}

/** A whole list: what is chosen and missing, what it costs, and what is left of the budget. */
function OpenList() {
  const { t, tp, formatToman } = useI18n()
  const { name, lists, items, budgetTomans, sync, account } = useHomeSet()
  const nameOf = useListName()
  const [naming, setNaming] = useState<'' | 'new' | 'rename'>('')
  const [signingIn, setSigningIn] = useState(false)
  const [prices, setPrices] = useState<'idle' | 'reading' | 'done' | 'failed'>('idle')
  /** What a line cost before its price was read again, by line. */
  const [before, setBefore] = useState<Record<string, number>>({})
  const checked = useRef(false)
  const reading = useRef<AbortController | undefined>(undefined)

  const chosen = applianceKinds.flatMap(kind => items.find(item => item.kind === kind) ?? [])
  const own = items.filter(item => !item.kind)
  const missing = applianceKinds.filter(kind => !chosen.some(item => item.kind === kind))
  const totals = totalsOf(items)
  const budget = budgetTomans ?? 0

  async function readPrices(lines: HomeItem[]) {
    const refs = lines.flatMap(item => item.ref ?? [])
    if (!refs.length) return
    const controller = new AbortController()
    reading.current?.abort()
    reading.current = controller
    setPrices('reading')
    try {
      const result = await api.appliancePrices(refs, controller.signal)
      if (controller.signal.aborted) return
      setBefore(Object.fromEntries(lines.flatMap(item => {
        const now = result.prices.find(price => price.ref === item.ref)
        return now?.inStock && now.priceTomans !== null && item.priceTomans !== null && now.priceTomans !== item.priceTomans ? [[item.id, item.priceTomans]] : []
      })))
      homeSet.applyPrices(result.prices)
      setPrices(result.failed.length ? 'failed' : 'done')
    } catch {
      if (!controller.signal.aborted) setPrices('failed')
    }
  }

  useEffect(() => {
    // The account's set may replace this one, so its prices are the ones to read.
    if (checked.current || sync === 'unknown' || sync === 'choose') return
    checked.current = true
    const stale = chosen.filter(item => !item.bought && (!item.checkedAt || Date.now() - Date.parse(item.checkedAt) > staleMs))
    if (stale.length) void readPrices(stale)
  }, [sync])
  useEffect(() => () => reading.current?.abort(), [])

  const changed = Object.keys(before).length
  const toRead = chosen.filter(item => !item.bought)

  return <section className="container page appliances-page">
    <Link className="text-button" href="/appliances"><Icon name="back" size="sm" />{t('appliances.allKinds')}</Link>
    <div className="page-head set-head">
      <div className="appliances-head">
        <h1><bdi>{nameOf({ name })}</bdi></h1>
        <p className="lede">{t('homeSet.lede')}</p>
        {naming
          ? <ListNameForm key={naming} initial={naming === 'rename' ? nameOf({ name }) : ''} action={t(naming === 'rename' ? 'homeSet.saveName' : 'homeSet.createList')}
            onCancel={() => setNaming('')} onSave={value => {
              setNaming('')
              if (naming === 'rename') homeSet.rename(value)
              else navigate(hrefOf(homeSet.create(value)))
            }} />
          : <div className="list-tools" data-testid="list-tools">
            <ListSelect onOpen={next => navigate(hrefOf(next), { replace: true })} />
            <button type="button" className="button ghost small" onClick={() => setNaming('rename')}><Icon name="edit" size="sm" />{t('homeSet.rename')}</button>
            <button type="button" className="button ghost small" disabled={lists.length >= maxLists} onClick={() => setNaming('new')}><Icon name="plus" size="sm" />{t('homeSet.newList')}</button>
            {lists.length >= maxLists && <span className="field-hint">{t('homeSet.listsFull', { max: maxLists })}</span>}
          </div>}
      </div>
      {items.length > 0 && missing.length > 0 && <div className="actions">
        <Link className="button primary" href="/appliances/set/interview" data-testid="set-interview"><Icon name="sparkle" size="sm" />{t('homeSet.interviewAgain')}</Link>
      </div>}
    </div>

    {sync === 'choose' && account && <section className="panel set-choose" role="alert" data-testid="set-choose">
      <h2>{t('homeSet.chooseTitle')}</h2>
      <p>{t('homeSet.chooseBody')}</p>
      <div className="actions">
        <button type="button" className="button secondary" onClick={() => keepHomeSet('browser')}>{t('homeSet.chooseBrowser', { count: items.length })}</button>
        <button type="button" className="button secondary" onClick={() => keepHomeSet('account')}>{t('homeSet.chooseAccount', { count: account.items.length })}</button>
      </div>
    </section>}

    <div className="set-layout">
      <aside className="summary card set-summary" data-testid="set-summary">
        <div className="summary-total" aria-live="polite">
          <span className="summary-label"><Icon name="wallet" size="sm" />{t('homeSet.total')}</span>
          <strong className="money" data-testid="set-total">{formatToman(totals.total)}</strong>
          <span className="summary-sub">
            {t('homeSet.chosenOf', { count: chosen.length, total: applianceKinds.length })}
            {totals.unpriced > 0 && <> · {tp('homeSet.unpriced', totals.unpriced)}</>}
          </span>
        </div>
        <div className="summary-block">
          <Budget value={budgetTomans} />
          {budget > 0 && <>
            <div className={'meter' + (totals.total > budget ? ' is-over' : '')} role="presentation"><i style={{ inlineSize: Math.min(totals.total / budget, 1) * 100 + '%' }} /></div>
            <p className={'meter-caption' + (totals.total > budget ? ' is-over' : '')} data-testid="set-budget-left">
              {t(totals.total > budget ? 'homeSet.budgetOver' : 'homeSet.budgetLeft', { amount: formatToman(Math.abs(budget - totals.total)) })}
            </p>
          </>}
        </div>
        {items.length > 0 && <dl className="summary-block set-sums">
          <div><dt>{t('homeSet.boughtSum')}</dt><dd data-testid="set-bought">{formatToman(totals.bought)}</dd></div>
          <div><dt>{t('homeSet.leftToBuy')}</dt><dd data-testid="set-left">{formatToman(totals.left)}</dd></div>
        </dl>}
        {(sync === 'saving' || sync === 'saved' || sync === 'failed' || sync === 'full') && <p className="summary-block set-sync" role="status" data-testid="set-sync" data-state={sync}>
          {sync === 'saving' ? <span className="spinner" aria-hidden="true" /> : <Icon name={sync === 'saved' ? 'check' : 'alert'} size="sm" />}
          <span>{t(`homeSet.sync.${sync}`)}</span>
          {sync === 'failed' && <button type="button" className="text-button" onClick={retryHomeSet}>{t('common.retry')}</button>}
        </p>}
      </aside>

      <div className="set-main">
        {items.length === 0 && <div className="panel empty-state" data-testid="set-empty">
          <span className="empty-icon"><Icon name="home" size="lg" /></span>
          <h2>{t('homeSet.emptyTitle')}</h2>
          <p>{t('homeSet.emptyBody')}</p>
          <Link className="button primary" href="/appliances/set/interview" data-testid="set-interview"><Icon name="sparkle" size="sm" />{t('homeSet.doorInterview')}</Link>
        </div>}

        {sync === 'guest' && items.length > 0 && <section className="panel set-save" data-testid="set-save">
          <h2>{t('homeSet.saveTitle')}</h2>
          <p>{t('homeSet.saveBody')}</p>
          {signingIn
            ? <>
              <SignInForm onVerified={async () => { setSigningIn(false); await connectHomeSet() }} />
              <button type="button" className="text-button quiet" onClick={() => setSigningIn(false)}>{t('common.cancel')}</button>
            </>
            : <button type="button" className="button secondary" onClick={() => setSigningIn(true)}>{t('homeSet.saveCta')}</button>}
        </section>}

        {chosen.length > 0 && <section className="set-section" aria-labelledby="set-chosen">
          <div className="set-section-head">
            <h2 id="set-chosen">{t('homeSet.chosen')}</h2>
            {toRead.length > 0 && <button type="button" className="text-button" disabled={prices === 'reading'} onClick={() => void readPrices(toRead)}>
              <Icon name="refresh" size="sm" />{t('homeSet.refresh')}
            </button>}
          </div>
          <p className="field-hint" role="status" data-testid="set-prices">
            {prices === 'reading' && <><span className="spinner" aria-hidden="true" /> {t('homeSet.refreshing')}</>}
            {prices === 'failed' && t('homeSet.pricesFailed')}
            {prices === 'done' && (changed ? tp('homeSet.pricesChanged', changed) : t('homeSet.pricesSame'))}
          </p>
          <ul className="set-list">{chosen.map(item => <SetLine key={item.id} item={item} before={before[item.id]} />)}</ul>
        </section>}

        {missing.length > 0 && <section className="set-section" aria-labelledby="set-missing">
          <h2 id="set-missing">{t('homeSet.missing')}</h2>
          <p className="field-hint">{t('homeSet.missingHint')}</p>
          <ul className="set-missing">
            {missing.map(kind => <li key={kind}><Link href={`/appliances/${kind}`} data-testid={`missing-${kind}`}>
              <Icon name={kinds[kind].icon} /><span>{t(kindName(kind))}</span><Icon name="plus" size="sm" />
            </Link></li>)}
          </ul>
        </section>}

        <section className="set-section" aria-labelledby="set-own">
          <h2 id="set-own">{t('homeSet.ownTitle')}</h2>
          <p className="field-hint">{t('homeSet.ownHint')}</p>
          {own.length > 0 && <ul className="set-list">{own.map(item => <SetLine key={item.id} item={item} />)}</ul>}
          {own.length < maxOwnItems && <OwnItemForm />}
        </section>
      </div>
    </div>
  </section>
}

/** The budget as typed; an amount that is not valid is shown but not kept. */
function Budget({ value }: { value: number | null }) {
  const { t } = useI18n()
  const [typed, setTyped] = useState(value === null ? '' : String(value))
  // The account's set, or the interview, may bring another budget.
  useEffect(() => setTyped(current => amountValue(current) === value ? current : value === null ? '' : String(value)), [value])
  return <AmountField id="set-budget" label={t('homeSet.budget')} placeholder={t('homeSet.budgetPlaceholder')} value={typed} onChange={text => {
    setTyped(text)
    const amount = amountValue(text)
    if (!Number.isNaN(amount)) homeSet.setBudget(amount || null)
  }} />
}

function SetLine({ item, before }: { item: HomeItem; before?: number }) {
  const { t, formatToman, formatNumber } = useI18n()
  const id = useId()
  const unit = item.kind && kinds[item.kind].unit
  const price = item.priceTomans
  return <li className={'set-line card' + (item.bought ? ' is-bought' : '')} data-testid={item.kind ? `set-${item.kind}` : 'set-own-item'}>
    {item.kind && <ProductImage src={item.image} size={72} />}
    <div className="set-line-body">
      {item.kind && <span className="set-line-kind">{t(kindName(item.kind))}{unit && item.size ? <> · {t(unit, { size: item.size })}</> : null}</span>}
      <h3 id={id} className="product-name"><bdi>{item.name}</bdi></h3>
      {item.why && <p className="field-hint" dir="auto">{item.why}</p>}
      <p className="set-line-price">
        <strong>{price === null ? t('homeSet.noPrice') : formatToman(price * item.quantity)}</strong>
        {price !== null && item.quantity > 1 && <span className="muted">{t('homeSet.each', { amount: formatToman(price) })}</span>}
        {before !== undefined && <span className={'pill ' + (price !== null && price < before ? 'ok' : 'warn')} data-testid="set-was">{t('homeSet.was', { amount: formatToman(before) })}</span>}
        {item.soldOut && !item.bought && <span className="pill warn">{t('homeSet.soldOut')}</span>}
        {item.ref && <ShopBadge code={shopOfRef(item.ref)} />}
      </p>
    </div>
    <div className="set-line-actions">
      <label className="check-field"><input type="checkbox" checked={item.bought} aria-describedby={id}
        onChange={event => homeSet.update(item.id, { bought: event.target.checked })} />{t('homeSet.bought')}</label>
      <label className="set-quantity">{t('homeSet.quantity')}
        <select value={item.quantity} aria-describedby={id} onChange={event => homeSet.update(item.id, { quantity: Number(event.target.value) })}>
          {Array.from({ length: maxQuantity }, (_, index) => index + 1).map(count => <option key={count} value={count}>{formatNumber(count)}</option>)}
        </select>
      </label>
      {item.ref && item.url && !item.bought && <BuyLink shop={shopOfRef(item.ref)} url={item.url} available={!item.soldOut} productName={item.name} />}
      {item.kind && !item.bought && <Link className="button ghost small" href={`/appliances/${item.kind}`} aria-describedby={id}><Icon name="swap" size="sm" />{t('homeSet.change')}</Link>}
      <button type="button" className="button ghost small icon-button danger-hover" aria-label={t('homeSet.removeNamed', { name: item.name })}
        onClick={() => homeSet.remove(item.id)}><Icon name="trash" size="sm" /></button>
    </div>
  </li>
}

function OwnItemForm() {
  const { t } = useI18n()
  const id = useId()
  const [name, setName] = useState('')
  const [price, setPrice] = useState('')
  const input = useRef<HTMLInputElement>(null)
  function add(event: FormEvent) {
    event.preventDefault()
    const amount = amountValue(price)
    if (!name.trim() || Number.isNaN(amount)) return
    homeSet.addOwn(name.trim(), amount)
    setName('')
    setPrice('')
    input.current?.focus()
  }
  return <form className="own-form" onSubmit={add} data-testid="own-form">
    <div className="field">
      <label htmlFor={id}>{t('homeSet.ownName')}</label>
      <input ref={input} id={id} value={name} maxLength={80} autoComplete="off" placeholder={t('homeSet.ownNamePlaceholder')} onChange={event => setName(event.target.value)} />
    </div>
    <AmountField label={t('homeSet.ownPrice')} value={price} onChange={setPrice} />
    <button type="submit" className="button secondary" disabled={!name.trim() || Number.isNaN(amountValue(price))}><Icon name="plus" size="sm" />{t('homeSet.ownAdd')}</button>
  </form>
}
