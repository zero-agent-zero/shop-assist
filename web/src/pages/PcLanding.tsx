import { useEffect, useRef, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { StatusIcon } from '../components/Checks'
import { Icon, type IconName } from '../components/Icon'
import { useI18n } from '../i18n'
import { categories, rules, type Category } from '../lib/api'
import { Link } from '../lib/router'

const prefersReducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

// How long a builder lingers on each part before reaching for the next one:
// long enough for the part to seat and its screws, latches or paste to finish,
// so big, fiddly parts take longer than a drive that clicks into its slot.
const pace: Record<Category, number> = {
  case: 1000, motherboard: 1500, cpu: 1000, cooler: 1250, memory: 1200, storage: 1150, graphics: 1350, power: 1600,
}

/** Installs the parts one by one, as the page's opening moment, once the case is on screen. */
function useAutoAssemble() {
  const stage = useRef<HTMLDivElement>(null)
  const [visible, setVisible] = useState(false)
  const [count, setCount] = useState(() => prefersReducedMotion() ? categories.length : 0)
  const [run, setRun] = useState(0)

  useEffect(() => {
    const element = stage.current
    if (!element || !('IntersectionObserver' in window)) { setVisible(true); return }
    // Start at once when the hero is already on screen; the observer then pauses and resumes it.
    const box = element.getBoundingClientRect()
    if (box.top < window.innerHeight && box.bottom > 0) setVisible(true)
    const observer = new IntersectionObserver(([entry]) => setVisible(entry.isIntersecting), { threshold: .35 })
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    if (!visible || count >= categories.length) return
    const delay = count === 0 ? 400 : pace[categories[count - 1]]
    const timer = window.setTimeout(() => setCount(value => value + 1), delay)
    return () => window.clearTimeout(timer)
  }, [count, visible])

  const installed: Partial<Record<Category, string>> = {}
  categories.slice(0, count).forEach(category => { installed[category] = 'demo-' + run })
  return {
    stage, installed, count, done: count >= categories.length,
    current: count > 0 ? categories[count - 1] : undefined,
    replay: () => { setRun(value => value + 1); setCount(0) },
  }
}

export function PcLanding() {
  const { t, formatNumber } = useI18n()
  const { stage, installed, count, done, current, replay } = useAutoAssemble()
  const steps: { title: string; body: string }[] = [
    { title: t('landing.step1Title'), body: t('landing.step1Body') },
    { title: t('landing.step2Title'), body: t('landing.step2Body') },
    { title: t('landing.step3Title'), body: t('landing.step3Body') },
  ]
  const trust: { icon: IconName; text: string }[] = [
    { icon: 'shield', text: t('landing.trustRules', { rules: rules.length }) },
    { icon: 'wallet', text: t('landing.trustToman') },
    { icon: 'user', text: t('landing.trustNoSignup') },
  ]

  return <>
    <section className="hero">
      <div className="container hero-grid">
        <div className="hero-copy">
          <h1>{t('landing.heroTitle')}</h1>
          <p className="lede">{t('landing.heroBody')}</p>
          <div className="actions">
            <Link className="button accent large" href="/builder">{t('landing.heroCta')}<Icon name="arrow" /></Link>
          </div>
          <ul className="trust-list">
            {trust.map(item => <li key={item.text}><Icon name={item.icon} size="sm" />{item.text}</li>)}
          </ul>
        </div>
        <div className="hero-stage" ref={stage}>
          <CaseVisual installed={installed} label={t('landing.heroCaseLabel')}
            callout={current && current !== 'case' ? { category: current, text: t(`categories.${current}.name`) } : undefined} />
          <div>
            <ol className="install-list" aria-hidden="true">
              {categories.map((category, index) => <li key={category} className={index < count ? 'is-in' : undefined}>
                <i><Icon name="check" size="sm" /></i>{t(`categories.${category}.name`)}
              </li>)}
            </ol>
            <div className="install-verdict">
              <strong aria-hidden="true">{done ? t('landing.floatTitle') : current ? t('landing.assembling', { name: t(`categories.${current}.name`) }) : ' '}</strong>
              {done && <>
                <span aria-hidden="true">{t('landing.floatBody', { rules: rules.length })}</span>
                <button type="button" className="text-button" onClick={replay}><Icon name="refresh" size="sm" />{t('landing.replay')}</button>
              </>}
            </div>
          </div>
        </div>
      </div>
    </section>

    <section className="section" aria-labelledby="how-title">
      <div className="container">
        <div className="section-head">
          <h2 id="how-title" className="section-title">{t('landing.stepsTitle')}</h2>
        </div>
        <ol className="points">
          {steps.map((step, index) => <li key={step.title}>
            <span className="point-number num" aria-hidden="true">{formatNumber(index + 1)}</span>
            <h3>{step.title}</h3>
            <p>{step.body}</p>
          </li>)}
        </ol>
      </div>
    </section>

    <section className="section" id="checks" aria-labelledby="checks-title">
      <div className="container checks-layout">
        <div className="section-head">
          <h2 id="checks-title" className="section-title">{t('landing.checksTitle')}</h2>
          <p>{t('landing.checksBody')}</p>
          <Link className="button secondary" href="/builder">{t('landing.heroCta')}<Icon name="arrow" size="sm" /></Link>
        </div>
        <ul className="rule-list card">
          {rules.map(rule => <li key={rule}>
            <StatusIcon status="match" />
            <div>
              <h3>{t(`checks.${rule}.name`)}</h3>
              <p>{t(`checks.${rule}.about`)}</p>
            </div>
          </li>)}
        </ul>
      </div>
    </section>

    <section className="section">
      <div className="container">
        <div className="final-card">
          <div>
            <h2>{t('landing.finalTitle')}</h2>
            <p>{t('landing.finalBody')}</p>
          </div>
          <Link className="button accent large" href="/builder">{t('landing.heroCta')}<Icon name="arrow" /></Link>
        </div>
      </div>
    </section>
  </>
}
