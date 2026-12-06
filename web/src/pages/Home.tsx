import { Icon, type IconName } from '../components/Icon'
import { useI18n } from '../i18n'
import { Link } from '../lib/router'

type Vertical = { id: 'pc' | 'laptops' | 'phones' | 'appliances'; icon: IconName; href?: string }

// PC assembly is the first live vertical; the rest are announced, not clickable.
const verticals: Vertical[] = [
  { id: 'pc', icon: 'cpu', href: '/pc' },
  { id: 'laptops', icon: 'laptop' },
  { id: 'phones', icon: 'phone' },
  { id: 'appliances', icon: 'appliance' },
]

export function Home() {
  const { t } = useI18n()

  const values: { icon: IconName; title: string; body: string }[] = [
    { icon: 'shield', title: t('home.value1Title'), body: t('home.value1Body') },
    { icon: 'wallet', title: t('home.value2Title'), body: t('home.value2Body') },
    { icon: 'user', title: t('home.value3Title'), body: t('home.value3Body') },
  ]

  return <>
    <section className="hero home-hero">
      <div className="container home-hero-inner">
        <p className="hero-badge"><Icon name="sparkle" size="sm" />{t('home.badge')}</p>
        <h1>{t('home.heroTitle')}</h1>
        <p className="lede">{t('home.heroBody')}</p>
        <div className="actions">
          <Link className="button primary large" href="/pc">{t('home.heroCta')}<Icon name="arrow" /></Link>
          <Link className="button secondary large" href="/#verticals">{t('home.heroSecondary')}</Link>
        </div>
      </div>
    </section>

    <section className="section" id="verticals" aria-labelledby="verticals-title">
      <div className="container">
        <div className="section-head">
          <h2 id="verticals-title" className="section-title">{t('home.verticalsTitle')}</h2>
          <p>{t('home.verticalsBody')}</p>
        </div>
        <ul className="vertical-grid">
          {verticals.map(vertical => {
            const body = <>
              <span className="vertical-icon" aria-hidden="true"><Icon name={vertical.icon} size="lg" /></span>
              <span className={'vertical-status' + (vertical.href ? ' is-live' : '')}>
                <Icon name={vertical.href ? 'check' : 'clock'} size="sm" />
                {t(vertical.href ? 'home.live' : 'home.comingSoon')}
              </span>
              <h3>{t(`home.verticals.${vertical.id}.name`)}</h3>
              <p>{t(`home.verticals.${vertical.id}.body`)}</p>
              {vertical.href && <span className="vertical-cta">{t('home.verticalOpen')}<Icon name="arrow" size="sm" /></span>}
            </>
            return <li key={vertical.id}>
              {vertical.href
                ? <Link className="card vertical-card is-live" href={vertical.href}>{body}</Link>
                : <div className="card vertical-card is-soon" aria-disabled="true">{body}</div>}
            </li>
          })}
        </ul>
      </div>
    </section>

    <section className="section section-band" aria-labelledby="values-title">
      <div className="container">
        <div className="section-head">
          <h2 id="values-title" className="section-title">{t('home.valuesTitle')}</h2>
        </div>
        <ul className="steps">
          {values.map(value => <li key={value.title} className="card">
            <span className="step-icon" aria-hidden="true"><Icon name={value.icon} /></span>
            <h3>{value.title}</h3>
            <p>{value.body}</p>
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
          <h2>{t('home.finalTitle')}</h2>
          <p>{t('home.finalBody')}</p>
          <Link className="button primary large" href="/pc">{t('home.heroCta')}<Icon name="arrow" /></Link>
        </div>
      </div>
    </section>
  </>
}
