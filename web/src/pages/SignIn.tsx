import { useEffect, useId, useState, type FormEvent } from 'react'
import { BrandMark } from '../components/Layout'
import { Icon } from '../components/Icon'
import { useI18n } from '../i18n'
import { api, errorCode } from '../lib/api'
import { latinDigits } from '../lib/draft'
import { navigate, useLocation } from '../lib/router'

const resendSeconds = 60

/** Only same-site builder paths are allowed as a post-sign-in destination. */
export function safeNext(value: string | null) {
  return value && /^\/builder(?:\?(?:id=[0-9a-f]{32}|resume=1))?$/.test(value) ? value : '/profile'
}

export function SignIn() {
  const { t } = useI18n()
  const { query } = useLocation()
  const next = safeNext(query.get('next'))
  return <section className="container page account-page">
    <div className="account-panel card">
      <BrandMark />
      <h1>{t('signin.title')}</h1>
      <p className="muted">{t('signin.intro')}</p>
      <SignInForm onVerified={() => navigate(next)} />
      <p className="field-hint privacy"><Icon name="shield" size="sm" />{t('signin.privacy')}</p>
    </div>
  </section>
}

export function SignInForm({ initialPhone = '', onVerified, focusPhone = true }: {
  initialPhone?: string
  onVerified: () => void | Promise<void>
  focusPhone?: boolean
}) {
  const { t, formatNumber } = useI18n()
  const id = useId()
  const [phone, setPhone] = useState(initialPhone)
  const [code, setCode] = useState('')
  const [challenge, setChallenge] = useState<{ stagingCode?: string }>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [wait, setWait] = useState(0)

  useEffect(() => {
    if (wait <= 0) return
    const timer = window.setTimeout(() => setWait(value => value - 1), 1000)
    return () => window.clearTimeout(timer)
  }, [wait])

  async function requestCode() {
    setChallenge(await api.requestCode(latinDigits(phone)))
    setCode('')
    setWait(resendSeconds)
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setBusy(true)
    try {
      if (challenge) {
        await api.verifyCode(latinDigits(phone), latinDigits(code.trim()))
        await onVerified()
      } else {
        await requestCode()
      }
    } catch (failure) {
      setError(t(`errors.${errorCode(failure)}`))
    } finally {
      setBusy(false)
    }
  }

  async function resend() {
    setError('')
    setBusy(true)
    try {
      await requestCode()
    } catch (failure) {
      setError(t(`errors.${errorCode(failure)}`))
    } finally {
      setBusy(false)
    }
  }

  return <form onSubmit={submit} className="stack signin-form">
    <ol className="signin-steps" aria-label={t('signin.stepsLabel')}>
      <li className={challenge ? 'is-done' : 'is-current'} aria-current={challenge ? undefined : 'step'}>
        <span aria-hidden="true">{challenge ? <Icon name="check" size="sm" /> : formatNumber(1)}</span>{t('signin.phone')}
      </li>
      <li className={challenge ? 'is-current' : undefined} aria-current={challenge ? 'step' : undefined}>
        <span aria-hidden="true">{formatNumber(2)}</span>{t('signin.code')}
      </li>
    </ol>
    {challenge ? <>
      <p>{t('signin.codeSent', { phone: '⁦' + phone + '⁩' })}</p>
      <div className="field">
        <label htmlFor={id + '-code'}>{t('signin.code')}</label>
        <input id={id + '-code'} className="code-input" value={code} onChange={event => setCode(event.target.value)}
          inputMode="numeric" autoComplete="one-time-code" dir="ltr" maxLength={6} required autoFocus />
      </div>
      {challenge.stagingCode && <p className="notice info">
        <Icon name="info" size="sm" /><span>{t('signin.stagingCode')} <strong dir="ltr" data-testid="staging-code">{challenge.stagingCode}</strong></span>
      </p>}
    </> : <div className="field">
      <label htmlFor={id + '-phone'}>{t('signin.phone')}</label>
      <input id={id + '-phone'} type="tel" value={phone} onChange={event => setPhone(event.target.value)}
        autoFocus={focusPhone} autoComplete="tel" placeholder={t('signin.phonePlaceholder')} dir="ltr" maxLength={32} required />
    </div>}
    {error && <p className="field-error" role="alert">{error}</p>}
    <button className="button primary large wide" type="submit" disabled={busy}>
      {busy ? t('signin.working') : challenge ? t('signin.verify') : t('signin.getCode')}
    </button>
    {challenge && <div className="signin-secondary">
      <button className="text-button" type="button" disabled={busy || wait > 0} onClick={resend}>
        {wait > 0 ? t('signin.resendIn', { seconds: wait }) : t('signin.resend')}
      </button>
      <button className="text-button" type="button" disabled={busy} onClick={() => {
        setChallenge(undefined)
        setCode('')
        setError('')
      }}>{t('signin.changeNumber')}</button>
    </div>}
  </form>
}
