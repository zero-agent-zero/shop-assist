import { useSyncExternalStore } from 'react'
import { applianceKinds, type ApplianceKind } from './api'

/** An appliance kept for comparing. Only what names it is stored: prices are read live. */
export type Kept = { ref: string; title: string; image?: string }
type Shortlists = Partial<Record<ApplianceKind, Kept[]>>

/** Mirrors the server's maxCompared. */
export const maxKept = 4
const storageKey = 'shop-assist:appliances'
const listeners = new Set<() => void>()
const none: Kept[] = []

function read(): Shortlists {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(storageKey) ?? '{}')
    if (typeof value !== 'object' || value === null) return {}
    const out: Shortlists = {}
    for (const kind of applianceKinds) {
      const list: unknown = (value as Record<string, unknown>)[kind]
      if (!Array.isArray(list)) continue
      const kept = list.filter((item): item is Kept => typeof item?.ref === 'string' && typeof item?.title === 'string').slice(0, maxKept)
      if (kept.length) out[kind] = kept
    }
    return out
  } catch {
    return {}
  }
}

let current = read()

function subscribe(listener: () => void) {
  // Another tab changed it.
  const reload = (event: StorageEvent) => { if (event.key === storageKey) { current = read(); listener() } }
  listeners.add(listener)
  window.addEventListener('storage', reload)
  return () => { listeners.delete(listener); window.removeEventListener('storage', reload) }
}

export function keep(kind: ApplianceKind, list: Kept[]) {
  current = { ...current, [kind]: list.slice(0, maxKept) }
  if (!list.length) delete current[kind]
  try {
    localStorage.setItem(storageKey, JSON.stringify(current))
  } catch {
    // Storage may be blocked; the list then lasts for this page only.
  }
  listeners.forEach(listener => listener())
}

export function useShortlists(): Shortlists {
  return useSyncExternalStore(subscribe, () => current, () => current)
}

export function useShortlist(kind: ApplianceKind): Kept[] {
  return useShortlists()[kind] ?? none
}

export function compareHref(kind: ApplianceKind, refs: string[]) {
  return `/appliances/compare?${new URLSearchParams([['kind', kind], ...refs.map(ref => ['ref', ref])])}`
}
