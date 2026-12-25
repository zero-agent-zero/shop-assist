export const categories = ['case', 'motherboard', 'cpu', 'cooler', 'memory', 'storage', 'graphics', 'power'] as const
export type Category = (typeof categories)[number]
export const requiredCategories: Category[] = ['case', 'motherboard', 'cpu', 'memory', 'storage', 'power']

export type Specs = {
  socket?: string
  memory?: string
  formFactor?: string
  formFactors?: string[]
  sockets?: string[]
  powerWatts?: number
  wattage?: number
  stickGB?: number
  sticks?: number
  memorySlots?: number
  m2Slots?: number
  driveType?: string
  capacityGB?: number
  integratedGraphics?: boolean
}
/** Fields a form or the AI can fill; integratedGraphics is catalog-only. */
export type SpecField = Exclude<keyof Specs, 'integratedGraphics'>
/** Whole-number fields and their upper bounds; mirrors the Go limits. */
export const countFields: Partial<Record<SpecField, number>> = {
  powerWatts: 2000, wattage: 5000, stickGB: 256, sticks: 8, memorySlots: 16, m2Slots: 12, capacityGB: 100000,
}
export const driveTypes = ['NVME', 'SATA', 'HDD'] as const
export type FieldSources = Partial<Record<SpecField | 'integratedGraphics', 'parsed' | 'table' | 'web' | 'user'>>
export type SpecRead = { specs: Specs; aiFields: SpecField[]; matchesCategory: boolean; cached: boolean; fieldSources?: FieldSources; sourceUrl?: string }

/** Fields each category's custom form has; the AI reads the same ones. Mirrors builder.CategoryFields. */
export const categoryFields: Record<Category, SpecField[]> = {
  case: ['formFactors'],
  motherboard: ['socket', 'memory', 'formFactor', 'memorySlots', 'm2Slots'],
  cpu: ['socket', 'powerWatts'],
  cooler: ['sockets'],
  memory: ['memory', 'stickGB', 'sticks'],
  storage: ['driveType', 'capacityGB'],
  graphics: ['powerWatts'],
  power: ['wattage'],
}

export type Part = {
  id: string
  category: Category
  manufacturer: string
  model: string
  /** English title of the stored part, when it has one. */
  modelEn?: string
  sourceUrl: string
  specs: Specs
  partId?: number
  /** The part's best listing ("shop:id"): in stock and cheapest first. */
  ref?: string
  /** Every shop's last known offer, cheapest in-stock first. */
  offers?: { shop: string; title?: string; url?: string; priceTomans: number | null; inStock: boolean }[]
  image?: string
  aiFields?: SpecField[]
  fieldSources?: FieldSources
}
/** A snapshot of one shop's listing of a part and its last known price. */
export type Offer = {
  shop: string
  listingId: string
  title: string
  url: string
  image?: string
  priceTomans: number | null
  fetchedAt: string
  inStock: boolean
  checkedAt: string
}
/** Other shops' offers of a suggested part, keyed by the picked offer's "<shop>:<listingId>". */
export type OtherOffers = Record<string, Offer[]>
export const applianceKinds = ['refrigerator', 'washer', 'dishwasher', 'tv', 'airconditioner', 'vacuum', 'microwave', 'airfryer',
  'stove', 'ricecooker', 'teamaker', 'iron'] as const
export type ApplianceKind = (typeof applianceKinds)[number]
export type ApplianceOffer = { ref: string; shop: string; title: string; url: string; image?: string; priceTomans: number | null; inStock: boolean }
/** One model with every shop's offer, cheapest in-stock first. */
export type Appliance = {
  ref: string
  title: string
  maker?: string
  model?: string
  /** In the kind's own unit; missing when no shop names it. */
  size?: number
  offers: ApplianceOffer[]
  /** Shops that were searched for this model and do not list it. */
  missing?: string[]
  cheapestTomans: number | null
}
export type ApplianceSearch = { products: Appliance[]; failedShops: string[]; hasMore?: boolean; comparing?: boolean }
/** Centimetres; a side no shop names is missing. */
export type Dimensions = { width?: number; height?: number; depth?: number }
export type ComparedAppliance = Appliance & { facts: { code: string; value: string }[]; dimensions: Dimensions }

