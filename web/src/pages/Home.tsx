import { useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { Icon, type IconName } from '../components/Icon'
import { useI18n } from '../i18n'
import { categories, type Category } from '../lib/api'
import { filledSlots, readDraft } from '../lib/draft'
import { Link } from '../lib/router'
import { useShortlists } from '../lib/shortlist'
import { KeptLists, KindGrid } from './appliances/Appliances'
import { SetDoor } from './appliances/SetParts'

// Announced, not clickable: they have no page yet.
const soon: { id: 'laptops' | 'phones'; icon: IconName }[] = [{ id: 'laptops', icon: 'laptop' }, { id: 'phones', icon: 'phone' }]
const shelf: IconName[] = ['fridge', 'washer', 'tv', 'microwave']
/** The finished PC on the assembly door. */
const wholePc = Object.fromEntries(categories.map(category => [category, 'home'])) as Record<Category, string>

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
        <span className="kind-icon" aria-hidden="true"><Icon name="cpu" /></span>
        <span className="resume-text"><strong>{t('home.resumeBuild')}</strong><span>{tp('home.resumeParts', parts)}</span></span>
        <span className="resume-go">{t('home.resumeOpen')}<Icon name="arrow" size="sm" /></span>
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
        <div className="home-hero-copy">
          <h1>{t('home.heroTitle')}</h1>
          <div>
            <p className="lede">{t('home.heroBody')}</p>
            <p className="trust-list">{t('home.badge')}</p>
          </div>
        </div>
        <ul className="vertical-doors">
          <li><Link className="vertical-card is-live" href="/pc">
            <span className="vertical-text">
              <h2>{t('home.verticals.pc.name')}</h2>
              <p>{t('home.verticals.pc.body')}</p>
              <span className="button accent">{t('home.openPc')}<Icon name="arrow" size="sm" /></span>
            </span>
            <span className="vertical-art" aria-hidden="true"><CaseVisual installed={wholePc} label="" /></span>
          </Link></li>
          <li><Link className="vertical-card is-live" href="/appliances">
            <span className="vertical-text">
              <h2>{t('home.verticals.appliances.name')}</h2>
              <p>{t('home.verticals.appliances.body')}</p>
              <span className="button accent">{t('home.openAppliances')}<Icon name="arrow" size="sm" /></span>
            </span>
            <span className="vertical-art vertical-shelf" aria-hidden="true">{shelf.map(icon => <span key={icon}><Icon name={icon} /></span>)}</span>
          </Link></li>
        </ul>
      </div>
    </section>

    <Resume />

    <section className="section" aria-labelledby="kinds-title">
      <div className="container">
        <div className="section-head">
          <h2 id="kinds-title" className="section-title">{t('home.kindsTitle')}</h2>
        </div>
        <SetDoor />
        <KindGrid />
        <div className="soon-line">
          <strong>{t('home.comingSoon')}</strong>
          <ul>{soon.map(vertical => <li key={vertical.id}><Icon name={vertical.icon} size="sm" />{t(`home.verticals.${vertical.id}.name`)}</li>)}</ul>
        </div>
      </div>
    </section>

    <section className="section" aria-labelledby="values-title">
      <div className="container">
        <div className="section-head">
          <h2 id="values-title" className="section-title">{t('home.valuesTitle')}</h2>
        </div>
        <ul className="points">
          {values.map(value => <li key={value.title}>
            <Icon name={value.icon} />
            <h3>{value.title}</h3>
            <p>{value.body}</p>
          </li>)}
        </ul>
      </div>
    </section>
  </>
}
