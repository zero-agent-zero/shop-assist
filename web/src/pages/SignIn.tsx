import { useState, type FormEvent } from 'react'
import { api, latinDigits, message } from '../api'

export function SignIn() {
  const destination = new URLSearchParams(location.search).get('next') ?? ''
  const next = /^\/builder(?:\?id=[0-9a-f]{32})?$/.test(destination) ? destination : '/profile'
  return (
    <section className="account-page">
      <div className="panel account-panel">
        <p className="eyebrow"><span aria-hidden="true" /> حساب کاربری</p>
        <h1>ورود با شمارهٔ موبایل</h1>
        <SignInForm onVerified={() => location.assign(next)} />
      </div>
    </section>
  )
}

export function SignInForm({ initialPhone = '', onVerified, focusPhone = false }: {
  initialPhone?: string
  onVerified: () => void | Promise<void>
  focusPhone?: boolean
}) {
  const [phone, setPhone] = useState(initialPhone)
  const [code, setCode] = useState('')
  const [challenge, setChallenge] = useState<{ stagingCode?: string }>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setBusy(true)
    try {
      if (challenge) {
        await api.verifyCode(phone, latinDigits(code.trim()))
        await onVerified()
      } else {
        setChallenge(await api.requestCode(phone))
      }
    } catch (failure) {
      setError(message(failure))
    } finally {
      setBusy(false)
    }
  }

  return <>
    <p className="muted">{challenge ? 'کد ۶ رقمی را برای تأیید شماره وارد کنید.' : 'برای ثبت‌نام یا ورود، شمارهٔ موبایل ایران را وارد کنید.'}</p>
    <form onSubmit={submit} className="stack">
      {challenge ? <>
        <label htmlFor="otp">کد تأیید</label>
        <input id="otp" value={code} onChange={event => setCode(event.target.value)} inputMode="numeric"
          autoComplete="one-time-code" dir="ltr" maxLength={6} required autoFocus />
        {challenge.stagingCode && <div className="notice">کد محیط آزمایشی <strong dir="ltr" data-testid="staging-code">{challenge.stagingCode}</strong></div>}
      </> : <>
        <label htmlFor="phone">شمارهٔ موبایل</label>
        <input id="phone" type="tel" value={phone} onChange={event => setPhone(event.target.value)}
          autoFocus={focusPhone} autoComplete="tel" placeholder="09121234567" dir="ltr" maxLength={32} required />
      </>}
      {error && <p className="error" role="alert">{error}</p>}
      <button className="button primary" type="submit" disabled={busy}>
        {busy ? 'در حال پردازش…' : challenge ? 'تأیید و ورود' : 'دریافت کد'}
      </button>
      {challenge && <button className="button quiet" type="button" disabled={busy} onClick={() => {
        setChallenge(undefined)
        setCode('')
        setError('')
      }}>ویرایش شماره یا دریافت دوبارهٔ کد</button>}
    </form>
  </>
}