/** One line of the household's set: a chosen appliance, or the owner's own item when it has no kind. */
export type HomeItem = {
  id: string
  kind?: ApplianceKind
  name: string
  ref?: string
  url?: string
  image?: string
  size?: number
  priceTomans: number | null
  soldOut?: boolean
  /** When a shop's price was last read. */
  checkedAt?: string
  quantity: number
  bought: boolean
  /** The interview's reason for picking it. */
  why?: string
}
/** One of the account's home lists; `name` is '' for one never named. */
export type HomeSet = { id: string; name: string; budgetTomans: number | null; items: HomeItem[]; revision: number; updatedAt?: string }
export type HomeWant = 'must' | 'nice'
/** The set interview's answers; mirrors homeset.Answers. '' leaves a question open. */
export type HomeAnswers = {
  people: 'couple' | 'family' | 'large' | ''
  area: 'small' | 'medium' | 'large' | ''
  guests: boolean
  wants: Partial<Record<ApplianceKind, HomeWant>>
  cooling: string
  screen: string
  vacuum: string
  stove: string
  budgetTomans: number
  origin: 'iranian' | 'foreign' | ''
  /** The brand wanted for an appliance, by code; it goes before `origin`. */
  brands: Partial<Record<ApplianceKind, string>>
  priorities: string[]
  note: string
}
/** A brand the shops sell an appliance of now, in the size for the home. */
export type HomeBrand = { code: string; name: string; fromTomans: number }
export type HomeLevel = 'economy' | 'balanced' | 'premium'
export type HomePlan = { needs: { kind: ApplianceKind; choice?: string; must: boolean }[]; guide: Record<HomeLevel, number> }
export type HomeSuggestion = {
  items: { kind: ApplianceKind; choice?: string; must: boolean; product: Appliance; why?: string; alternatives: Appliance[]; otherOrigin?: boolean }[]
  leftOut: { kind: ApplianceKind; reason: 'budget' | 'none' }[]
  totalTomans: number
  budgetTomans: number
  /** The AI did not answer: every pick is by price alone. */
  byRules?: boolean
}

/** An offer plus the server's signature. The server trusts the price only through this token. */
export type SignedOffer = { ref: string; offer: Offer; token: string; partId?: number }
/** One shop's offer inside a part result: the signed offer plus the flat fields the picker shows. */
export type PartOffer = SignedOffer & {
  shop: string
  title: string
  url: string
  image?: string
  priceTomans: number | null
  inStock: boolean
}
/** A part with every shop's offer found for it, cheapest in-stock offer first. */
export type PartResult = {
  partId?: number
  category?: Category
  title: string
  titleEn?: string
  specs?: Record<string, unknown>
  offers: PartOffer[]
  cheapestTomans: number | null
}
export type ShopSearch = {
  parts: PartResult[]
  failedShops: string[]
  hasMore?: boolean
  /** The time ran out before every part was looked up in the other shops; asking again goes on from there. */
  comparing?: boolean
}
export type ShopTotal = { tomans: number; count: number; oldestAt?: string }
export type PriceBreakdown = {
  manualTomans: number
  manualCount: number
  shops: Record<string, ShopTotal>
}
/** All shops' share of a build total: count, sum and the oldest price time. */
export function shopSubtotal(prices: PriceBreakdown): { count: number; tomans: number; oldestAt?: string } {
  let count = 0, tomans = 0
  let oldestAt: string | undefined
  for (const total of Object.values(prices.shops ?? {})) {
    count += total.count
    tomans += total.tomans
    if (total.oldestAt && (!oldestAt || total.oldestAt < oldestAt)) oldestAt = total.oldestAt
  }
  return { count, tomans, oldestAt }
}
export type Selection = {
  category: Category
  catalogId?: string
  catalogName?: string
  customName?: string
  specs: Specs
  aiFields?: SpecField[]
  fieldSources?: FieldSources
  sourceUrl?: string
  priceTomans: number | null
  priceUpdatedAt?: string
  priceEdited?: boolean
  partId?: number
  offer?: Offer
  offerToken?: string
  /** Memory only: how many of the part, 1–4; missing means 1. Prices stay per unit. */
  quantity?: number
}
export const rules = ['cpu_socket', 'memory_generation', 'case_form_factor', 'cooler_socket', 'power_supply'] as const
export type Rule = (typeof rules)[number]
export type Status = 'match' | 'warning' | 'mismatch' | 'insufficient'
/** Categories each rule reads; a conflict highlights all of them. Mirrors builder.RuleCategories. */
export const ruleCategories: Record<Rule, Category[]> = {
  cpu_socket: ['cpu', 'motherboard'],
  memory_generation: ['memory', 'motherboard'],
  case_form_factor: ['case', 'motherboard'],
  cooler_socket: ['cooler', 'cpu', 'motherboard'],
  power_supply: ['power', 'cpu', 'graphics'],
}
export type Check = { rule: Rule; status: Status; actual?: string; expected?: string }
export type PowerEstimate = { estimatedWatts: number; recommendedWatts: number }
export type Review = { totalTomans: number; missingPrices: number; prices: PriceBreakdown; checks: Check[]; power?: PowerEstimate }
/** status is '' while the build has no part to check this one against. */
export type Suggestion = { partId: string; status: Status | ''; checks: Check[] }
export type BuildSummary = {
  id: string
  name: string
  totalTomans: number
  missingPrices: number
  prices: PriceBreakdown
  budgetTomans: number | null
  partCount: number
  shared: boolean
  updatedAt: string
}
export type Build = BuildSummary & Review & { selections: Selection[]; shareToken?: string }
export type SharedBuild = Omit<Build, 'id' | 'partCount' | 'shared' | 'shareToken'>
export type Account = { phone: string }

