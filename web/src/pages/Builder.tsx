import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ApiError, api, dateFormat, latinDigits, message, numberFormat, type Account, type Category, type Part, type Review, type Selection, type Specs } from '../api'
import { SignInForm } from './SignIn'

const categories: { id: Category; label: string; tag: string }[] = [
  { id: 'cpu', label: 'پردازنده', tag: 'CPU' },
  { id: 'motherboard', label: 'مادربرد', tag: 'MB' },
  { id: 'memory', label: 'حافظهٔ رم', tag: 'RAM' },
  { id: 'graphics', label: 'کارت گرافیک', tag: 'GPU' },
  { id: 'storage', label: 'فضای ذخیره‌سازی', tag: 'SSD' },
  { id: 'power', label: 'منبع تغذیه', tag: 'PSU' },
  { id: 'case', label: 'کیس', tag: 'CASE' },
]

type DraftPart = {
  source: string
  name: string
  specs: Specs
  price: string
  priceEdited?: boolean
  priceUpdatedAt?: string
}
type Draft = { name: string; parts: Partial<Record<Category, DraftPart>> }

const draftKey = 'shop-assist:draft'
const emptyDraft: Draft = { name: '', parts: {} }
const maxPrice = 1_000_000_000_000

function readDraft(): Draft {
  try {
    const saved = sessionStorage.getItem(draftKey)
    if (saved) return JSON.parse(saved)
  } catch {
    // Storage can be unavailable in private browsing contexts.
  }
  return emptyDraft
}

function rememberDraft(draft: Draft) {
  try {
    sessionStorage.setItem(draftKey, JSON.stringify(draft))
  } catch {
    // The form remains editable in memory.
  }
}

function toDraft(name: string, selections: Selection[]): Draft {
  const parts: Draft['parts'] = {}
  for (const selection of selections) {
    parts[selection.category] = {
      source: selection.catalogId ?? 'custom',
      name: selection.customName ?? '',
      specs: selection.specs ?? {},
      price: selection.priceTomans === null ? '' : String(selection.priceTomans),
      priceUpdatedAt: selection.priceUpdatedAt,
    }
  }
  return { name, parts }
}

function priceValue(price: string) {
  if (price === '') return null
  return /^[0-9]+$/.test(price) && Number(price) <= maxPrice ? Number(price) : NaN
}

function toSelections(draft: Draft): Selection[] {
  return categories.flatMap(({ id }) => {
    const part = draft.parts[id]
    if (!part || (part.source === 'custom' && !part.name.trim())) return []
    const price = priceValue(part.price)
    const source = part.source === 'custom'
      ? { customName: part.name.trim(), specs: part.specs }
      : { catalogId: part.source, specs: {} }
    return [{ category: id, ...source, priceTomans: Number.isNaN(price) ? null : price, priceEdited: part.priceEdited }]
  })
}

function PartEditor({ category, label, tag, parts, selected, update }: {
  category: Category
  label: string
  tag: string
  parts: Part[]
  selected?: DraftPart
  update: (part?: DraftPart) => void
}) {
  const catalogPart = parts.find(part => part.id === selected?.source)
  return <article className="panel part-card">
    <div className="part-heading">
      <span className="part-tag" dir="ltr" aria-hidden="true">{tag}</span>
      <h2>{label}</h2>
    </div>
    <div className="field-grid">
      <div className="field">
        <label htmlFor={category + '-model'}>مدل {label}</label>
        <select id={category + '-model'} value={selected?.source ?? ''} onChange={event => {
          const source = event.target.value
          update(source ? { source, name: '', price: '', specs: {} } : undefined)
        }}>
          <option value="">انتخاب قطعه</option>
          {parts.map(part => <option key={part.id} value={part.id} dir="ltr">{part.manufacturer} {part.model}</option>)}
          <option value="custom">افزودن قطعهٔ دستی</option>
        </select>
      </div>
      {selected?.source === 'custom' && <>
        <div className="field">
          <label htmlFor={category + '-name'}>نام {label}ٔ دستی</label>
          <input id={category + '-name'} value={selected.name} dir="auto" maxLength={160}
            onChange={event => {
              const name = event.target.value
              const changed = selected.name.trim() !== name.trim()
              update({
                ...selected, name,
                price: changed ? '' : selected.price,
                priceEdited: changed ? undefined : selected.priceEdited,
                priceUpdatedAt: changed ? undefined : selected.priceUpdatedAt,
              })
            }} />
        </div>
        {(category === 'cpu' || category === 'motherboard') && <div className="field">
          <label htmlFor={category + '-socket'}>سوکت {label}ٔ دستی <small>اختیاری</small></label>
          <input id={category + '-socket'} value={selected.specs.socket ?? ''} dir="ltr" placeholder="AM5" maxLength={16}
            onChange={event => update({ ...selected, specs: { ...selected.specs, socket: event.target.value } })} />
        </div>}
        {(category === 'motherboard' || category === 'memory') && <div className="field">
          <label htmlFor={category + '-memory'}>نسل رم <small>اختیاری</small></label>
          <select id={category + '-memory'} value={selected.specs.memory ?? ''}
            onChange={event => update({ ...selected, specs: { ...selected.specs, memory: event.target.value } })}>
            <option value="">نامشخص</option>
            {[1, 2, 3, 4, 5].map(generation => <option key={generation} value={'DDR' + generation}>{'DDR' + generation}</option>)}
          </select>
        </div>}
      </>}
      {selected && <div className="field">
        <label htmlFor={category + '-price'}>قیمت {label} <small>تومان</small></label>
        <input id={category + '-price'} dir="ltr" inputMode="numeric" placeholder="—" value={selected.price}
          disabled={selected.source === 'custom' && !selected.name.trim()}
          aria-invalid={Number.isNaN(priceValue(selected.price))}
          onChange={event => update({
            ...selected, price: latinDigits(event.target.value).replace(/[٬,\s]/g, ''), priceEdited: true, priceUpdatedAt: undefined,
          })} />
        {Number.isNaN(priceValue(selected.price)) && <small className="error">عدد صحیح بین صفر و یک تریلیون تومان وارد کنید.</small>}
        {selected.priceUpdatedAt && <small className="muted">
          ثبت قیمت <time dateTime={selected.priceUpdatedAt}>{dateFormat.format(new Date(selected.priceUpdatedAt))}</time>
        </small>}
      </div>}
    </div>
    {selected?.source === 'custom' && <p className="part-source muted">مشخصات واردشده توسط شما</p>}
    {catalogPart && <div className="part-source">
      {(catalogPart.specs.socket || catalogPart.specs.memory) && <bdi>{[catalogPart.specs.socket, catalogPart.specs.memory].filter(Boolean).join(' · ')}</bdi>}
      <a href={catalogPart.sourceUrl} target="_blank" rel="noreferrer">مشخصات سازنده ↗</a>
    </div>}
  </article>
}

