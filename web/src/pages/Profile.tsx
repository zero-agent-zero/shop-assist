import { useEffect, useState } from 'react'
import { Icon } from '../components/Icon'
import { LoadMore, useLazyList } from '../components/LoadMore'
import { ShopMark } from '../components/Shop'
import { useI18n } from '../i18n'
import { api, applianceKinds, categories, errorCode, isUnauthenticated, shopSubtotal, type Account, type BuildSummary } from '../lib/api'
import { forgetHomeSet, homeSet, isBlank, maxListName, maxLists, totalsOf, useSyncedHomeSet } from '../lib/homeSet'
import { Link, navigate } from '../lib/router'
import { ListNameForm, useListName } from './appliances/SetParts'

const buildsPerPage = 12

export function Profile() {
  const { t, tp, formatToman, formatDate } = useI18n()
  const [account, setAccount] = useState<Account | null>()
  const [builds, setBuilds] = useState<BuildSummary[]>([])
  const [error, setError] = useState('')
  const [status, setStatus] = useState('')
  const [busy, setBusy] = useState('')
  const [pendingDelete, setPendingDelete] = useState('')

  const { visible, hasMore, showMore } = useLazyList(builds, buildsPerPage)

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([api.me(controller.signal), api.builds(controller.signal)])
      .then(([current, saved]) => { setAccount(current); setBuilds(saved) })
      .catch(failure => {
        if (controller.signal.aborted) return
        if (isUnauthenticated(failure)) setAccount(null)
        else setError(t(`errors.${errorCode(failure)}`))
      })
    return () => controller.abort()
  }, [])

  async function run(id: string, action: () => Promise<void>) {
    setBusy(id)
    setError('')
    setStatus('')
    try {
      await action()
    } catch (failure) {
      setError(t(`errors.${errorCode(failure)}`))
    } finally {
      setBusy('')
    }
  }

  const logout = () => run('logout', async () => {
    await api.logout()
    forgetHomeSet()
    navigate('/signin')
  })

  const remove = (build: BuildSummary) => run(build.id, async () => {
    await api.remove(build.id)
    setBuilds(current => current.filter(item => item.id !== build.id))
    setPendingDelete('')
    setStatus(t('profile.deleted'))
  })

  const duplicate = (build: BuildSummary) => run(build.id, async () => {
    const full = await api.build(build.id)
    const copy = await api.save('', {
      name: t('profile.duplicateName', { name: full.name }).slice(0, 100),
      budgetTomans: full.budgetTomans,
      // A shop price is the server's, not the owner's: only manual prices count as edited.
      selections: full.selections.map(selection => selection.offer ? selection : { ...selection, priceEdited: true }),
    })
    setBuilds(current => [copy, ...current])
    setStatus(t('profile.duplicated'))
  })

  return <section className="container page">
    <div className="page-head">
      <div>
        <h1>{t('profile.title')}</h1>
        {account && <p className="muted account-line"><Icon name="user" size="sm" />{t('profile.signedInAs', { phone: '⁦' + account.phone + '⁩' })}</p>}
      </div>
      {account && <div className="actions">
        <button type="button" className="button ghost" onClick={logout} disabled={Boolean(busy)}><Icon name="logout" size="sm" />{t('profile.signOut')}</button>
      </div>}
    </div>

    {error && <p className="alert" role="alert"><Icon name="alert" size="sm" /><span>{error}</span></p>}
    {status && <p className="notice" role="status"><Icon name="check" size="sm" /><span>{status}</span></p>}
    {account === undefined && !error && <div className="build-grid" aria-busy="true">
      <p role="status" className="visually-hidden">{t('profile.loading')}</p>
      {[0, 1, 2].map(index => <div key={index} className="skeleton build-skeleton" />)}
    </div>}

    {account === null && <div className="empty-state panel">
      <span className="empty-icon"><Icon name="user" size="lg" /></span>
      <h2>{t('profile.guestTitle')}</h2>
      <p>{t('profile.guestBody')}</p>
      <div className="actions">
        <Link className="button primary" href="/signin">{t('profile.guestCta')}</Link>
      </div>
    </div>}

    {account && <section className="saved-section" aria-labelledby="saved-pc" data-testid="saved-pc">
      <div className="saved-head">
        <h2 id="saved-pc"><Icon name="cpu" />{t('nav.pc')}</h2>
        {builds.length > 0 && <Link className="button secondary small" href="/builder"><Icon name="plus" size="sm" />{t('profile.newBuild')}</Link>}
      </div>
      {builds.length === 0 && <div className="panel saved-empty">
        <p>{t('profile.emptyBody')}</p>
        <Link className="button secondary" href="/builder">{t('profile.emptyCta')}</Link>
      </div>}
      {builds.length > 0 && <ul className="build-grid">
        {visible.map(build => {
          const over = build.budgetTomans !== null && build.budgetTomans > 0 && build.totalTomans > build.budgetTomans
          const href = '/builder?id=' + encodeURIComponent(build.id)
          const confirming = pendingDelete === build.id
          return <li key={build.id} className={'build-card card' + (confirming ? ' is-confirming' : '')}>
            <div className="build-card-top">
              <h3><Link href={href}><bdi>{build.name}</bdi></Link></h3>
              {build.shared && <span className="pill info"><Icon name="link" size="sm" />{t('profile.shared')}</span>}
            </div>
            <p className="money">{formatToman(build.totalTomans)}</p>
            {build.prices && shopSubtotal(build.prices).count > 0 && <p className="build-meta" data-testid="profile-price-split">
              {Object.entries(build.prices.shops).filter(([, total]) => total.count > 0).sort(([a], [b]) => a.localeCompare(b))
                .map(([code]) => <ShopMark key={code} code={code} labelled />)}
              {t('profile.priceSplit', { shops: formatToman(shopSubtotal(build.prices).tomans), manual: formatToman(build.prices.manualTomans) })}
            </p>}
            <div className="build-progress" role="img" aria-label={t('profile.parts', { count: build.partCount, total: categories.length })}>
              {categories.map((category, index) => <i key={category} className={index < build.partCount ? 'on' : undefined} />)}
            </div>
            <p className="build-meta">
              <span>{t('profile.parts', { count: build.partCount, total: categories.length })}</span>
              {build.missingPrices > 0 && <span>{tp('profile.noPrice', build.missingPrices)}</span>}
              {over && <span className="pill bad">{t('profile.overBudget')}</span>}
            </p>
            <time className="build-meta" dateTime={build.updatedAt}>{t('profile.updated', { date: formatDate(build.updatedAt) })}</time>
            {confirming
              ? <div className="build-confirm" role="group" aria-label={t('profile.deleteQuestion', { name: build.name })}>
                <p><bdi>{t('profile.deleteQuestion', { name: build.name })}</bdi></p>
                <div className="build-actions">
                  <button type="button" className="button danger small" disabled={Boolean(busy)} onClick={() => remove(build)}>{t('profile.deleteConfirm')}</button>
                  <button type="button" className="button ghost small" onClick={() => setPendingDelete('')}>{t('profile.keep')}</button>
                </div>
              </div>
              : <div className="build-actions">
                <Link className="button primary small" href={href}>{t('profile.open')}</Link>
                <button type="button" className="button secondary small" disabled={Boolean(busy)} onClick={() => duplicate(build)}><Icon name="copy" size="sm" />{t('profile.duplicate')}</button>
                <button type="button" className="button ghost small icon-button danger-hover" disabled={Boolean(busy)}
                  aria-label={t('profile.deleteLabel', { name: build.name })} onClick={() => setPendingDelete(build.id)}><Icon name="trash" size="sm" /></button>
              </div>}
          </li>
        })}
      </ul>}
      {hasMore && <LoadMore shown={visible.length} total={builds.length} onMore={showMore} />}
    </section>}

    {(account || account === null) && <HomeLists guest={account === null} />}
  </section>
}

