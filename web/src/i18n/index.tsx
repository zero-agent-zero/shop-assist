import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import en from './locales/en.json'
import fa from './locales/fa.json'

export type Locale = 'fa' | 'en'
type Messages = typeof en

// Dotted paths to every string in the English catalogue. The Persian catalogue
// must have the same shape, which the assignment below enforces at compile time.
type Leaves<T, Prefix extends string = ''> = {
  [K in keyof T & string]: T[K] extends string ? `${Prefix}${K}` : Leaves<T[K], `${Prefix}${K}.`>
}[keyof T & string]
type PluralBase<K> = K extends `${infer Base}_one` ? Base : never
export type MessageKey = Leaves<Messages>
export type PluralKey = PluralBase<MessageKey>
export type Params = Record<string, string | number>

const catalogues: Record<Locale, Messages> = { en, fa: fa satisfies Messages }
export const locales: Locale[] = ['fa', 'en']
const storageKey = 'shop-assist:locale'
const intlLocale: Record<Locale, string> = { fa: 'fa-IR', en: 'en-US' }

function lookup(messages: Messages, key: string): string {
  const value = key.split('.').reduce<unknown>((node, part) => (node as Record<string, unknown> | undefined)?.[part], messages)
  return typeof value === 'string' ? value : key
}

function initialLocale(): Locale {
  try {
    const saved = localStorage.getItem(storageKey)
    if (saved === 'fa' || saved === 'en') return saved
  } catch {
    // Storage may be blocked; fall back to the default.
  }
  return 'fa'
}

function makeFormatters(locale: Locale) {
  const tag = intlLocale[locale]
  const number = new Intl.NumberFormat(tag)
  const date = new Intl.DateTimeFormat(tag, { dateStyle: 'medium', timeStyle: 'short' })
  const plural = new Intl.PluralRules(tag)
  return { number, date, plural }
}

type I18n = {
  locale: Locale
  dir: 'rtl' | 'ltr'
  setLocale: (locale: Locale) => void
  t: (key: MessageKey, params?: Params) => string
  tp: (key: PluralKey, count: number, params?: Params) => string
  formatNumber: (value: number) => string
  formatToman: (value: number) => string
  formatWatts: (value: number) => string
  formatDate: (value: string | Date) => string
  /** A shop's display name from its registry code; an unknown code shows as itself. */
  shopName: (code: string) => string
}

const I18nContext = createContext<I18n | null>(null)

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(initialLocale)
  const value = useMemo<I18n>(() => {
    const messages = catalogues[locale]
    const formats = makeFormatters(locale)
    const interpolate = (text: string, params?: Params) =>
      params ? text.replace(/\{\{(\w+)\}\}/g, (match, name: string) => {
        const param = params[name]
        if (param === undefined) return match
        return typeof param === 'number' ? formats.number.format(param) : param
      }) : text
    const t = (key: MessageKey, params?: Params) => interpolate(lookup(messages, key), params)
    return {
      locale,
      dir: locale === 'fa' ? 'rtl' : 'ltr',
      setLocale: setLocaleState,
      t,
      tp: (key, count, params) => {
        const form = formats.plural.select(count) === 'one' ? 'one' : 'other'
        return interpolate(lookup(messages, `${key}_${form}`), { count, ...params })
      },
      formatNumber: value => formats.number.format(value),
      formatToman: value => t('common.toman', { amount: value }),
      formatWatts: value => t('common.watts', { value }),
      formatDate: value => formats.date.format(typeof value === 'string' ? new Date(value) : value),
      shopName: code => {
        const name = lookup(messages, 'shops.' + code)
        return name === 'shops.' + code ? code : name
      },
    }
  }, [locale])

  useEffect(() => {
    const root = document.documentElement
    root.lang = locale
    root.dir = value.dir
    document.title = value.t('meta.title')
    document.querySelector('meta[name="description"]')?.setAttribute('content', value.t('meta.description'))
    try {
      localStorage.setItem(storageKey, locale)
    } catch {
      // The choice still applies for this visit.
    }
  }, [locale, value])

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18n {
  const context = useContext(I18nContext)
  if (!context) throw new Error('useI18n must be used inside I18nProvider')
  return context
}

/** Returns a callback that toggles between Persian and English. */
export function useLocaleSwitch() {
  const { locale, setLocale } = useI18n()
  return useCallback(() => setLocale(locale === 'fa' ? 'en' : 'fa'), [locale, setLocale])
}
