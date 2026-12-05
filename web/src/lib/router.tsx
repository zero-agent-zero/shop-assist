import { useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from 'react'

const changeEvent = 'shop-assist:navigate'

function subscribe(callback: () => void) {
  window.addEventListener('popstate', callback)
  window.addEventListener(changeEvent, callback)
  return () => {
    window.removeEventListener('popstate', callback)
    window.removeEventListener(changeEvent, callback)
  }
}

const snapshot = () => location.pathname + location.search

/** Current path and query, updated on client-side navigation. */
export function useLocation() {
  const href = useSyncExternalStore(subscribe, snapshot)
  const url = new URL(href, location.origin)
  return { path: url.pathname, query: url.searchParams }
}

export function navigate(to: string, { replace = false } = {}) {
  if (to === snapshot()) return
  if (replace) history.replaceState(null, '', to)
  else history.pushState(null, '', to)
  window.dispatchEvent(new Event(changeEvent))
  if (!replace) window.scrollTo({ top: 0 })
}

type LinkProps = AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }

/** An anchor that navigates without a page load for same-origin app routes. */
export function Link({ href, onClick, ...props }: LinkProps) {
  function handle(event: MouseEvent<HTMLAnchorElement>) {
    onClick?.(event)
    const internal = href.startsWith('/') && !href.startsWith('//') && !href.startsWith('/docs')
    if (event.defaultPrevented || !internal || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || props.target) return
    event.preventDefault()
    if (href.includes('#') && href.split('#')[0] === location.pathname) {
      document.getElementById(href.split('#')[1])?.scrollIntoView({ behavior: 'smooth' })
      return
    }
    navigate(href)
  }
  return <a href={href} onClick={handle} {...props} />
}
