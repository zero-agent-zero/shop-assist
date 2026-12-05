import type { ReactNode } from 'react'
import { locales, useI18n } from '../i18n'
import { Link, useLocation } from '../lib/router'
import { Icon } from './Icon'

/** A motherboard with a check mark: parts that fit together. */
export function BrandMark() {
  return <svg className="brand-mark" viewBox="0 0 32 32" aria-hidden="true">
    <rect width="32" height="32" rx="9" className="brand-bg" />
    <path d="M9 8.5h14a.5.5 0 0 1 .5.5v14a.5.5 0 0 1-.5.5H9a.5.5 0 0 1-.5-.5V9a.5.5 0 0 1 .5-.5z" className="brand-board" />
    <rect x="12" y="12" width="8" height="8" rx="1.5" className="brand-chip" />
    <path d="M13.8 16.1l1.6 1.6 2.9-3.2" className="brand-check" />
  </svg>
}

function LanguageSwitch() {
  const { t, locale, setLocale } = useI18n()
  return <div className="lang-switch" role="group" aria-label={t('nav.language')}>
    {locales.map(option => <button key={option} type="button" lang={option} aria-label={t(`lang.${option}`)}
      aria-pressed={option === locale} onClick={() => setLocale(option)}>
      <span className="lang-long">{t(`lang.${option}`)}</span>
      <span className="lang-short" aria-hidden="true">{t(`lang.${option}Short`)}</span>
    </button>)}
  </div>
}

export function Layout({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const { path } = useLocation()
  const routes = [
    { href: '/builder', icon: 'wrench' as const, label: t('nav.builder'), short: t('nav.builderShort') },
    { href: '/profile', icon: 'folder' as const, label: t('nav.builds'), short: t('nav.buildsShort') },
  ]
  return <>
    <a className="skip-link" href="#content">{t('nav.skip')}</a>
    <header className="site-header">
      <div className="container header-inner">
        <Link className="brand" href="/" aria-label={t('brand.home')}>
          <BrandMark />
          <span className="brand-name">{t('brand.name')}</span>
        </Link>
        <nav aria-label={t('nav.main')} className="main-nav">
          {routes.map(route => <Link key={route.href} href={route.href} aria-label={route.label}
            aria-current={path === route.href ? 'page' : undefined}>
            <Icon name={route.icon} size="sm" />
            <span className="nav-label-long">{route.label}</span>
            <span className="nav-label-short" aria-hidden="true">{route.short}</span>
          </Link>)}
        </nav>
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
          <Link href="/builder">{t('footer.builder')}</Link>
          <Link href="/#presets">{t('footer.presets')}</Link>
          <Link href="/#checks">{t('footer.checks')}</Link>
          <Link href="/#mcp">{t('footer.mcp')}</Link>
        </nav>
        <p className="footer-note">{t('footer.disclaimer')}</p>
      </div>
    </footer>
  </>
}
