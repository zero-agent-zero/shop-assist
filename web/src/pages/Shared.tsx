import { useEffect, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { CheckList, SpecChips } from '../components/Checks'
import { Icon } from '../components/Icon'
import { useI18n } from '../i18n'
import { api, categories, type Category, type Part, type SharedBuild } from '../lib/api'
import { fromSelections, rememberDraft } from '../lib/draft'
import { PriceBreakdown } from './builder/PriceBreakdown'
import { Link, navigate } from '../lib/router'

export function Shared({ token }: { token: string }) {
  const { t, tp, formatToman, formatWatts, formatDate } = useI18n()
  const [build, setBuild] = useState<SharedBuild | null>()
  const [catalog, setCatalog] = useState<Part[]>([])

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([api.shared(token, controller.signal), api.catalog(controller.signal)])
      .then(([shared, parts]) => { setBuild(shared); setCatalog(parts) })
      .catch(() => { if (!controller.signal.aborted) setBuild(null) })
    return () => controller.abort()
  }, [token])

  if (build === undefined) return <section className="container page"><p role="status" className="loading"><span className="spinner" aria-hidden="true" />{t('common.loading')}</p></section>
  if (build === null) return <section className="container page narrow">
    <div className="empty-state panel">
      <span className="empty-icon"><Icon name="link" size="lg" /></span>
      <h1>{t('share.notFoundTitle')}</h1>
      <p>{t('share.notFoundBody')}</p>
      <Link className="button primary" href="/builder">{t('share.notFoundCta')}</Link>
    </div>
  </section>

  const installed: Partial<Record<Category, string>> = {}
  build.selections.forEach(selection => {
    const key = selection.catalogId ?? selection.customName ?? ''
    installed[selection.category] = installed[selection.category] ? installed[selection.category] + ' + ' + key : key
  })
  const driveCount = build.selections.filter(selection => selection.category === 'storage').length

  function useThis() {
    // Digikala parts keep their signed quotes; a manual price starts fresh for the new owner.
    const selections = build!.selections.map(selection => selection.priceSource === 'digikala' ? selection : { ...selection, priceUpdatedAt: undefined })
    rememberDraft(fromSelections('', build!.budgetTomans, selections))
    navigate('/builder')
  }

  return <section className="container page shared-page">
    <div className="page-head">
      <div>
        <p className="pill info"><Icon name="link" size="sm" />{t('share.title')}</p>
        <h1><bdi>{build.name}</bdi></h1>
        <p className="muted">{t('share.note')} · {t('profile.updated', { date: formatDate(build.updatedAt) })}</p>
      </div>
      <button type="button" className="button primary" onClick={useThis}><Icon name="copy" size="sm" />{t('share.useThis')}</button>
    </div>
    <div className="shared-grid">
      <div className="shared-side">
        <div className="case-frame"><CaseVisual installed={installed} label={t('builder.caseLabel', { count: Object.keys(installed).length, total: categories.length })} /></div>
        <div className="summary card">
          <div className="summary-total">
            <span className="summary-label">{t('summary.total')}</span>
            <strong className="money">{formatToman(build.totalTomans)}</strong>
            <span className="summary-sub">
              {build.missingPrices > 0 && tp('summary.missingPrices', build.missingPrices)}
              {build.power && <> · {t('summary.power')}: {formatWatts(build.power.estimatedWatts)}</>}
            </span>
          </div>
          <PriceBreakdown prices={build.prices} missing={build.missingPrices} />
          <div className="summary-block"><CheckList checks={build.checks} /></div>
        </div>
      </div>
      <ul className="review-list card compact">
        {categories.flatMap(category => {
          const rows = build.selections.filter(selection => selection.category === category)
          return (rows.length ? rows : [undefined]).map((selection, index) => {
            const part = catalog.find(item => item.id === selection?.catalogId)
            const quote = selection?.priceSource === 'digikala' ? selection.digikala : undefined
            const price = quote ? quote.priceTomans : selection?.priceTomans
            const quantity = selection?.quantity && selection.quantity > 1 ? selection.quantity : 1
            const name = category === 'storage' && driveCount > 1
              ? `${t(`categories.${category}.name`)} (${t('builder.drive', { n: index + 1 })})`
              : t(`categories.${category}.name`)
            return <li key={category + index} className={selection ? 'is-filled' : 'is-missing'}>
              <div className="review-part">
                <span className="review-category">{name}</span>
                <span><bdi className="review-name">{part ? `${part.manufacturer} ${part.model}` : selection?.customName ?? '—'}</bdi>
                  {quantity > 1 && <> <span className="times">{t('summary.times', { n: quantity })}</span></>}</span>
                {selection && <SpecChips category={category} specs={part?.specs ?? selection.specs} aiFields={selection.catalogId ? undefined : selection.aiFields} />}
                {quote && <a className="dk-link" href={quote.url} target="_blank" rel="noopener noreferrer">
                  <bdi>{quote.title}</bdi><Icon name="external" size="sm" /><span className="visually-hidden"> {t('common.opensNewTab')}</span>
                </a>}
              </div>
              {selection && <div className="line-price">
                <span className="money small">{price != null ? formatToman(price) : '—'}</span>
                {quantity > 1 && price != null && <span className="field-hint">{t('builder.lineTotal', { amount: formatToman(price * quantity) })}</span>}
                {quote
                  ? <span className="source-tag is-digikala">{t('builder.price.digikala')}</span>
                  : price != null && <span className="source-tag">{t('share.enteredByOwner')}</span>}
                {quote && !quote.inStock && <span className="pill warn">{t('builder.price.outOfStock')}</span>}
                {quote
                  ? <span className="field-hint">{quote.priceTomans !== null
                    ? t('builder.price.fetchedAt', { date: formatDate(quote.fetchedAt) })
                    : t('builder.price.checkedAt', { date: formatDate(quote.checkedAt) })}</span>
                  : selection.priceUpdatedAt && <span className="field-hint">{t('builder.price.updated', { date: formatDate(selection.priceUpdatedAt) })}</span>}
              </div>}
            </li>
          })
        })}
      </ul>
    </div>
  </section>
}
