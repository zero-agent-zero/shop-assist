import type { ReactNode } from 'react'
import { locales, useI18n } from '../i18n'
import { Link, useLocation } from '../lib/router'
import { themes, useTheme } from '../lib/theme'
import { Icon } from './Icon'

/** A shopping bag with a check mark: the right thing, bought with confidence. */
export function BrandMark() {
  return <svg className="brand-mark" viewBox="0 0 32 32" aria-hidden="true">
    <rect width="32" height="32" rx="9" className="brand-bg" />
    <path d="M12.5 12V10.5a3.5 3.5 0 0 1 7 0V12" className="brand-board" />
    <path d="M9 12h14l-1 11.2a1 1 0 0 1-1 .8H11a1 1 0 0 1-1-.8z" className="brand-chip" />
    <path d="M13.2 17.6l2 2 3.6-4" className="brand-check" />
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

function ThemeSwitch() {
  const { t } = useI18n()
  const { theme, setTheme } = useTheme()
  return <div className="lang-switch theme-switch" role="group" aria-label={t('nav.theme')}>
    {themes.map(option => <button key={option} type="button" aria-label={t(`theme.${option}`)} title={t(`theme.${option}`)}
      aria-pressed={option === theme} onClick={() => setTheme(option)}>
      <Icon name={option === 'light' ? 'sun' : 'moon'} size="sm" />
    </button>)}
  </div>
}

export function Layout({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const { path } = useLocation()
  return <>
    <a className="skip-link" href="#content">{t('nav.skip')}</a>
    <header className="site-header">
      <div className="container header-inner">
        <Link className="brand" href="/" aria-label={t('brand.home')}>
          <BrandMark />
          <span className="brand-name">{t('brand.name')}</span>
        </Link>
        <nav className="header-nav" aria-label={t('nav.main')}>
          <Link href="/pc" aria-current={path === '/pc' || path === '/builder' ? 'page' : undefined}>{t('nav.pc')}</Link>
          <Link href="/appliances" aria-current={path.startsWith('/appliances') ? 'page' : undefined}>{t('nav.appliances')}</Link>
        </nav>
        <Link className="header-link" href="/profile"><Icon name="folder" size="sm" /><span>{t('nav.builds')}</span></Link>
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
  </>
}
