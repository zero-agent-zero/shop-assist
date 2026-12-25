import { useCallback, useSyncExternalStore } from 'react'

export type Theme = 'light' | 'dark'
export const themes: Theme[] = ['light', 'dark']
const storageKey = 'shop-assist:theme'
const themeColor: Record<Theme, string> = { light: '#ffffff', dark: '#131a35' }
const listeners = new Set<() => void>()

function readTheme(): Theme {
  return document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light'
}

/** Applies the theme to <html> and the browser chrome; index.html does the same before first paint. */
function applyTheme(theme: Theme) {
  document.documentElement.dataset.theme = theme
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', themeColor[theme])
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

export function useTheme() {
  const theme = useSyncExternalStore(subscribe, readTheme, () => 'light' as Theme)
  const setTheme = useCallback((next: Theme) => {
    applyTheme(next)
    try {
      localStorage.setItem(storageKey, next)
    } catch {
      // Storage may be blocked; the choice then lasts for this page only.
    }
    listeners.forEach(listener => listener())
  }, [])
  return { theme, setTheme }
}
