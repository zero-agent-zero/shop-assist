import { categories, type Alternative, type Category, type FieldSources, type Part, type PriceSource, type Selection, type SignedQuote, type SpecField, type SpecRead, type Specs, type SuggestResult } from './api'

/** One part slot as the builder edits it. Prices stay strings while typing. */
export type SpecNote = 'failed' | 'limited' | 'mismatch' | 'manual'

export type DraftPart = {
  source: string // a catalog part ID, or "custom"
  name: string
  specs: Specs
  aiFields?: SpecField[] // specs the AI read and the user has not changed
  fieldSources?: FieldSources
  sourceUrl?: string
  storedPartId?: string
  specNote?: SpecNote // draft-only, never sent
  price: string
  priceEdited?: boolean
  priceUpdatedAt?: string
  priceSource?: PriceSource // missing means manual
  digikala?: SignedQuote
  quantity?: number // memory only, 1–4; missing means 1
}

/** Where a part sits in the draft: a category, or drives 2–4 of storage. */
export type Slot = Category | 'storage#1' | 'storage#2' | 'storage#3'
/** Drive slots in order; the first is the main drive. */
export const driveSlots: readonly Slot[] = ['storage', 'storage#1', 'storage#2', 'storage#3']
export const maxMemoryCount = 4
/** Every slot in display order: the categories, with storage expanded into its drives. */
export const slotOrder: readonly Slot[] = categories.flatMap((category): Slot[] => category === 'storage' ? [...driveSlots] : [category])

/** A slot as a safe piece of an element ID: storage#1 → storage-1. */
export function slotId(slot: Slot) {
  return slot.replace('#', '-')
}

export function categoryOf(slot: Slot): Category {
  return slot.startsWith('storage') ? 'storage' : slot as Category
}

export type Draft = {
  name: string
  budget: string
  parts: Partial<Record<Slot, DraftPart>>
}

/** Filled slots in display order, drives in order. */
export function filledSlots(draft: Draft): Slot[] {
  return slotOrder.filter(slot => draft.parts[slot])
}

/** The first empty drive slot, or null when the build already holds every drive. */
export function nextDriveSlot(draft: Draft): Slot | null {
  return driveSlots.find(slot => !draft.parts[slot]) ?? null
}

/** Removes a slot; removing a drive moves the later drives up one place, so drive 2 becomes drive 1. */
export function withoutSlot(draft: Draft, slot: Slot): Draft {
  const parts = { ...draft.parts }
  delete parts[slot]
  if (categoryOf(slot) === 'storage') {
    const drives = driveSlots.map(item => parts[item]).filter((part): part is DraftPart => Boolean(part))
    driveSlots.forEach((item, index) => {
      if (drives[index]) parts[item] = drives[index]
      else delete parts[item]
    })
  }
  return { ...draft, parts }
}

/** How many units a part counts: its quantity, at least 1. */
export function unitsOf(part?: DraftPart) {
  return part?.quantity && part.quantity > 1 ? part.quantity : 1
}

export const emptyDraft: Draft = { name: '', budget: '', parts: {} }
export const maxTomans = 1_000_000_000_000
const storageKey = 'shop-assist:draft:v4'
// Older drafts keep parts by category, so they load as one drive and RAM count 1.
// v3: before several drives; v2: before price sources (loads as manual).
const legacyStorageKeys = ['shop-assist:draft:v3', 'shop-assist:draft:v2']

