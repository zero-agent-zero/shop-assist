import { useEffect, useId, useState } from 'react'
import { Icon } from '../../components/Icon'
import { BestTag } from '../../components/Offers'
import { useI18n, type MessageKey } from '../../i18n'
import { api, errorCode, type ApplianceKind, type ComparedAppliance, type Dimensions, type ErrorCode } from '../../lib/api'
import { latinDigits } from '../../lib/draft'
import { sells } from '../../lib/results'
import { Link, navigate, useLocation } from '../../lib/router'
import { compareHref, keep, maxKept, useShortlist } from '../../lib/shortlist'
import { ProductImage } from '../builder/ShopPicker'
import { ApplianceOffers, useApplianceError } from './ApplianceKind'
import { isKind, kindName } from './kinds'
import { AddToSet, ListSelect } from './SetParts'
import { useSyncedHomeSet } from '../../lib/homeSet'

type State = { kind: 'loading' } | { kind: 'done'; items: ComparedAppliance[]; failed: string[] } | { kind: 'error'; code: ErrorCode }

const sides = ['width', 'height', 'depth'] as const
type Side = (typeof sides)[number]
type Space = Record<Side, string>
/** The rows, in order; mirrors factNames in internal/appliance/specs.go. */
const factCodes = ['capacity', 'energy', 'type', 'resolution', 'refresh', 'inverter', 'power', 'motor', 'spin', 'programs', 'noise', 'frost',
  'width', 'height', 'depth', 'measures', 'weight'] as const

export function ApplianceCompare() {
  const { t } = useI18n()
  const { query } = useLocation()
  const kind = query.get('kind')
  const refs = [...new Set(query.getAll('ref'))].slice(0, maxKept)
  if (isKind(kind) && refs.length > 0) return <Comparison kind={kind} refs={refs} />
  return <section className="container page narrow"><div className="panel empty-state">
    <h1>{t('appliances.compareTitle')}</h1>
    <p>{t('appliances.compareEmpty')}</p>
    <Link className="button primary" href="/appliances">{t('appliances.pickKind')}</Link>
  </div></section>
}

