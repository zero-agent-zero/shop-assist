import { useEffect, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { StatusIcon } from '../components/Checks'
import { useI18n } from '../i18n'
import { api, categories, rules, type Category, type Part, type Preset } from '../lib/api'
import { Link } from '../lib/router'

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
  return installed
}

export function Landing() {
  const { t, formatNumber, formatWatts } = useI18n()
  const installed = useAutoAssemble()
  const [catalog, setCatalog] = useState<Part[]>([])
  const [presets, setPresets] = useState<Preset[]>([])

  useEffect(() => {
    const controller = new AbortController()
    Promise.all([api.catalog(controller.signal), api.presets(controller.signal)])
      .then(([parts, ready]) => { setCatalog(parts); setPresets(ready) })
      .catch(() => { /* The page stays useful without the live catalog. */ })
    return () => controller.abort()
  }, [])

  const partName = (id?: string) => {
    const part = catalog.find(item => item.id === id)
    return part ? `${part.manufacturer} ${part.model}` : ''
  }
  const steps = [
    { title: t('landing.step1Title'), body: t('landing.step1Body') },
    { title: t('landing.step2Title'), body: t('landing.step2Body') },
    { title: t('landing.step3Title'), body: t('landing.step3Body') },
  ]

  return <>
    <section className="hero">
      <div className="container hero-grid">
        <div className="hero-copy">
          <h1>{t('landing.heroTitle')}</h1>
          <p className="lede">{t('landing.heroBody')}</p>
          <div className="actions">
            <Link className="button primary large" href="/builder">{t('landing.heroCta')}</Link>
            <Link className="button ghost large" href="/#presets">{t('landing.heroSecondary')}</Link>
          </div>
          {catalog.length > 0 && <p className="proof">
            {t('landing.proof', { parts: catalog.length, rules: rules.length })}
          </p>}
        </div>
        <div className="hero-stage">
          <CaseVisual installed={installed} label={t('landing.heroCaseLabel')} />
        </div>
      </div>
    </section>

    <section className="section" aria-labelledby="how-title">
      <div className="container">
        <h2 id="how-title" className="section-title">{t('landing.stepsTitle')}</h2>
        <ol className="steps">
          {steps.map((step, index) => <li key={step.title}>
            <span className="step-number" aria-hidden="true">{formatNumber(index + 1)}</span>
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
          {presets.map(preset => <article key={preset.id} className={'preset tier-' + preset.tier}>
            <div className="preset-meter" aria-hidden="true">{[1, 2, 3].map(level =>
              <i key={level} className={level <= preset.tier ? 'on' : undefined} />)}</div>
            <h3>{t(`presets.${preset.id}.name`)}</h3>
            <p className="preset-use">{t(`presets.${preset.id}.use`)}</p>
            <dl className="preset-parts">
              {(['cpu', 'graphics', 'memory'] as const).map(category => <div key={category}>
                <dt>{t(`categories.${category}.tag`)}</dt>
                <dd><bdi>{partName(preset.parts[category])}</bdi></dd>
              </div>)}
            </dl>
            {preset.review.power && <p className="preset-power">
              {t('landing.presetPower', { value: formatWatts(preset.review.power.estimatedWatts) })}
            </p>}
            <Link className="button ghost" href={'/builder?preset=' + encodeURIComponent(preset.id)}>{t('landing.presetUse')}</Link>
          </article>)}
        </div>
      </div>
    </section>

    <section className="section" id="checks" aria-labelledby="checks-title">
      <div className="container checks-layout">
        <div className="section-head">
          <h2 id="checks-title" className="section-title">{t('landing.checksTitle')}</h2>
          <p>{t('landing.checksBody')}</p>
        </div>
        <ul className="rule-list">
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

    <section className="section" id="mcp" aria-labelledby="mcp-title">
      <div className="container mcp-card">
        <svg viewBox="0 0 64 64" className="mcp-glyph" aria-hidden="true">
          <rect x="6" y="14" width="52" height="36" rx="6" />
          <path d="M16 28l6 4-6 4M26 38h12" />
        </svg>
        <div>
          <h2 id="mcp-title">{t('landing.mcpTitle')}</h2>
          <p>{t('landing.mcpBody')}</p>
        </div>
        <a className="button ghost" href="https://github.com/zero-agent-zero/shop-assist/blob/main/docs/mcp.md" target="_blank" rel="noreferrer">
          {t('landing.mcpCta')} <span className="visually-hidden">{t('common.opensNewTab')}</span>
        </a>
      </div>
    </section>

    <section className="section final-cta">
      <div className="container narrow">
        <h2>{t('landing.finalTitle')}</h2>
        <p>{t('landing.finalBody')}</p>
        <Link className="button primary large" href="/builder">{t('landing.heroCta')}</Link>
      </div>
    </section>
  </>
}