export function readDraft(): Draft | null {
  try {
    const saved = [storageKey, ...legacyStorageKeys].map(key => localStorage.getItem(key)).find(value => value !== null)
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
    legacyStorageKeys.forEach(key => localStorage.removeItem(key))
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
  return slotOrder.flatMap((slot): Selection[] => {
    const part = draft.parts[slot]
    if (!part || isCustomIncomplete(part)) return []
    const category = categoryOf(slot)
    const quantity = category === 'memory' && unitsOf(part) > 1 ? { quantity: unitsOf(part) } : {}
    const price = amountValue(part.price)
    const source = part.source === 'custom'
      ? { customName: part.name.trim(), specs: part.specs, fieldSources: part.fieldSources, sourceUrl: part.sourceUrl,
          ...(part.aiFields?.length ? { aiFields: part.aiFields } : {}) }
      : { catalogId: part.source, specs: {} }
    if (part.priceSource === 'digikala' && part.digikala) {
      // The server owns a Digikala price: send the signed token, never an amount.
      return [{ category, ...source, ...quantity, priceSource: 'digikala' as const, digikalaToken: part.digikala.token, priceTomans: null }]
    }
    return [{ category, ...source, ...quantity, priceTomans: price === null || Number.isNaN(price) ? null : price, priceEdited: part.priceEdited }]
  })
}

export function fromSelections(name: string, budget: number | null, selections: Selection[]): Draft {
  const parts: Draft['parts'] = {}
  let drive = 0
  for (const selection of selections) {
    let slot: Slot = selection.category
    if (selection.category === 'storage') {
      if (drive >= driveSlots.length) continue
      slot = driveSlots[drive++]
    }
    const signed = selection.priceSource === 'digikala' && selection.digikala && selection.digikalaToken
      ? { quote: selection.digikala, token: selection.digikalaToken }
      : undefined
    parts[slot] = {
      source: selection.catalogId ?? 'custom',
      name: selection.customName ?? selection.catalogName ?? selection.catalogId ?? '',
      specs: selection.specs ?? {},
      ...(selection.fieldSources ? { fieldSources: selection.fieldSources } : {}),
      ...(selection.sourceUrl ? { sourceUrl: selection.sourceUrl } : {}),
      ...(!selection.catalogId && selection.aiFields?.length ? { aiFields: selection.aiFields } : {}),
      price: signed || selection.priceTomans === null || selection.priceTomans === undefined ? '' : String(selection.priceTomans),
      // A Digikala part shows its own fetched and checked times, never the manual "price saved" note.
      priceUpdatedAt: signed ? undefined : selection.priceUpdatedAt,
      ...(signed ? { priceSource: 'digikala' as const, digikala: signed } : {}),
      ...(selection.category === 'memory' && selection.quantity && selection.quantity > 1 ? { quantity: Math.min(selection.quantity, maxMemoryCount) } : {}),
    }
  }
  return { name, budget: budget === null || budget === undefined ? '' : String(budget), parts }
}

/** A suggested build as a draft: keeps the current name, takes the suggestion's budget. */
export function fromSuggestion(result: SuggestResult, current: Draft): Draft {
  return fromSelections(current.name, result.budgetTomans, result.selections)
}

function selectionPrice(selection: Selection) {
  const unit = (selection.priceSource === 'digikala' && selection.digikala ? selection.digikala.priceTomans : selection.priceTomans) ?? 0
  return unit * Math.max(selection.quantity ?? 1, 1)
}

/** Each selection's slot: the result's own list, or the categories for an older server. */
export function slotsOf(result: SuggestResult): string[] {
  return result.slots?.length === result.selections.length ? result.slots : result.selections.map(selection => selection.category)
}

/**
 * Swaps in an alternative for its slot, re-adds the total from the selections' line prices and keeps the budget
 * fields (shortTomans, the "budget" failure, passing) consistent with it. The review is left as it was: the server
 * only offers alternatives that keep the build free of mismatches. A slot the result does not have is ignored.
 */
export function withAlternative(result: SuggestResult, slot: string, alt: Alternative): SuggestResult {
  const slots = slotsOf(result)
  if (!slots.includes(slot)) return result
  const selections = result.selections.map((selection, i) => slots[i] === slot ? alt.selection : selection)
  const totalTomans = selections.reduce((sum, selection) => sum + selectionPrice(selection), 0)
  const shortTomans = Math.max(0, totalTomans - result.budgetTomans)
  const others = (result.failures ?? []).filter(failure => failure !== 'budget')
  const failures = shortTomans > 0 ? [...others, 'budget'] : others
  return { ...result, selections, totalTomans, shortTomans, failures: failures.length ? failures : undefined, passing: failures.length === 0 }
}

/** Uses a Digikala product as the part's price. The price field stays empty: the server reads it from the token. */
export function withDigikalaPrice(part: DraftPart, signed: SignedQuote): DraftPart {
  return { ...part, priceSource: 'digikala', digikala: signed, price: '', priceEdited: undefined, priceUpdatedAt: undefined }
}

/** A custom part for a picked Digikala product, priced from it; specs come later from a read or the user. */
export function fromDigikalaProduct(signed: SignedQuote, note?: SpecNote): DraftPart {
  const part: DraftPart = { source: 'custom', name: signed.quote.title.trim().slice(0, 160), specs: {}, price: '', ...(note ? { specNote: note } : {}) }
  return withDigikalaPrice(part, signed)
}

/**
 * Which part a finished read belongs to: a product ID (the part must still be a custom part priced from that
 * product), or a check of the caller's own, such as "this read is still the category's current read".
 * A custom part is always required.
 */
export type ReadTarget = number | ((part: DraftPart) => boolean)

function isTarget(part: DraftPart, expected: ReadTarget) {
  if (part.source !== 'custom') return false
  return typeof expected === 'number' ? part.digikala?.quote.productId === expected : expected(part)
}

/** Applies a finished read only if the part is still a custom part that matches `expected`. */
export function withSpecRead(part: DraftPart, expected: ReadTarget, read: SpecRead): DraftPart {
  if (!isTarget(part, expected)) return part
  if (!read.matchesCategory) return { ...part, specs: {}, aiFields: undefined, fieldSources: undefined, sourceUrl: undefined, specNote: 'mismatch' }
  // A read can finish with nothing found (a graphics card whose board power no
  // maker page gives): say so, as for a failed read, so the form gets filled.
  return { ...part, specs: read.specs, aiFields: read.aiFields.length ? read.aiFields : undefined,
    fieldSources: read.fieldSources, sourceUrl: read.sourceUrl, specNote: hasAnySpec(read.specs) ? undefined : 'failed' }
}

function hasAnySpec(specs: Specs) {
  return Object.values(specs).some(value => value !== undefined && value !== null && value !== '' && !(Array.isArray(value) && value.length === 0))
}

/** Sets a read's note only if the part is still a custom part that matches `expected`. */
export function withSpecNote(part: DraftPart, expected: ReadTarget, note: SpecNote): DraftPart {
  return isTarget(part, expected) ? { ...part, specNote: note } : part
}

function sameValue(a: unknown, b: unknown) {
  return JSON.stringify(a) === JSON.stringify(b)
}

/** Keeps a field's AI mark only while its value is unchanged; drops any specNote once a spec value is entered. */
export function withEditedSpecs(part: DraftPart, specs: Specs): DraftPart {
  const aiFields = part.aiFields?.filter(field => sameValue(part.specs[field], specs[field]))
  const entered = Object.values(specs).some(value => value !== undefined && !(Array.isArray(value) && value.length === 0) && value !== '')
  const fieldSources: FieldSources = {}
  for (const field of Object.keys(specs) as (keyof Specs)[]) {
    const value = specs[field]
    if (value === undefined || value === '' || (Array.isArray(value) && value.length === 0)) continue
    const source = sameValue(part.specs[field], value) ? part.fieldSources?.[field] : 'user'
    if (source) fieldSources[field] = source
  }
  return { ...part, specs, aiFields: aiFields?.length ? aiFields : undefined, specNote: entered ? undefined : part.specNote,
    fieldSources: Object.keys(fieldSources).length ? fieldSources : undefined,
    sourceUrl: Object.values(fieldSources).includes('web') ? part.sourceUrl : undefined }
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

/** The parts and specs the case visual and summaries display, one per filled slot, drives in order. */
export function resolvedParts(draft: Draft, catalog: Part[]) {
  const byId = new Map(catalog.map(part => [part.id, part]))
  return slotOrder.flatMap(slot => {
    const part = draft.parts[slot]
    if (!part || isCustomIncomplete(part)) return []
    const catalogPart = byId.get(part.source)
    const price = part.priceSource === 'digikala' && part.digikala ? part.digikala.quote.priceTomans : amountValue(part.price)
    const quantity = unitsOf(part)
    return [{
      slot,
      category: categoryOf(slot),
      label: catalogPart ? `${catalogPart.manufacturer} ${catalogPart.model}` : part.name.trim(),
      specs: catalogPart?.specs ?? part.specs,
      catalogPart,
      price,
      quantity,
      /** Unit price times quantity; null or NaN as the unit price is. */
      lineTotal: typeof price === 'number' && !Number.isNaN(price) ? price * quantity : price,
    }]
  })
}