/** The home lists: the account's, or for a guest the ones in this browser. */
function HomeLists({ guest }: { guest: boolean }) {
  const { t, tp, formatToman } = useI18n()
  const { lists, sync } = useSyncedHomeSet()
  const nameOf = useListName()
  const [naming, setNaming] = useState(false)
  const [pendingDelete, setPendingDelete] = useState('')
  const [status, setStatus] = useState('')
  const shown = lists.filter(list => list.revision || !isBlank(list))
  const full = lists.length >= maxLists

  return <section className="saved-section" aria-labelledby="saved-home" data-testid="saved-home">
    <div className="saved-head">
      <h2 id="saved-home"><Icon name="washer" />{t('nav.appliances')}</h2>
      {shown.length > 0 && !naming && <button type="button" className="button secondary small" disabled={full} onClick={() => { setStatus(''); setNaming(true) }}>
        <Icon name="plus" size="sm" />{t('homeSet.newList')}</button>}
    </div>
    {full && <p className="field-hint">{t('homeSet.listsFull', { max: maxLists })}</p>}
    {naming && <div className="panel"><ListNameForm action={t('homeSet.createList')} onCancel={() => setNaming(false)}
      onSave={name => navigate('/appliances/set?id=' + homeSet.create(name))} /></div>}
    {status && <p className="notice" role="status"><Icon name="check" size="sm" /><span>{status}</span></p>}
    {(sync === 'failed' || sync === 'full') && <p className="alert" role="alert"><Icon name="alert" size="sm" /><span>{t(`homeSet.sync.${sync}`)}</span></p>}
    {shown.length === 0 && sync !== 'unknown' && <div className="panel saved-empty">
      <p>{t('profile.setEmpty')}</p>
      <Link className="button secondary" href="/appliances/set">{t('profile.setCta')}</Link>
    </div>}
    {shown.length > 0 && <ul className="build-grid">
      {shown.map(list => {
        const name = nameOf(list)
        const href = '/appliances/set?id=' + list.id
        const totals = totalsOf(list.items)
        const chosen = list.items.filter(item => item.kind).length
        const confirming = pendingDelete === list.id
        return <li key={list.id} className={'build-card card' + (confirming ? ' is-confirming' : '')} data-testid="home-list">
          <div className="build-card-top"><h3><Link href={href}><bdi>{name}</bdi></Link></h3></div>
          <p className="money">{formatToman(totals.total)}</p>
          <div className="build-progress" aria-hidden="true">
            {applianceKinds.map((kind, index) => <i key={kind} className={index < chosen ? 'on' : undefined} />)}
          </div>
          <p className="build-meta">
            <span>{t('homeSet.chosenOf', { count: chosen, total: applianceKinds.length })}</span>
            {totals.unpriced > 0 && <span>{tp('homeSet.unpriced', totals.unpriced)}</span>}
            {list.budgetTomans !== null && list.budgetTomans > 0 && totals.total > list.budgetTomans && <span className="pill bad">{t('profile.overBudget')}</span>}
          </p>
          <p className="build-meta">{t('homeSet.leftToBuy')}: <bdi>{formatToman(totals.left)}</bdi></p>
          {guest && <p className="build-meta">{t('profile.browserOnly')}</p>}
          {confirming
            ? <div className="build-confirm" role="group" aria-label={t('profile.deleteQuestion', { name })}>
              <p><bdi>{t('profile.deleteQuestion', { name })}</bdi></p>
              <div className="build-actions">
                <button type="button" className="button danger small" onClick={() => { homeSet.delete(list.id); setPendingDelete(''); setStatus(t('homeSet.listDeleted')) }}>{t('profile.deleteConfirm')}</button>
                <button type="button" className="button ghost small" onClick={() => setPendingDelete('')}>{t('homeSet.keepList')}</button>
              </div>
            </div>
            : <div className="build-actions">
              <Link className="button primary small" href={href} data-testid="profile-set">{t('profile.open')}</Link>
              <button type="button" className="button secondary small" disabled={full} onClick={() => {
                homeSet.copy(list.id, Array.from(t('profile.duplicateName', { name })).slice(0, maxListName).join('').trim())
                setStatus(t('profile.duplicated'))
              }}><Icon name="copy" size="sm" />{t('profile.duplicate')}</button>
              <button type="button" className="button ghost small icon-button danger-hover" aria-label={t('profile.deleteLabel', { name })}
                onClick={() => { setStatus(''); setPendingDelete(list.id) }}><Icon name="trash" size="sm" /></button>
            </div>}
        </li>
      })}
    </ul>}
  </section>
}
