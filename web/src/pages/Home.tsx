import { useState } from 'react'
import { Icon, type IconName } from '../components/Icon'
import { useI18n } from '../i18n'
import { filledSlots, readDraft } from '../lib/draft'
import { Link } from '../lib/router'
import { useShortlists } from '../lib/shortlist'
import { KeptLists } from './appliances/Appliances'

type Vertical = { id: 'pc' | 'laptops' | 'phones' | 'appliances'; icon: IconName; href?: string }

// Verticals without a page yet are announced, not clickable.
const verticals: Vertical[] = [
  { id: 'pc', icon: 'cpu', href: '/pc' },
  { id: 'appliances', icon: 'appliance', href: '/appliances' },
  { id: 'laptops', icon: 'laptop' },
  { id: 'phones', icon: 'phone' },
]

/** What the visitor was doing on this device: an unfinished build and the open comparisons. */
function Resume() {
  const { t, tp } = useI18n()
  const [parts] = useState(() => {
    const draft = readDraft()
    return draft ? filledSlots(draft).length : 0
  })
  const lists = useShortlists()
  if (parts === 0 && Object.keys(lists).length === 0) return null
  return <section className="container resume-section" aria-labelledby="resume-title" data-testid="resume">
    <h2 id="resume-title">{t('home.resumeTitle')}</h2>
    <div className="resume">
      {parts > 0 && <Link className="card resume-card" href="/builder" data-testid="resume-build">
        <span className="step-icon" aria-hidden="true"><Icon name="cpu" /></span>
        <span className="resume-text"><strong>{t('home.resumeBuild')}</strong><span>{tp('home.resumeParts', parts)}</span></span>
        <span className="vertical-cta">{t('home.resumeOpen')}<Icon name="arrow" size="sm" /></span>
      </Link>}
      <KeptLists />
    </div>
  </section>
}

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
          <Link className="button primary large" href="/#verticals">{t('home.heroCta')}</Link>
          <Link className="button secondary large" href="/pc">{t('home.heroSecondary')}</Link>
        </div>
      </div>
    </section>

    <Resume />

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

    <section className="section final-cta">
      <div className="container">
        <div className="final-card">
          <h2>{t('home.finalTitle')}</h2>
          <p>{t('home.finalBody')}</p>
          <Link className="button primary large" href="/#verticals">{t('home.heroCta')}</Link>
        </div>
      </div>
    </section>
  </>
}
