import { useEffect } from 'react'
import { Layout } from './components/Layout'
import { useI18n } from './i18n'
import { Link, useLocation } from './lib/router'
import { ApplianceCompare } from './pages/appliances/ApplianceCompare'
import { ApplianceKind } from './pages/appliances/ApplianceKind'
import { Appliances } from './pages/appliances/Appliances'
import { HomeSetInterview } from './pages/appliances/HomeSetInterview'
import { HomeSetPage } from './pages/appliances/HomeSetPage'
import { isKind } from './pages/appliances/kinds'
import { Builder } from './pages/Builder'
import { Home } from './pages/Home'
import { PcLanding } from './pages/PcLanding'
import { Profile } from './pages/Profile'
import { Shared } from './pages/Shared'
import { SignIn } from './pages/SignIn'

function NotFound() {
  const { t } = useI18n()
  return <section className="container page narrow">
    <div className="panel empty-state">
      <h1>{t('notFound.title')}</h1>
      <p>{t('notFound.body')}</p>
      <Link className="button primary" href="/">{t('notFound.cta')}</Link>
    </div>
  </section>
}

function Page() {
  const { path } = useLocation()
  if (path === '/') return <Home />
  if (path === '/pc') return <PcLanding />
  if (path === '/appliances') return <Appliances />
  if (path === '/appliances/compare') return <ApplianceCompare />
  if (path === '/appliances/set') return <HomeSetPage />
  if (path === '/appliances/set/interview') return <HomeSetInterview />
  const kind = path.startsWith('/appliances/') ? path.slice('/appliances/'.length) : null
  if (isKind(kind)) return <ApplianceKind kind={kind} />
  if (path === '/builder') return <Builder />
  if (path === '/profile') return <Profile />
  if (path === '/signin') return <SignIn />
  if (path.startsWith('/share/')) return <Shared token={decodeURIComponent(path.slice('/share/'.length))} />
  return <NotFound />
}

export function App() {
  const { path } = useLocation()
  useEffect(() => {
    // Move focus to the new page for keyboard and screen reader users.
    if (!location.hash) document.getElementById('content')?.focus({ preventScroll: true })
  }, [path])
  return <Layout><Page key={path} /></Layout>
}
