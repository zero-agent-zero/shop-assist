import type { ReactNode } from 'react'
import { locales, useI18n } from '../i18n'
import { Link, useLocation } from '../lib/router'

export function BrandMark() {
  return <svg className="brand-mark" viewBox="0 0 32 32" aria-hidden="true">
    <rect x="5" y="3" width="22" height="26" rx="4" className="brand-case" />
    <circle cx="16" cy="12" r="4.5" className="brand-fan" />
    <path d="M10 21h12M10 24.5h8" className="brand-lines" />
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
    { href: '/builder', label: t('nav.builder') },
    { href: '/profile', label: t('nav.builds') },
  ]
  return <>
    <a className="skip-link" href="#content">{t('nav.skip')}</a>
    <header className="site-header">
      <div className="container header-inner">
        <Link className="brand" href="/" aria-label={t('brand.home')}>
          <BrandMark />
          <span>{t('brand.name')}</span>
        </Link>
        <nav aria-label={t('nav.main')} className="main-nav">
          {routes.map(route => <Link key={route.href} href={route.href}
            aria-current={path === route.href ? 'page' : undefined}>{route.label}</Link>)}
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
        <nav className="footer-links" aria-label={t('brand.name')}>
          <Link href="/builder">{t('footer.builder')}</Link>
          <Link href="/#checks">{t('footer.checks')}</Link>
          <Link href="/#mcp">{t('footer.mcp')}</Link>
        </nav>
        <p className="footer-note">{t('footer.disclaimer')}</p>
      </div>
    </footer>
  </>
}
