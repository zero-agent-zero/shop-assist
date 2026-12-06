import { categories, type Category, type Part, type Preset, type PriceSource, type Selection, type SignedQuote, type Specs } from './api'

/** One part slot as the builder edits it. Prices stay strings while typing. */
export type DraftPart = {
  source: string // a catalog part ID, or "custom"
  name: string
  specs: Specs
  price: string
  priceEdited?: boolean
  priceUpdatedAt?: string
  priceSource?: PriceSource // missing means manual
  digikala?: SignedQuote
}
export type Draft = {
  name: string
  budget: string
  parts: Partial<Record<Category, DraftPart>>
}

export const emptyDraft: Draft = { name: '', budget: '', parts: {} }
export const maxTomans = 1_000_000_000_000
const storageKey = 'shop-assist:draft:v3'
const legacyStorageKey = 'shop-assist:draft:v2' // drafts from before price sources; they load as manual

export function readDraft(): Draft | null {
  try {
    const saved = localStorage.getItem(storageKey) ?? localStorage.getItem(legacyStorageKey)
    if (!saved) return null
    const draft = JSON.parse(saved) as Draft
    return draft && typeof draft === 'object' && draft.parts ? { ...emptyDraft, ...draft } : null
  } catch {
    return null
  }
}

export function rememberDraft(draft: Draft | null) {
  try {
    if (draft && Object.keys(draft.parts).length + draft.name.length + draft.budget.length > 0) {
      localStorage.setItem(storageKey, JSON.stringify(draft))
    } else {
      localStorage.removeItem(storageKey)
    }
    localStorage.removeItem(legacyStorageKey)
  } catch {
    // The draft remains editable in memory.
  }
}

/** Converts Persian and Arabic digits to Latin digits. */
export function latinDigits(value: string) {
  return value.replace(/[۰-۹٠-٩]/g, digit => {
    const point = digit.charCodeAt(0)
    return String(point - (point >= 0x06f0 ? 0x06f0 : 0x0660))
  })
}

/** Strips grouping separators and spaces from typed amounts. */
export function cleanAmount(value: string) {
  return latinDigits(value).replace(/[٬,،\s_]/g, '')
}

/** null for empty input, NaN for invalid input, otherwise a whole number. */
export function amountValue(value: string): number | null {
  if (value === '') return null
  return /^[0-9]+$/.test(value) && Number(value) <= maxTomans ? Number(value) : NaN
}

export function isCustomIncomplete(part?: DraftPart) {
  return part?.source === 'custom' && !part.name.trim()
}

export function toSelections(draft: Draft): Selection[] {
  return categories.flatMap((category): Selection[] => {
    const part = draft.parts[category]
    if (!part || isCustomIncomplete(part)) return []
    const price = amountValue(part.price)
    const source = part.source === 'custom'
      ? { customName: part.name.trim(), specs: part.specs }
      : { catalogId: part.source, specs: {} }
    if (part.priceSource === 'digikala' && part.digikala) {
      // The server owns a Digikala price: send the signed token, never an amount.
      return [{ category, ...source, priceSource: 'digikala' as const, digikalaToken: part.digikala.token, priceTomans: null }]
    }
    return [{ category, ...source, priceTomans: price === null || Number.isNaN(price) ? null : price, priceEdited: part.priceEdited }]
  })
}

export function fromSelections(name: string, budget: number | null, selections: Selection[]): Draft {
  const parts: Draft['parts'] = {}
  for (const selection of selections) {
    const signed = selection.priceSource === 'digikala' && selection.digikala && selection.digikalaToken
      ? { quote: selection.digikala, token: selection.digikalaToken }
      : undefined
    parts[selection.category] = {
      source: selection.catalogId ?? 'custom',
      name: selection.customName ?? '',
      specs: selection.catalogId ? {} : selection.specs ?? {},
      price: signed || selection.priceTomans === null || selection.priceTomans === undefined ? '' : String(selection.priceTomans),
      // A Digikala part shows its own fetched and checked times, never the manual "price saved" note.
      priceUpdatedAt: signed ? undefined : selection.priceUpdatedAt,
      ...(signed ? { priceSource: 'digikala' as const, digikala: signed } : {}),
    }
  }
  return { name, budget: budget === null || budget === undefined ? '' : String(budget), parts }
}

/** Uses a Digikala product as the part's price. The price field stays empty: the server reads it from the token. */
export function withDigikalaPrice(part: DraftPart, signed: SignedQuote): DraftPart {
  return { ...part, priceSource: 'digikala', digikala: signed, price: '', priceEdited: undefined, priceUpdatedAt: undefined }
}

/** Switches to a typed price, starting from the last Digikala price if there was one. */
export function withManualPrice(part: DraftPart): DraftPart {
  const last = part.digikala?.quote.priceTomans
  const { digikala: _digikala, ...rest } = part
  return {
    ...rest,
    priceSource: 'manual',
    price: last === null || last === undefined ? part.priceSource === 'digikala' ? '' : part.price : String(last),
    priceEdited: true,
    priceUpdatedAt: undefined,
  }
}

export function fromPreset(preset: Preset, current: Draft): Draft {
  const parts: Draft['parts'] = {}
  for (const category of categories) {
    const id = preset.parts[category]
    if (id) parts[category] = { source: id, name: '', specs: {}, price: '' }
  }
  return { ...current, parts }
}

/** The parts and specs the case visual and summaries display. */
export function resolvedParts(draft: Draft, catalog: Part[]) {
  const byId = new Map(catalog.map(part => [part.id, part]))
  return categories.flatMap(category => {
    const part = draft.parts[category]
    if (!part || isCustomIncomplete(part)) return []
    const catalogPart = byId.get(part.source)
    return [{
      category,
      label: catalogPart ? `${catalogPart.manufacturer} ${catalogPart.model}` : part.name.trim(),
      specs: catalogPart?.specs ?? part.specs,
      catalogPart,
      price: part.priceSource === 'digikala' && part.digikala ? part.digikala.quote.priceTomans : amountValue(part.price),
    }]
  })
}