/** Error codes the API returns; each has a message under errors.* in the locale files. */
export const errorCodes = [
  'invalid_phone', 'invalid_code', 'rate_limited', 'delivery_unavailable', 'sign_in_required', 'invalid_origin',
  'invalid_build_name', 'invalid_budget', 'invalid_selections', 'invalid_catalog_part', 'build_not_found',
  'internal_error', 'network',
  'invalid_query', 'invalid_quote', 'invalid_request', 'shop_unavailable', 'shops_disabled',
  'ai_disabled', 'ai_unavailable',
  'budget_needed', 'ai_busy', 'unavailable', 'brand_unavailable', 'choice_unavailable', 'ai_slow', 'budget_short', 'no_compatible_build',
  'reload_needed', 'set_changed', 'set_limit',
] as const
export type ErrorCode = (typeof errorCodes)[number]

export type Features = { shops: string[]; aiSpecs: boolean; interview: boolean }

export type Tier = 'economy' | 'balanced' | 'premium'
export type Use = 'gaming' | 'work' | 'office' | 'mixed'
/** The visitor's taps from the "Help me choose" steps; the server builds the shopping list from them. */
export type Answers = {
  use: Use | ''
  /** 1080p | 1440p | 4k for gaming; photo | video | render | ai for work; '' otherwise. */
  detail: string
  budgetTomans: number
  tier: Tier
  cpuBrand: string
  gpuBrand: string
  priorities: string[]
  /** At most 300 characters. */
  note: string
  /** Brand ids from InterviewChoices; '' is any brand. */
  boardBrand: string
  memoryBrand: string
  ssdBrand: string
  hddBrand: string
  /** The graphics card's maker; gpuBrand is its chip. */
  gpuMaker: string
  powerBrand: string
  caseBrand: string
  coolerBrand: string
  /** Brands not wanted, by group ("all except these"). A group with a chosen brand has none. */
  excludedBrands: Partial<Record<BrandGroup, string[]>>
  /** Build even though the budget cannot cover the choices. */
  acceptOver?: boolean
  /** One SSD, or a small SSD for the system and a larger hard disk. */
  storage: StorageLayout
  /** Sizes in GB (1 TB = 1000); 0 leaves the part open. */
  ssdGB: number
  hddGB: number
  memoryGB: number
  memorySticks: number
}
export type StorageLayout = 'ssd' | 'ssd_hdd'
export type BrandGroup = 'motherboard' | 'memory' | 'ssd' | 'hdd' | 'graphics' | 'power' | 'case' | 'cooler'
export type DriveOffer = { brand?: string; capacityGB: number; fromTomans: number }
/** What live shop results offer the interview steps, and the use's recommended sizes. */
export type InterviewChoices = {
  recommended: { memoryGB: number; memorySticks: number; storage: StorageLayout; ssdGB: number; splitSsdGB: number; hddGB: number }
  groups: Partial<Record<BrandGroup, { brands: { id: string; name: string; nameFa?: string }[]; offers?: DriveOffer[] }>>
}
export type Alternative = { selection: Selection; deltaTomans: number }
export type SuggestResult = {
  selections: Selection[]
  /** Each selection's build slot: its category, or storage#1 for a second drive. why and alternatives are keyed by slot. */
  otherOffers?: OtherOffers
  slots?: string[]
  why: Partial<Record<string, string>>
  alternatives: Partial<Record<string, Alternative[]>>
  review: Review
  totalTomans: number
  budgetTomans: number
  shortTomans: number
  passing: boolean
  failures?: string[]
  /** The AI's own reason, in the visitor's language, when it could not build within the answers. */
  problem?: string
  /** Fixed advice ids, shown as interview.tip.<id>. */
  tips?: string[]
}
export type InterviewLocale = 'fa' | 'en'

