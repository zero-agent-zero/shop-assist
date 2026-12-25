import type { ReactNode } from 'react'
import { locales, useI18n } from '../i18n'
import { Link, useLocation } from '../lib/router'
import { themes, useTheme } from '../lib/theme'
import { Icon, type IconName } from './Icon'

/** A price tag with a check mark: the right thing, at the right price. */
export function BrandMark() {
  return <svg className="brand-mark" viewBox="0 0 32 32" aria-hidden="true">
    <rect width="32" height="32" rx="8" className="brand-bg" />
    <path d="M16 5.5l8 6.2v12.8a2 2 0 0 1-2 2H10a2 2 0 0 1-2-2V11.7z" className="brand-tag" />
    <circle cx="16" cy="11.3" r="1.7" className="brand-hole" />
    <path d="M12 19.2l2.9 2.9 5.3-5.8" className="brand-check" />
  </svg>
}

function LanguageSwitch() {
  const { t, locale, setLocale } = useI18n()
  return <div className="switch" role="group" aria-label={t('nav.language')}>
    {locales.map(option => <button key={option} type="button" lang={option} aria-label={t(`lang.${option}`)}
      aria-pressed={option === locale} onClick={() => setLocale(option)}>
      <span className="lang-long">{t(`lang.${option}`)}</span>
      <span className="lang-short" aria-hidden="true">{t(`lang.${option}Short`)}</span>
    </button>)}
  </div>
}

function ThemeSwitch() {
  const { t } = useI18n()
  const { theme, setTheme } = useTheme()
  return <div className="switch" role="group" aria-label={t('nav.theme')}>
    {themes.map(option => <button key={option} type="button" aria-label={t(`theme.${option}`)} title={t(`theme.${option}`)}
      aria-pressed={option === theme} onClick={() => setTheme(option)}>
      <Icon name={option === 'light' ? 'sun' : 'moon'} size="sm" />
    </button>)}
  </div>
}

export function Layout({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const { path } = useLocation()
  // The builder has its own bottom bar on phones, so there the builds link stays in the header.
  const building = path === '/builder'
  const onPc = path === '/pc' || building
  const onAppliances = path.startsWith('/appliances')
  const tabs: { href: string; icon: IconName; label: string; current: boolean }[] = [
    { href: '/', icon: 'home', label: t('nav.home'), current: path === '/' },
    { href: '/pc', icon: 'cpu', label: t('nav.pcShort'), current: onPc },
    { href: '/appliances', icon: 'appliance', label: t('nav.appliancesShort'), current: onAppliances },
    { href: '/profile', icon: 'folder', label: t('nav.builds'), current: path === '/profile' },
  ]
  return <>
    <a className="skip-link" href="#content">{t('nav.skip')}</a>
    <header className={'site-header' + (building ? ' is-building' : '')}>
      <div className="container header-inner">
        <Link className="brand" href="/" aria-label={t('brand.home')}>
          <BrandMark />
          <span className="brand-name">{t('brand.name')}</span>
        </Link>
        <nav className="header-nav" aria-label={t('nav.main')}>
          <Link href="/pc" aria-current={onPc ? 'page' : undefined}>{t('nav.pc')}</Link>
          <Link href="/appliances" aria-current={onAppliances ? 'page' : undefined}>{t('nav.appliances')}</Link>
        </nav>
        <Link className={'header-link' + (building ? '' : ' has-tab')} href="/profile" aria-current={path === '/profile' ? 'page' : undefined}><Icon name="folder" size="sm" /><span>{t('nav.builds')}</span></Link>
        <ThemeSwitch />
        <LanguageSwitch />
      </div>
    </header>
    <main id="content" tabIndex={-1}>{children}</main>
    <footer className="site-footer">
      <div className="container footer-inner">
        <div className="footer-brand">
          <BrandMark />
          <div>
            <strong>{t('brand.name')}</strong>
            <p>{t('footer.tagline')}</p>
          </div>
        </div>
        <nav className="footer-links" aria-label={t('nav.footer')}>
          <Link href="/pc">{t('footer.pc')}</Link>
          <Link href="/builder">{t('footer.builder')}</Link>
          <Link href="/appliances">{t('footer.appliances')}</Link>
          <Link href="/pc#checks">{t('footer.checks')}</Link>
        </nav>
        <p className="footer-note">{t('footer.disclaimer')}</p>
      </div>
    </footer>
    {!building && <nav className="tabbar" aria-label={t('nav.main')}>
      {tabs.map(tab => <Link key={tab.href} href={tab.href} aria-current={tab.current ? 'page' : undefined}><Icon name={tab.icon} />{tab.label}</Link>)}
    </nav>}
  </>
}
