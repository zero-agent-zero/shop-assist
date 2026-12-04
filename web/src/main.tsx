import { createRoot } from 'react-dom/client'

const headings: Record<string, string> = {
  '/': 'شاپ اسیست',
  '/builder': 'اسمبل کامپیوتر',
  '/profile': 'بیلدهای من',
  '/signin': 'ورود با شمارهٔ موبایل',
}

createRoot(document.getElementById('root')!).render(<>
  <nav aria-label="ناوبری اصلی">
    <a href="/">خانه</a>{' '}
    <a href="/builder">اسمبل</a>{' '}
    <a href="/profile">پروفایل</a>
  </nav>
  <main><h1>{headings[location.pathname]}</h1></main>
</>)
