import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import { applianceKinds } from '../../lib/api'
import { Link } from '../../lib/router'
import { compareHref, useShortlists } from '../../lib/shortlist'
import { useSyncedHomeSet } from '../../lib/homeSet'
import { kindName, kinds } from './kinds'
import { SetDoor } from './SetParts'

/** Links back to the comparisons a visitor left open. */
export function KeptLists() {
  const { t, tp } = useI18n()
  const lists = useShortlists()
  const open = applianceKinds.filter(kind => lists[kind]?.length)
  return open.map(kind => {
    const list = lists[kind]!
    return <Link key={kind} className="card resume-card" data-testid="resume-shortlist"
      href={list.length > 1 ? compareHref(kind, list.map(item => item.ref)) : `/appliances/${kind}`}>
      <span className="kind-icon" aria-hidden="true"><Icon name={kinds[kind].icon} /></span>
      <span className="resume-text"><strong>{t(kindName(kind))}</strong><span>{tp('appliances.kept', list.length)}</span></span>
      <span className="resume-go">{t(list.length > 1 ? 'appliances.compare' : 'appliances.goOn')}<Icon name="arrow" size="sm" /></span>
    </Link>
  })
}

/** Every kind of appliance, each a link to its models. */
export function KindGrid() {
  const { t } = useI18n()
  return <ul className="kind-grid">
    {applianceKinds.map(kind => <li key={kind}>
      <Link className="card kind-card" href={`/appliances/${kind}`} data-testid={`kind-${kind}`}>
        <span className="kind-icon" aria-hidden="true"><Icon name={kinds[kind].icon} size="lg" /></span>
        <span>
          <h3>{t(kindName(kind))}</h3>
          <p>{t(`appliances.kinds.${kind}.body`)}</p>
        </span>
      </Link>
    </li>)}
  </ul>
}

export function Appliances() {
  const { t } = useI18n()
  const lists = useShortlists()
  useSyncedHomeSet()
  return <section className="container page appliances-page">
    <header className="appliances-head">
      <h1>{t('appliances.title')}</h1>
      <p className="lede">{t('appliances.lede')}</p>
    </header>
    <SetDoor />
    {Object.keys(lists).length > 0 && <section className="resume" aria-label={t('home.resumeTitle')}><KeptLists /></section>}
    <h2 className="visually-hidden">{t('appliances.pickKind')}</h2>
    <KindGrid />
    <ul className="points">
      {(['size', 'price', 'space'] as const).map((step, index) => <li key={step}>
        <Icon name={(['appliance', 'wallet', 'ruler'] as const)[index]} />
        <h3>{t(`appliances.how.${step}.title`)}</h3>
        <p>{t(`appliances.how.${step}.body`)}</p>
      </li>)}
    </ul>
  </section>
}