const checkTitles = { cpu_socket: 'سوکت پردازنده', memory_generation: 'نسل حافظهٔ رم' }
const checkLabels = { match: 'سازگار', mismatch: 'ناسازگار', insufficient: 'اطلاعات کافی نیست' }

export function Builder() {
  const [initialId] = useState(() => new URLSearchParams(location.search).get('id') ?? '')
  const [id, setID] = useState(initialId)
  const [draft, setDraft] = useState(() => initialId ? emptyDraft : readDraft())
  const [catalog, setCatalog] = useState<Part[]>()
  const [account, setAccount] = useState<Account | null>()
  const [loadingBuild, setLoadingBuild] = useState(Boolean(initialId))
  const [loadError, setLoadError] = useState('')
  const [review, setReview] = useState<Review>()
  const [reviewError, setReviewError] = useState('')
  const [status, setStatus] = useState('')
  const [saveError, setSaveError] = useState('')
  const [busy, setBusy] = useState(false)
  const [reauthenticate, setReauthenticate] = useState(false)
  const [retry, setRetry] = useState(0)
  const nameInput = useRef<HTMLInputElement>(null)
  const buildSignin = '/signin?next=' + encodeURIComponent('/builder' + (id ? '?id=' + encodeURIComponent(id) : ''))
  const selections = JSON.stringify(toSelections(draft))
  const priceInvalid = Object.values(draft.parts).some(part => part && Number.isNaN(priceValue(part.price)))
  const incompletePart = Object.values(draft.parts).some(part => part?.source === 'custom' && !part.name.trim())

  useEffect(() => {
    const controller = new AbortController()
    async function load() {
      try {
        const [parts, current, saved] = await Promise.all([
          api.catalog(controller.signal),
          api.me(controller.signal).catch(failure => {
            if (failure instanceof ApiError && failure.status === 401) return null
            throw failure
          }),
          initialId ? api.build(initialId, controller.signal) : Promise.resolve(null),
        ])
        setCatalog(parts)
        setAccount(current)
        if (saved) setDraft(toDraft(saved.name, saved.selections))
      } catch (failure) {
        if (!controller.signal.aborted) setLoadError(message(failure))
      } finally {
        if (!controller.signal.aborted) setLoadingBuild(false)
      }
    }
    void load()
    return () => controller.abort()
  }, [initialId, retry])

  useEffect(() => {
    if (!id) rememberDraft(draft)
  }, [draft, id])

  useEffect(() => {
    if (loadingBuild || !catalog) return
    const controller = new AbortController()
    setReview(undefined)
    setReviewError('')
    const timer = window.setTimeout(async () => {
      try {
        setReview(await api.compatibility(JSON.parse(selections), controller.signal))
      } catch (failure) {
        if (!controller.signal.aborted) setReviewError(message(failure))
      }
    }, 140)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [catalog, selections, loadingBuild])

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!account) {
      rememberDraft(draft)
      location.assign(buildSignin)
      return
    }
    setStatus('')
    setSaveError('')
    if (!draft.name.trim()) {
      setSaveError('نام بیلد را وارد کنید.')
      nameInput.current?.focus()
      return
    }
    if (priceInvalid || incompletePart) {
      setSaveError('نام قطعهٔ دستی و قیمت‌های واردشده را بررسی کنید.')
      return
    }
    setBusy(true)
    try {
      const saved = await api.save(id, draft.name.trim(), toSelections(draft))
      if (!id) rememberDraft(emptyDraft)
      setDraft(toDraft(saved.name, saved.selections))
      setReview(saved)
      setID(saved.id)
      history.replaceState(null, '', '/builder?id=' + encodeURIComponent(saved.id))
      setStatus('بیلد ذخیره شد.')
    } catch (failure) {
      if (failure instanceof ApiError && failure.status === 401) {
        if (id) {
          setReauthenticate(true)
        } else {
          rememberDraft(draft)
          location.assign(buildSignin)
        }
        return
      }
      setSaveError(message(failure))
    } finally {
      setBusy(false)
    }
  }

  async function resumeEditing() {
    const current = await api.me()
    if (current.phone !== account?.phone) {
      setDraft(emptyDraft)
      location.assign('/profile')
      return
    }
    setAccount(current)
    setReauthenticate(false)
    setStatus('ورود انجام شد. ویرایش‌ها آمادهٔ ذخیره‌اند.')
    nameInput.current?.focus()
  }

  return <section className="page-section">
    <div className="page-heading">
      <h1>اسمبل کامپیوتر</h1>
      <p className="muted">قطعات را انتخاب کنید و قیمت و سازگاری بیلد را بررسی کنید.</p>
    </div>
    {loadError && <div className="panel empty">
      <p className="error" role="alert">{loadError}</p>
      {initialId
        ? <a href={buildSignin} className="button quiet">ورود به حساب</a>
        : <button className="button quiet" type="button" onClick={() => { setLoadError(''); setRetry(value => value + 1) }}>تلاش دوباره</button>}
    </div>}
    {!catalog && !loadError && <p role="status">در حال بارگیری قطعات…</p>}
    {reauthenticate && <section className="panel account-panel reauth-panel" aria-labelledby="reauth-heading">
      <h2 id="reauth-heading">ورود دوباره برای ذخیره</h2>
      <p className="muted">نشست شما پایان یافته است. برای ذخیرهٔ این ویرایش‌ها دوباره با همین حساب وارد شوید.</p>
      <SignInForm initialPhone={account?.phone} onVerified={resumeEditing} focusPhone />
    </section>}
    {catalog && !loadingBuild && !loadError && <form className="builder-grid" onSubmit={save}>
      <div className="mobile-total" aria-live="polite">
        <div><span className="muted">جمع قیمت‌ها</span><strong>{review ? numberFormat.format(review.totalTomans) : '—'} تومان</strong></div>
        <a href="#build-summary">خلاصه و ذخیره ↓</a>
      </div>
      <fieldset className="parts" disabled={busy} aria-label="قطعات بیلد">
        {categories.map(category => <PartEditor key={category.id} category={category.id} label={category.label} tag={category.tag}
          parts={catalog.filter(part => part.category === category.id)} selected={draft.parts[category.id]}
          update={selection => {
            setStatus('')
            setDraft(current => ({ ...current, parts: { ...current.parts, [category.id]: selection } }))
          }} />)}
      </fieldset>
      <aside id="build-summary" className="panel summary" aria-label="خلاصهٔ بیلد">
        <h2>خلاصهٔ بیلد</h2>
        <div className="total">
          <span className="muted">جمع قیمت‌های واردشده</span>
          <strong>{review ? numberFormat.format(review.totalTomans) : '—'} <small>تومان</small></strong>
          {review && <span className="muted">{numberFormat.format(review.missingPrices)} قطعه بدون قیمت</span>}
        </div>
        <section className="compatibility" aria-label="بررسی سازگاری">
          <h3>بررسی سازگاری</h3>
          {!review && !reviewError && <p className="muted" role="status">در حال بررسی…</p>}
          {reviewError && <p className="error" role="alert">{reviewError}</p>}
          <div className="checks" aria-live="polite">
            {review?.checks.map(check => <div className="check" key={check.rule}>
              <span>{checkTitles[check.rule]}</span>
              <strong className={'check-' + check.status}>{checkLabels[check.status]}</strong>
              {check.actual && check.expected && <small className="muted">قطعه <bdi>{check.actual}</bdi> · مادربرد <bdi>{check.expected}</bdi></small>}
            </div>)}
          </div>
        </section>
        <div className="field">
          <label htmlFor="build-name">نام بیلد</label>
          <input ref={nameInput} id="build-name" value={draft.name} onChange={event => {
            setStatus('')
            setDraft(current => ({ ...current, name: event.target.value }))
          }} dir="auto" placeholder="مثلاً سیستم خانگی" maxLength={100} disabled={busy} />
        </div>
        {!account && <p className="muted save-note">برای ذخیرهٔ بیلد باید وارد حساب شوید.</p>}
        <button type="submit" className="button primary" disabled={busy || reauthenticate}>{busy ? 'در حال ذخیره…' : 'ذخیرهٔ بیلد'}</button>
        {status && <p className="notice" role="status">{status}</p>}
        {saveError && <p className="error" role="alert">{saveError}</p>}
      </aside>
    </form>}
  </section>
}
