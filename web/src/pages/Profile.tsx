import { useEffect, useState } from 'react'
import { useI18n } from '../i18n'
import { api, categories, errorCode, isUnauthenticated, type Account, type BuildSummary } from '../lib/api'
import { Link, navigate } from '../lib/router'

export function Profile() {
  const { t, tp, formatToman, formatDate } = useI18n()
  const [account, setAccount] = useState<Account | null>()
  const [builds, setBuilds] = useState<BuildSummary[]>([])
  const [error, setError] = useState('')
  const [status, setStatus] = useState('')
  const [busy, setBusy] = useState('')
  const [pendingDelete, setPendingDelete] = useState('')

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
      selections: full.selections.map(selection => ({ ...selection, priceEdited: true })),
    })
    setBuilds(current => [copy, ...current])
    setStatus(t('profile.duplicated'))
  })

  return <section className="container page">
    <div className="page-head">
      <div>
        <h1>{t('profile.title')}</h1>
        {account && <p className="muted">{t('profile.signedInAs', { phone: '⁦' + account.phone + '⁩' })}</p>}
      </div>
      {account && <div className="actions">
        <Link className="button primary" href="/builder">{t('profile.newBuild')}</Link>
        <button type="button" className="button ghost" onClick={logout} disabled={Boolean(busy)}>{t('profile.signOut')}</button>
      </div>}
    </div>

    {error && <p className="field-error" role="alert">{error}</p>}
    {status && <p className="notice" role="status">{status}</p>}
    {account === undefined && !error && <p role="status" className="loading">{t('profile.loading')}</p>}

    {account === null && <div className="empty-state panel">
      <h2>{t('profile.guestTitle')}</h2>
      <p>{t('profile.guestBody')}</p>
      <Link className="button primary" href="/signin">{t('profile.guestCta')}</Link>
    </div>}

    {account && builds.length === 0 && <div className="empty-state panel">
      <h2>{t('profile.emptyTitle')}</h2>
      <p>{t('profile.emptyBody')}</p>
      <Link className="button primary" href="/builder">{t('profile.emptyCta')}</Link>
    </div>}

    {account && builds.length > 0 && <ul className="build-grid">
      {builds.map(build => {
        const over = build.budgetTomans !== null && build.budgetTomans > 0 && build.totalTomans > build.budgetTomans
        return <li key={build.id} className="build-card">
          <div className="build-card-top">
            <h2><Link href={'/builder?id=' + encodeURIComponent(build.id)}><bdi>{build.name}</bdi></Link></h2>
            {build.shared && <span className="pill">{t('profile.shared')}</span>}
          </div>
          <div className="build-progress" aria-label={t('profile.parts', { count: build.partCount, total: categories.length })}>
            {categories.map((category, index) => <i key={category} className={index < build.partCount ? 'on' : undefined} />)}
          </div>
          <p className="money">{formatToman(build.totalTomans)}</p>
          <p className="build-meta">
            <span>{t('profile.parts', { count: build.partCount, total: categories.length })}</span>
            {build.missingPrices > 0 && <span>{tp('profile.noPrice', build.missingPrices)}</span>}
            {over && <span className="is-over">{t('profile.overBudget')}</span>}
          </p>
          <time className="build-meta" dateTime={build.updatedAt}>{t('profile.updated', { date: formatDate(build.updatedAt) })}</time>
          <div className="build-actions">
            <Link className="button secondary small" href={'/builder?id=' + encodeURIComponent(build.id)}>{t('profile.open')}</Link>
            <button type="button" className="button ghost small" disabled={Boolean(busy)} onClick={() => duplicate(build)}>{t('profile.duplicate')}</button>
            {pendingDelete === build.id
              ? <>
                <button type="button" className="button danger small" disabled={Boolean(busy)} onClick={() => remove(build)}>{t('profile.deleteConfirm')}</button>
                <button type="button" className="button ghost small" onClick={() => setPendingDelete('')}>{t('common.cancel')}</button>
              </>
              : <button type="button" className="text-button danger" disabled={Boolean(busy)} onClick={() => setPendingDelete(build.id)}>{t('profile.delete')}</button>}
          </div>
        </li>
      })}
    </ul>}
  </section>
}
