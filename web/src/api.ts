export type Category = 'cpu' | 'motherboard' | 'memory' | 'graphics' | 'storage' | 'power' | 'case'
export type Specs = { socket?: string; memory?: string }
export type Part = {
  id: string
  category: Category
  manufacturer: string
  model: string
  sourceUrl: string
  specs: Specs
}
export type Selection = {
  category: Category
  catalogId?: string
  customName?: string
  specs: Specs
  priceTomans: number | null
  priceUpdatedAt?: string
  priceEdited?: boolean
}
export type Check = {
  rule: 'cpu_socket' | 'memory_generation'
  status: 'match' | 'mismatch' | 'insufficient'
  actual?: string
  expected?: string
}
export type Review = {
  totalTomans: number
  missingPrices: number
  checks: Check[]
}
export type BuildSummary = {
  id: string
  name: string
  totalTomans: number
  missingPrices: number
  updatedAt: string
}
export type Build = BuildSummary & Review & { selections: Selection[] }
export type Account = { phone: string }

const messages: Record<string, string> = {
  invalid_phone: 'یک شمارهٔ موبایل معتبر ایران وارد کنید.',
  invalid_code: 'کد واردشده معتبر نیست یا منقضی شده است.',
  rate_limited: 'تعداد تلاش‌ها بیش از حد مجاز است. کمی بعد دوباره امتحان کنید.',
  delivery_unavailable: 'ارسال پیامک فعلاً در دسترس نیست.',
  sign_in_required: 'برای انجام این کار وارد حساب شوید.',
  invalid_origin: 'درخواست از نشانی معتبر برنامه ارسال نشده است.',
  invalid_build_name: 'نامی تا ۱۰۰ نویسه برای بیلد وارد کنید.',
  invalid_selections: 'مشخصات و قیمت قطعات را بررسی کنید.',
  invalid_catalog_part: 'این قطعه در کاتالوگ این دسته پیدا نشد.',
  build_not_found: 'این بیلد در دسترس نیست.',
}

export class ApiError extends Error {
  constructor(public status: number, public code: string) {
    super(messages[code] ?? 'ارتباط با سرویس برقرار نشد. دوباره امتحان کنید.')
  }
}

async function request<T>(path: string, method = 'GET', body?: unknown, signal?: AbortSignal): Promise<T> {
  const response = await fetch('/api' + path, {
    method,
    signal,
    credentials: 'same-origin',
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (!response.ok) {
    const data = await response.json().catch(() => ({}))
    throw new ApiError(response.status, data.error ?? 'internal_error')
  }
  if (response.status === 204) return undefined as T
  return response.json()
}

export const api = {
  catalog: (signal?: AbortSignal) => request<Part[]>('/catalog', 'GET', undefined, signal),
  me: (signal?: AbortSignal) => request<Account>('/me', 'GET', undefined, signal),
  requestCode: (phone: string) => request<{ stagingCode?: string }>('/auth/request-otp', 'POST', { phone }),
  verifyCode: (phone: string, code: string) => request('/auth/verify-otp', 'POST', { phone, code }),
  logout: () => request('/auth/logout', 'POST'),
  compatibility: (selections: Selection[], signal?: AbortSignal) =>
    request<Review>('/compatibility', 'POST', { selections }, signal),
  builds: (signal?: AbortSignal) => request<BuildSummary[]>('/builds', 'GET', undefined, signal),
  build: (id: string, signal?: AbortSignal) => request<Build>('/builds/' + encodeURIComponent(id), 'GET', undefined, signal),
  save: (id: string, name: string, selections: Selection[]) =>
    request<Build>(id ? '/builds/' + encodeURIComponent(id) : '/builds', id ? 'PUT' : 'POST', { name, selections }),
  remove: (id: string) => request('/builds/' + encodeURIComponent(id), 'DELETE'),
}

export function message(error: unknown) {
  return error instanceof ApiError ? error.message : 'ارتباط با سرویس برقرار نشد. دوباره امتحان کنید.'
}

export function latinDigits(value: string) {
  return value.replace(/[۰-۹٠-٩]/g, digit => {
    const point = digit.charCodeAt(0)
    return String(point - (point >= 0x06f0 ? 0x06f0 : 0x0660))
  })
}

export const numberFormat = new Intl.NumberFormat('fa-IR')
export const dateFormat = new Intl.DateTimeFormat('fa-IR', { dateStyle: 'medium', timeStyle: 'short' })
