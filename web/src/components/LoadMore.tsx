import { useEffect, useRef, useState } from 'react'
import { useI18n } from '../i18n'

/** Shows a long list in pieces: the first `size` items, then `size` more each time the end is reached. */
export function useLazyList<T>(items: T[], size: number, resetKey = '') {
  const [state, setState] = useState({ key: resetKey, count: size })
  const count = state.key === resetKey ? state.count : size
  return {
    visible: items.slice(0, count),
    hasMore: count < items.length,
    showMore: () => setState({ key: resetKey, count: count + size }),
  }
}

/**
 * The nearest box around the element that scrolls on its own, or null for the page. A box that could scroll but
 * does not (as overflow-x: hidden makes overflow-y auto) is passed over: as the root it would always hold the end.
 */
function scrollingParent(element: HTMLElement): HTMLElement | null {
  for (let parent = element.parentElement; parent && parent !== document.body; parent = parent.parentElement) {
    const overflow = getComputedStyle(parent).overflowY
    if ((overflow === 'auto' || overflow === 'scroll') && parent.scrollHeight > parent.clientHeight) return parent
  }
  return null
}

/**
 * The end of a lazily loaded list. It asks for more when scrolled near, and is a button too, for keyboards and
 * for trying again after an error (which stops the automatic loading).
 */
export function LoadMore({ shown, total, busy = false, error, onMore }: {
  shown: number
  /** Leave out when the full count is not known. */
  total?: number
  busy?: boolean
  error?: string
  onMore: () => void
}) {
  const { t } = useI18n()
  const end = useRef<HTMLDivElement>(null)
  const more = useRef(onMore)
  more.current = onMore

  // Observing again after every piece keeps loading while the end stays in view.
  useEffect(() => {
    const element = end.current
    if (!element || busy || error || !('IntersectionObserver' in window)) return
    // Inside a scrolling box, such as the shop search's results, the margin only counts when the box is the root,
    // so the next piece is asked for before its end is reached there too.
    const observer = new IntersectionObserver(([entry]) => { if (entry.isIntersecting) more.current() },
      { root: scrollingParent(element), rootMargin: '240px' })
    observer.observe(element)
    return () => observer.disconnect()
  }, [shown, busy, error])

  return <div className="load-more" ref={end} data-testid="load-more">
    {error && <p className="field-error" role="alert">{error}</p>}
    {busy
      ? <p className="loading" role="status"><span className="spinner" aria-hidden="true" />{t('common.loadingMore')}</p>
      : <button type="button" className="button secondary" onClick={onMore}>{error ? t('common.retry') : t('common.showMore')}</button>}
    {total !== undefined && <span className="field-hint">{t('common.shownOf', { shown, total })}</span>}
  </div>
}
