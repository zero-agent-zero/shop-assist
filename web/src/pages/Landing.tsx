import { useEffect, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { StatusIcon } from '../components/Checks'
import { Icon, type IconName } from '../components/Icon'
import { useI18n } from '../i18n'
import { api, categories, rules, type Category, type Part, type Preset } from '../lib/api'
import { Link } from '../lib/router'
import { PresetCard } from './builder/StartScreen'

const prefersReducedMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches

/** Installs one part every few hundred milliseconds, once, as the page's opening moment. */
function useAutoAssemble() {
  const [count, setCount] = useState(() => prefersReducedMotion() ? categories.length : 0)
  useEffect(() => {
    if (count >= categories.length) return
    const timer = window.setTimeout(() => setCount(value => value + 1), count === 0 ? 500 : 420)
    return () => window.clearTimeout(timer)
  }, [count])
  const installed: Partial<Record<Category, string>> = {}
  categories.slice(0, count).forEach(category => { installed[category] = 'demo' })
  return { installed, done: count >= categories.length }
}

const ruleIcons: Record<(typeof rules)[number], IconName> = {
  cpu_socket: 'cpu', memory_generation: 'cpu', case_form_factor: 'folder', cooler_socket: 'wrench', power_supply: 'bolt',
}

export function Landing() {
  const { t, formatNumber } = useI18n()
  const { installed, done } = useAutoAssemble()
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
            <Link className="button secondary large" href="/#presets">{t('landing.heroSecondary')}</Link>
          </div>
          <ul className="trust-list">
            {trust.map(item => <li key={item.text}><Icon name={item.icon} size="sm" />{item.text}</li>)}
          </ul>
        </div>
        <div className="hero-stage">
          <div className="case-frame hero-frame">
            <CaseVisual installed={installed} label={t('landing.heroCaseLabel')} />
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