/** Another stored in-stock offer of the same part that now costs less. Never applied without the user's click. */
export type Cheaper = { ref: string; shop: string; priceTomans: number }
export type QuotedOffer = SignedOffer & { cheaper?: Cheaper }
export type QuoteResult = { quotes: QuotedOffer[]; failed: string[] }

/** The server answers 200 even when every shop fails for every item; that means it is unavailable. */
export function quoteFailed(result: QuoteResult): boolean {
  return result.quotes.length === 0 && result.failed.length > 0
}

export class ApiError extends Error {
  readonly code: ErrorCode
  /** For budget_short: the least a build of these choices costs. */
  minimumTomans?: number
  constructor(public status: number, code: string) {
    super(code)
    this.code = (errorCodes as readonly string[]).includes(code) ? code as ErrorCode : 'internal_error'
  }
}

export function errorCode(error: unknown): ErrorCode {
  return error instanceof ApiError ? error.code : 'network'
}

async function request<T>(path: string, method = 'GET', body?: unknown, signal?: AbortSignal): Promise<T> {
  let response: Response
  try {
    response = await fetch('/api' + path, {
      method,
      signal,
      credentials: 'same-origin',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch (failure) {
    if (signal?.aborted) throw failure
    throw new ApiError(0, 'network')
  }
  if (!response.ok) {
    const data = await response.json().catch(() => ({}))
    const error = new ApiError(response.status, data.error ?? 'internal_error')
    if (typeof data.minimumTomans === 'number') error.minimumTomans = data.minimumTomans
    throw error
  }
  if (response.status === 204) return undefined as T
  return response.json()
}

const id = (value: string) => encodeURIComponent(value)

export const api = {
  catalog: (signal?: AbortSignal) => request<Part[]>('/catalog', 'GET', undefined, signal),
  legacyCatalog: (ids: string[], signal?: AbortSignal) =>
    request<Part[]>(`/catalog/legacy?${new URLSearchParams(ids.map(id => ['id', id]))}`, 'GET', undefined, signal),
  me: (signal?: AbortSignal) => request<Account>('/me', 'GET', undefined, signal),
  requestCode: (phone: string) => request<{ stagingCode?: string }>('/auth/request-otp', 'POST', { phone }),
  verifyCode: (phone: string, code: string) => request('/auth/verify-otp', 'POST', { phone, code }),
  logout: () => request('/auth/logout', 'POST'),
  review: (selections: Selection[], signal?: AbortSignal) => request<Review>('/compatibility', 'POST', { selections }, signal),
  suggestions: (category: Category, selections: Selection[], signal?: AbortSignal) =>
    request<Suggestion[]>('/suggestions', 'POST', { category, selections }, signal),
  builds: (signal?: AbortSignal) => request<BuildSummary[]>('/builds', 'GET', undefined, signal),
  build: (buildId: string, signal?: AbortSignal) => request<Build>('/builds/' + id(buildId), 'GET', undefined, signal),
  // schema 2 tells the server this client keeps every drive and the RAM count.
  save: (buildId: string, input: { name: string; budgetTomans: number | null; selections: Selection[] }) =>
    request<Build>(buildId ? '/builds/' + id(buildId) : '/builds', buildId ? 'PUT' : 'POST', { ...input, schema: 2 }),
  remove: (buildId: string) => request('/builds/' + id(buildId), 'DELETE'),
  share: (buildId: string) => request<{ shareToken: string }>('/builds/' + id(buildId) + '/share', 'POST'),
  unshare: (buildId: string) => request('/builds/' + id(buildId) + '/share', 'DELETE'),
  features: (signal?: AbortSignal) => request<Features>('/features', 'GET', undefined, signal),
  /**
   * Searches every shop, a page (from 1) at a time; a category lets the server store what it finds, so other shops'
   * offers can be offered later.
   */
  shopSearch: (query: string, category: Category, page: number, signal?: AbortSignal) =>
    request<ShopSearch>(`/prices/search?q=${encodeURIComponent(query)}&category=${category}${page > 1 ? '&page=' + page : ''}`,
      'GET', undefined, signal),
  /** Every shop's last known offer of the part that holds the listing "shop:id". */
  partOffers: (ref: string, signal?: AbortSignal) =>
    request<{ offers: Offer[] }>('/prices/offers?ref=' + encodeURIComponent(ref), 'GET', undefined, signal),
  shopQuote: (items: { ref: string; previous?: string }[]) =>
    request<QuoteResult>('/prices/quote', 'POST', { items }),
  readSpecs: (offerToken: string, category: Category, signal?: AbortSignal) =>
    request<SpecRead>('/specs', 'POST', { offerToken, category }, signal),
  interviewOptions: (use: string, detail: string, signal?: AbortSignal) =>
    request<InterviewChoices>(`/interview/options?use=${encodeURIComponent(use)}&detail=${encodeURIComponent(detail)}`, 'GET', undefined, signal),
  interviewSuggest: (answers: Answers, locale: InterviewLocale, signal?: AbortSignal) =>
    request<SuggestResult>('/interview/suggest', 'POST', { answers, locale }, signal),
  applianceSearch: (kind: ApplianceKind, choice: string, query: string, page: number, signal?: AbortSignal) =>
    request<ApplianceSearch>(`/appliances/search?${new URLSearchParams({ kind, choice, q: query, page: String(page) })}`, 'GET', undefined, signal),
  applianceCompare: (kind: ApplianceKind, refs: string[], signal?: AbortSignal) =>
    request<{ items: ComparedAppliance[]; failed: string[] }>(
      `/appliances/compare?${new URLSearchParams([['kind', kind], ...refs.map(ref => ['ref', ref])])}`, 'GET', undefined, signal),
  appliancePrices: (refs: string[], signal?: AbortSignal) =>
    request<{ prices: { ref: string; priceTomans: number | null; inStock: boolean }[]; failed: string[] }>(
      `/appliances/prices?${new URLSearchParams(refs.map(ref => ['ref', ref]))}`, 'GET', undefined, signal),
  homeSets: () => request<{ sets: HomeSet[] }>('/home-sets').then(result => result.sets),
  saveHomeSet: ({ id: setId, ...set }: HomeSet) => request<{ revision: number }>('/home-sets/' + id(setId), 'PUT', set),
  deleteHomeSet: (setId: string) => request('/home-sets/' + id(setId), 'DELETE'),
  homeBrands: (answers: HomeAnswers, kind: ApplianceKind, signal?: AbortSignal) =>
    request<{ brands: HomeBrand[] }>('/home-set/brands', 'POST', { answers, kind }, signal).then(result => result.brands),
  homePlan: (answers: HomeAnswers, signal?: AbortSignal) => request<HomePlan>('/home-set/plan', 'POST', { answers }, signal),
  homeSuggest: (answers: HomeAnswers, locale: InterviewLocale, signal?: AbortSignal) =>
    request<HomeSuggestion>('/home-set/suggest', 'POST', { answers, locale }, signal),
  shared: (token: string, signal?: AbortSignal) => request<SharedBuild>('/shared/' + id(token), 'GET', undefined, signal),
}

export function isUnauthenticated(error: unknown) {
  return error instanceof ApiError && error.status === 401
}
