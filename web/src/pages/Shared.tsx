import { useEffect, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { CheckList, SpecChips } from '../components/Checks'
import { useI18n } from '../i18n'
import { api, categories, type Category, type Part, type SharedBuild } from '../lib/api'
import { fromSelections, rememberDraft } from '../lib/draft'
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

  if (build === undefined) return <section className="container page"><p role="status" className="loading">{t('common.loading')}</p></section>
  if (build === null) return <section className="container page narrow empty-state">
    <h1>{t('share.notFoundTitle')}</h1>
    <p>{t('share.notFoundBody')}</p>
    <Link className="button primary" href="/builder">{t('share.notFoundCta')}</Link>
  </section>

  const installed: Partial<Record<Category, string>> = {}
  build.selections.forEach(selection => { installed[selection.category] = selection.catalogId ?? selection.customName ?? '' })
  const byCategory = new Map(build.selections.map(selection => [selection.category, selection]))

  function useThis() {
    rememberDraft(fromSelections('', build!.budgetTomans, build!.selections.map(selection => ({ ...selection, priceUpdatedAt: undefined }))))
    navigate('/builder')
  }

  return <section className="container page shared-page">
    <div className="page-head">
      <div>
        <p className="muted">{t('share.title')}</p>
        <h1><bdi>{build.name}</bdi></h1>
        <p className="muted">{t('share.note')}</p>
      </div>
      <button type="button" className="button primary" onClick={useThis}>{t('share.useThis')}</button>
    </div>
    <div className="shared-grid">
      <div className="case-frame"><CaseVisual installed={installed} label={t('builder.caseLabel', { count: build.selections.length, total: categories.length })} /></div>
      <div>
        <div className="summary-total">
          <span className="summary-label">{t('summary.total')}</span>
          <strong className="money">{formatToman(build.totalTomans)}</strong>
          <span className="summary-sub">
            {build.missingPrices > 0 && tp('summary.missingPrices', build.missingPrices)}
            {build.power && <> · {t('summary.power')}: {formatWatts(build.power.estimatedWatts)}</>}
          </span>
        </div>
        <ul className="review-list compact">
          {categories.map(category => {
            const selection = byCategory.get(category)
            const part = catalog.find(item => item.id === selection?.catalogId)
            return <li key={category} className={selection ? 'is-filled' : 'is-missing'}>
              <span className="review-tag" dir="ltr">{t(`categories.${category}.tag`)}</span>
              <div className="review-part">
                <span className="review-category">{t(`categories.${category}.name`)}</span>
                <bdi className="review-name">{part ? `${part.manufacturer} ${part.model}` : selection?.customName ?? '—'}</bdi>
                {selection && <SpecChips category={category} specs={selection.specs} />}
              </div>
              <span className="money small">{selection?.priceTomans != null ? formatToman(selection.priceTomans) : ''}</span>
            </li>
          })}
        </ul>
        <CheckList checks={build.checks} />
        <p className="build-meta">{t('profile.updated', { date: formatDate(build.updatedAt) })}</p>
      </div>
    </div>
  </section>
}
