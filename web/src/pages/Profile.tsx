import { useEffect, useState } from 'react'
import { ApiError, api, dateFormat, message, numberFormat, type Account, type BuildSummary } from '../api'

export function Profile() {
  const [account, setAccount] = useState<Account | null>()
  const [builds, setBuilds] = useState<BuildSummary[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [pendingDelete, setPendingDelete] = useState('')
  const [status, setStatus] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    async function load() {
      try {
        const current = await api.me(controller.signal)
        const saved = await api.builds(controller.signal)
        setAccount(current)
        setBuilds(saved)
      } catch (failure) {
        if (controller.signal.aborted) return
        if (failure instanceof ApiError && failure.status === 401) setAccount(null)
        else setError(message(failure))
      }
    }
    void load()
    return () => controller.abort()
  }, [])

  async function logout() {
    setBusy(true)
    setError('')
    try {
      await api.logout()
      location.assign('/signin')
    } catch (failure) {
      setError(message(failure))
      setBusy(false)
    }
  }

  async function remove(build: BuildSummary) {
    setBusy(true)
    setError('')
    try {
      await api.remove(build.id)
      setBuilds(current => current.filter(item => item.id !== build.id))
      setPendingDelete('')
      setStatus('بیلد حذف شد.')
    } catch (failure) {
      setError(message(failure))
    } finally {
      setBusy(false)
    }
  }

  return <section className="page-section">
    <div className="page-heading heading-actions">
      <div><h1>بیلدهای من</h1>{account && <p className="muted"><bdi>{account.phone}</bdi></p>}</div>
      {account && <button type="button" className="button quiet" onClick={logout} disabled={busy}>خروج از حساب</button>}
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {status && <p className="notice" role="status">{status}</p>}
    {account === undefined && !error && <p role="status">در حال بارگیری بیلدها…</p>}
    {account === null && <div className="panel empty">
      <h2>بیلدها در حساب شما ذخیره می‌شوند</h2>
      <p className="muted">برای دیدن یا ویرایش بیلدهای خصوصی وارد شوید.</p>
      <a className="button primary" href="/signin">ورود به حساب</a>
    </div>}
    {account && <>
      <div className="profile-actions"><a className="button primary" href="/builder">ساخت بیلد جدید</a></div>
      {builds.length === 0 && <p className="panel empty muted">هنوز بیلدی ذخیره نشده است.</p>}
      <div className="build-list">
        {builds.map(build => <article className="panel saved-build" key={build.id}>
          <div>
            <h2><a href={'/builder?id=' + encodeURIComponent(build.id)}><bdi>{build.name}</bdi></a></h2>
            <p className="muted">
              {numberFormat.format(build.totalTomans)} تومان
              {build.missingPrices > 0 && <> · {numberFormat.format(build.missingPrices)} قطعه بدون قیمت</>}
            </p>
            <time className="muted" dateTime={build.updatedAt}>{dateFormat.format(new Date(build.updatedAt))}</time>
          </div>
          {pendingDelete === build.id ? <div className="delete-actions">
            <button type="button" className="button danger" onClick={() => remove(build)} disabled={busy}>حذف قطعی</button>
            <button type="button" className="button quiet" onClick={() => setPendingDelete('')} disabled={busy}>انصراف</button>
          </div> : <button type="button" className="button quiet" onClick={() => setPendingDelete(build.id)} disabled={busy}>حذف بیلد</button>}
        </article>)}
      </div>
    </>}
  </section>
}