function Comparison({ kind, refs }: { kind: ApplianceKind; refs: string[] }) {
  const { t, shopName } = useI18n()
  const base = useId()
  const errorText = useApplianceError()
  const kept = useShortlist(kind)
  useSyncedHomeSet()
  const [state, setState] = useState<State>({ kind: 'loading' })
  const [retry, setRetry] = useState(0)
  const [onlyDifferent, setOnlyDifferent] = useState(false)
  const [copied, setCopied] = useState<'no' | 'yes' | 'failed'>('no')
  const [space, setSpace] = useState<Space>({ width: '', height: '', depth: '' })
  const wanted = refs.join(' ')

  useEffect(() => {
    const controller = new AbortController()
    // Taking one out needs no new prices for the others.
    setState(current => {
      if (current.kind !== 'done') return { kind: 'loading' }
      const items = current.items.filter(item => wanted.split(' ').includes(item.ref))
      return items.length ? { ...current, items } : { kind: 'loading' }
    })
    api.applianceCompare(kind, wanted.split(' '), controller.signal)
      .then(result => { if (!controller.signal.aborted) setState({ kind: 'done', items: result.items, failed: result.failed }) })
      .catch(failure => { if (!controller.signal.aborted) setState({ kind: 'error', code: errorCode(failure) }) })
    return () => controller.abort()
  }, [kind, wanted, retry])

  function remove(ref: string) {
    keep(kind, kept.filter(item => item.ref !== ref))
    const left = refs.filter(other => other !== ref)
    navigate(left.length ? compareHref(kind, left) : `/appliances/${kind}`, { replace: true })
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(location.href)
      setCopied('yes')
    } catch {
      setCopied('failed')
    }
  }

  const items = state.kind === 'done' ? state.items : []
  const valueOf = (item: ComparedAppliance, code: string) => item.facts.find(fact => fact.code === code)?.value
  const rows = factCodes.filter(code => items.some(item => valueOf(item, code)))
    .filter(code => !onlyDifferent || new Set(items.map(item => valueOf(item, code) ?? '')).size > 1)
  const prices = items.map(item => item.offers.find(sells)?.priceTomans ?? null)
  const least = Math.min(...prices.filter(price => price !== null))
  const hasSpace = sides.some(side => Number(space[side]) > 0)

  return <section className="container page appliances-page">
    <Link className="text-button" href={`/appliances/${kind}`}><Icon name="back" size="sm" />{t('appliances.backTo', { kind: t(kindName(kind)) })}</Link>
    <header className="appliances-head">
      <h1>{t('appliances.compareTitle')}</h1>
      <p className="lede">{t('appliances.compareLede')}</p>
      <div className="actions">
        <button type="button" className="button secondary" onClick={copy}><Icon name="link" size="sm" />{t('appliances.copyLink')}</button>
        <span role="status" className="field-hint compare-copied">{copied !== 'no' && t(copied === 'yes' ? 'appliances.copied' : 'appliances.copyFailed')}</span>
      </div>
      <ListSelect label={t('homeSet.addTo')} />
    </header>

    {state.kind === 'loading' && <>
      <p className="loading" role="status"><span className="spinner" aria-hidden="true" />{t('appliances.reading')}</p>
      <div className="skeleton compare-skeleton" aria-hidden="true" />
    </>}
    {state.kind === 'error' && <div className="alert" role="alert">
      <Icon name="alert" size="sm" /><span>{errorText(state.code)}</span>
      <button type="button" className="text-button" onClick={() => setRetry(value => value + 1)}>{t('common.retry')}</button>
    </div>}

    {items.length > 0 && <>
      {state.kind === 'done' && state.failed.length > 0 && <div className="alert" role="status">
        <Icon name="alert" size="sm" /><span>{t('appliances.someFailed')}</span>
        <button type="button" className="text-button" onClick={() => setRetry(value => value + 1)}>{t('common.retry')}</button>
      </div>}

      <section className="panel space-check" aria-labelledby={base + '-space'}>
        <h2 id={base + '-space'}><Icon name="ruler" />{t('appliances.space.title')}</h2>
        <p className="muted">{t(`appliances.space.${kind === 'tv' ? 'tvHint' : 'hint'}`)}</p>
        <div className="space-fields">
          {sides.map(side => <div key={side} className="field">
            <label htmlFor={`${base}-${side}`}>{t(`appliances.facts.${side}`)}</label>
            <div className="amount-input">
              <input id={`${base}-${side}`} inputMode="decimal" dir="ltr" value={space[side]} data-testid={`space-${side}`}
                onChange={event => setSpace({ ...space, [side]: latinDigits(event.target.value).replace(/[٫]/g, '.').replace(/[^0-9.]/g, '').slice(0, 5) })} />
              <span className="amount-unit">{t('appliances.cm')}</span>
            </div>
          </div>)}
        </div>
      </section>

      <label className="check-field">
        <input type="checkbox" checked={onlyDifferent} onChange={event => setOnlyDifferent(event.target.checked)} />
        {t('appliances.onlyDifferent')}
      </label>

      <div className="compare-scroll" role="region" aria-label={t('appliances.compareTitle')} tabIndex={0}>
        <table className="compare-table" data-testid="compare-table">
          <thead><tr>
            <td />
            {items.map(item => <th key={item.ref} scope="col">
              <div className="compare-product">
                <ProductImage src={item.offers.find(offer => offer.image)?.image} size={96} />
                <bdi id={`${base}-${item.ref}`}>{item.title}</bdi>
                <AddToSet kind={kind} product={item} describedBy={`${base}-${item.ref}`} />
                <button type="button" className="text-button quiet" aria-describedby={`${base}-${item.ref}`} onClick={() => remove(item.ref)}>
                  <Icon name="x" size="sm" />{t('appliances.remove')}
                </button>
              </div>
            </th>)}
          </tr></thead>
          <tbody>
            <tr>
              <th scope="row">{t('appliances.priceRow')}</th>
              {items.map((item, index) => <td key={item.ref} className="compare-offers">
                {items.length > 1 && prices[index] !== null && prices[index] === least && <BestTag>{t('appliances.lowest')}</BestTag>}
                <ApplianceOffers offers={item.offers} labelledBy={`${base}-${item.ref}`} />
                {item.missing?.length ? <p className="field-hint">{t('appliances.notAt', { shops: item.missing.map(shopName).join(', ') })}</p> : null}
              </td>)}
            </tr>
            {hasSpace && <tr data-testid="fit-row">
              <th scope="row">{t('appliances.space.row')}</th>
              {items.map(item => <td key={item.ref}><Fit space={space} dimensions={item.dimensions} /></td>)}
            </tr>}
            {rows.map(code => <tr key={code}>
              <th scope="row">{t(`appliances.facts.${code}`)}</th>
              {items.map(item => {
                const value = valueOf(item, code)
                return <td key={item.ref}>{value ? <bdi>{value}</bdi> : <span className="muted">{t('appliances.notStated')}</span>}</td>
              })}
            </tr>)}
          </tbody>
        </table>
      </div>
      {onlyDifferent && rows.length === 0 && <p className="empty-note">{t('appliances.noDifference')}</p>}
      <p className="field-hint">{t('appliances.factsNote')}</p>
    </>}
  </section>
}

/** Whether an appliance goes into the space: only the sides the visitor gave are compared, and an unstated one is never guessed. */
function Fit({ space, dimensions }: { space: Space; dimensions: Dimensions }) {
  const { t } = useI18n()
  const asked = sides.filter(side => Number(space[side]) > 0)
  const over = asked.filter(side => (dimensions[side] ?? 0) > Number(space[side]))
  const unknown = asked.filter(side => !dimensions[side])
  const names = (list: Side[]) => list.map(side => t(`appliances.facts.${side}` as MessageKey)).join(', ')
  if (over.length) return <span className="fit" data-fit="no"><span className="pill bad"><Icon name="x" size="sm" />{t('appliances.space.tooBig')}</span>{names(over)}</span>
  if (unknown.length) return <span className="fit" data-fit="unknown"><span className="pill warn"><Icon name="alert" size="sm" />{t('appliances.space.unknown')}</span>{names(unknown)}</span>
  return <span className="fit" data-fit="yes"><span className="pill ok"><Icon name="check" size="sm" />{t('appliances.space.fits')}</span></span>
}
