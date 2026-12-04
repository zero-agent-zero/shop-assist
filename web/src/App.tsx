import { Builder } from './pages/Builder'
import { Landing } from './pages/Landing'
import { Profile } from './pages/Profile'
import { SignIn } from './pages/SignIn'

const routes = [
  { href: '/', text: 'خانه' },
  { href: '/builder', text: 'اسمبل' },
  { href: '/profile', text: 'بیلدهای من' },
]

export function App() {
  const path = location.pathname
  return (
    <>
      <a className="skip" href="#content">رفتن به محتوا</a>
      <header className="site-header">
        <div className="container header-inner">
          <a className="brand" href="/" aria-label="شاپ اسیست">
            <span className="brand-mark" aria-hidden="true"><i /><i /><i /></span>
            <span>شاپ<span className="brand-accent">‌اسیست</span></span>
          </a>
          <nav aria-label="ناوبری اصلی">
            {routes.map(route => (
              <a key={route.href} href={route.href} aria-current={path === route.href ? 'page' : undefined}>
                {route.text}
              </a>
            ))}
          </nav>
        </div>
      </header>
      <main id="content" className="container">
        {path === '/builder' ? <Builder /> : path === '/profile' ? <Profile /> : path === '/signin' ? <SignIn /> : <Landing />}
      </main>
      <footer className="site-footer">
        <div className="container footer-inner">
          <span>شاپ اسیست</span>
          <a href="/builder">ابزار اسمبل کامپیوتر</a>
        </div>
      </footer>
    </>
  )
}
