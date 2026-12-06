import { useEffect, useRef, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { StatusIcon } from '../components/Checks'
import { Icon, type IconName } from '../components/Icon'
import { useI18n } from '../i18n'
import { api, categories, rules, type Category, type Part, type Preset } from '../lib/api'
import { Link } from '../lib/router'
import { PresetCard } from './builder/StartScreen'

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

const ruleIcons: Record<(typeof rules)[number], IconName> = {
  cpu_socket: 'cpu', memory_generation: 'cpu', case_form_factor: 'folder', cooler_socket: 'wrench', power_supply: 'bolt',
}

export function PcLanding() {
  const { t, formatNumber } = useI18n()
  const { stage, installed, count, done, current, replay } = useAutoAssemble()
  const [catalog, setCatalog] = useState<Part[]>([])
  const [presets, setPresets] = useState<Preset[]>([])

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([api.catalog(controller.signal), api.presets(controller.signal)])
      .then(([parts, ready]) => { setCatalog(parts); setPresets(ready) })
      .catch(() => { /* The page stays useful without the live catalog. */ })
    return () => controller.abort()
  }, [])

  const steps: { icon: IconName; title: string; body: string }[] = [
    { icon: 'sparkle', title: t('landing.step1Title'), body: t('landing.step1Body') },
    { icon: 'shield', title: t('landing.step2Title'), body: t('landing.step2Body') },
    { icon: 'link', title: t('landing.step3Title'), body: t('landing.step3Body') },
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
          <p className="hero-badge"><Icon name="sparkle" size="sm" />{t('landing.badge')}</p>
          <h1>{t('landing.heroTitle')}</h1>
          <p className="lede">{t('landing.heroBody')}</p>
          <div className="actions">
            <Link className="button primary large" href="/builder?start=1">{t('landing.heroCta')}<Icon name="arrow" /></Link>
            <Link className="button secondary large" href="/pc#presets">{t('landing.heroSecondary')}</Link>
          </div>
          <ul className="trust-list">
            {trust.map(item => <li key={item.text}><Icon name={item.icon} size="sm" />{item.text}</li>)}
          </ul>
        </div>
        <div className="hero-stage" ref={stage}>
          <div className="case-frame hero-frame">
            <CaseVisual installed={installed} label={t('landing.heroCaseLabel')}
              callout={current && current !== 'case' ? { category: current, text: t(`categories.${current}.name`) } : undefined} />
            <div className="hero-caption">
              <ol className="hero-steps" aria-hidden="true">
                {categories.map((category, index) => <li key={category}
                  className={index < count - 1 || done ? 'is-done' : index === count - 1 ? 'is-current' : undefined}
                  title={t(`categories.${category}.name`)} />)}
              </ol>
              <span key={done ? 'done' : current} className="hero-caption-text" aria-hidden="true">
                {done ? t('landing.assembled') : current ? t('landing.assembling', { name: t(`categories.${current}.name`) }) : ' '}
              </span>
              {done && <button type="button" className="text-button quiet hero-replay" onClick={replay}>
                <Icon name="sparkle" size="sm" />{t('landing.replay')}
              </button>}
            </div>
          </div>
          <div className={'hero-float' + (done ? ' is-shown' : '')} aria-hidden="true">
            <StatusIcon status="match" />
            <div>
              <strong>{t('landing.floatTitle')}</strong>
              <span>{t('landing.floatBody', { rules: rules.length })}</span>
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
        <ol className="steps">
          {steps.map((step, index) => <li key={step.title} className="card">
            <span className="step-icon" aria-hidden="true"><Icon name={step.icon} /></span>
            <span className="step-number num" aria-hidden="true">{formatNumber(index + 1)}</span>
            <h3>{step.title}</h3>
            <p>{step.body}</p>
          </li>)}
        </ol>
      </div>
    </section>

    <section className="section section-band" id="presets" aria-labelledby="presets-title">
      <div className="container">
        <div className="section-head">
          <h2 id="presets-title" className="section-title">{t('landing.presetsTitle')}</h2>
          <p>{t('landing.presetsBody')}</p>
        </div>
        <div className="preset-grid">
          {presets.length === 0 && [0, 1, 2, 3].map(index => <div key={index} className="skeleton preset-skeleton" />)}
          {presets.map(preset => <PresetCard key={preset.id} preset={preset} catalog={catalog}
            action={<Link className="button secondary wide" href={'/builder?preset=' + encodeURIComponent(preset.id)}>{t('landing.presetUse')}</Link>} />)}
        </div>
      </div>
    </section>

    <section className="section" id="checks" aria-labelledby="checks-title">
      <div className="container checks-layout">
        <div className="section-head">
          <h2 id="checks-title" className="section-title">{t('landing.checksTitle')}</h2>
          <p>{t('landing.checksBody')}</p>
          <Link className="button secondary" href="/builder?start=1">{t('landing.heroCta')}<Icon name="arrow" size="sm" /></Link>
        </div>
        <ul className="rule-list">
          {rules.map(rule => <li key={rule} className="card">
            <span className="rule-icon" aria-hidden="true"><Icon name={ruleIcons[rule]} /></span>
            <div>
              <h3>{t(`checks.${rule}.name`)}</h3>
              <p>{t(`checks.${rule}.about`)}</p>
            </div>
          </li>)}
        </ul>
      </div>
    </section>

    <section className="section" id="mcp" aria-labelledby="mcp-title">
      <div className="container mcp-card card">
        <span className="mcp-glyph" aria-hidden="true"><Icon name="terminal" size="lg" /></span>
        <div>
          <h2 id="mcp-title">{t('landing.mcpTitle')}</h2>
          <p>{t('landing.mcpBody')}</p>
        </div>
        <a className="button secondary" href="https://github.com/zero-agent-zero/shop-assist/blob/main/docs/mcp.md" target="_blank" rel="noreferrer">
          {t('landing.mcpCta')}<Icon name="external" size="sm" /><span className="visually-hidden">{t('common.opensNewTab')}</span>
        </a>
      </div>
    </section>

    <section className="section final-cta">
      <div className="container">
        <div className="final-card">
          <h2>{t('landing.finalTitle')}</h2>
          <p>{t('landing.finalBody')}</p>
          <Link className="button primary large" href="/builder?start=1">{t('landing.heroCta')}<Icon name="arrow" /></Link>
        </div>
      </div>
    </section>
  </>
}
