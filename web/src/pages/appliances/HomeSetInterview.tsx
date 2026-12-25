import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import {
  api, ApiError, errorCode, type Appliance, type ApplianceKind, type HomeAnswers, type HomeBrand, type HomeLevel, type HomePlan, type HomeSuggestion,
  type HomeWant,
} from '../../lib/api'
import { cleanAmount } from '../../lib/draft'
import { homeSet, itemFrom, totalsOf, useSyncedHomeSet } from '../../lib/homeSet'
import { Link, navigate } from '../../lib/router'
import { ProductImage } from '../builder/ShopPicker'
import { ApplianceOffers } from './ApplianceKind'
import { choiceKey, kindName, kinds } from './kinds'
import { ListSelect } from './SetParts'

type StepId = 'home' | 'needs' | 'details' | 'budget' | 'taste'

/** What most new homes start with; the rest is a click away. */
const usual: Partial<Record<ApplianceKind, HomeWant>> = {
  refrigerator: 'must', stove: 'must', washer: 'must', tv: 'must', vacuum: 'must', iron: 'must', teamaker: 'must',
  dishwasher: 'nice', microwave: 'nice', ricecooker: 'nice',
}
/** The order people think of a home in, not the shop's. */
const needOrder: ApplianceKind[] = ['refrigerator', 'stove', 'washer', 'dishwasher', 'tv', 'airconditioner', 'vacuum', 'iron', 'microwave', 'ricecooker', 'teamaker', 'airfryer']
const people = ['couple', 'family', 'large'] as const
const areas = ['small', 'medium', 'large'] as const
const wants = ['must', 'nice', 'skip'] as const
const levels: HomeLevel[] = ['economy', 'balanced', 'premium']
const origins = ['', 'iranian', 'foreign'] as const
const priorityIds = ['service', 'energy', 'quiet', 'simple'] as const
/** Questions asked only when their appliance is wanted; an answer is a choice code of the kind. */
const details = [
  { field: 'cooling', kind: 'airconditioner' }, { field: 'screen', kind: 'tv' }, { field: 'stove', kind: 'stove' }, { field: 'vacuum', kind: 'vacuum' },
] as const
const million = 1_000_000
const maxBudgetMillions = 1_000_000
const maxNoteRunes = 300
const working = ['sizes', 'prices', 'pick', 'check'] as const

/** Whole million tomans in range, else 0. */
function parseMillions(text: string) {
  const clean = cleanAmount(text)
  return /^\d{1,7}$/.test(clean) && Number(clean) <= maxBudgetMillions ? Number(clean) : 0
}

/** Questions about the home, then a set of appliances the AI picked for it. */
export function HomeSetInterview() {
  const { t, tp, locale, formatNumber, formatToman } = useI18n()
  const saved = useSyncedHomeSet()
  const [answers, setAnswers] = useState<HomeAnswers>(() => ({
    people: '', area: '', guests: false, cooling: '', screen: '', vacuum: '', stove: '', budgetTomans: 0, origin: '', brands: {}, priorities: [], note: '',
    wants: usual,
  }))
  const [at, setAt] = useState(0)
  const [budgetText, setBudgetText] = useState('')
  const [plan, setPlan] = useState<HomePlan>()
  const [planFailed, setPlanFailed] = useState(false)
  const [planTry, setPlanTry] = useState(0)
  /** The brands of each appliance whose line was opened, for the sizes they were read for. */
  const [brands, setBrands] = useState<Partial<Record<ApplianceKind, { sizes: string; list?: HomeBrand[]; failed?: boolean }>>>({})
  const [stage, setStage] = useState(-1) // how far the progress list is; -1 when idle
  const [error, setError] = useState('')
  const [shortAt, setShortAt] = useState(0)
  const [result, setResult] = useState<HomeSuggestion>()
  const request = useRef<AbortController | undefined>(undefined)
  const heading = useRef<HTMLHeadingElement>(null)
  const moved = useRef(false)
  const touched = useRef(new Set<ApplianceKind>())
  const busy = stage >= 0

  const inSet = (kind: ApplianceKind) => saved.items.some(item => item.kind === kind)
  const wantOf = (kind: ApplianceKind) => inSet(kind) && !touched.current.has(kind) ? undefined : answers.wants[kind]
  const wanted = needOrder.filter(kind => wantOf(kind))
  const asked = details.filter(detail => wanted.includes(detail.kind))
  const steps: StepId[] = ['home', 'needs', ...(asked.length ? ['details' as const] : []), 'budget', 'taste']
  const step = steps[Math.min(at, steps.length - 1)]
  const last = at >= steps.length - 1
  const ready = step === 'home' ? Boolean(answers.people && answers.area)
    : step === 'needs' ? wanted.length > 0
      : step === 'budget' ? answers.budgetTomans > 0 : true
  /** What stays in the set whatever is picked here. */
  const kept = totalsOf(saved.items.filter(item => !item.kind || !wanted.includes(item.kind))).total

  function sent(): HomeAnswers {
    return {
      ...answers, note: answers.note.trim(), wants: Object.fromEntries(wanted.map(kind => [kind, wantOf(kind)])),
      brands: Object.fromEntries(wanted.flatMap(kind => answers.brands[kind] ? [[kind, answers.brands[kind]]] : [])),
      ...Object.fromEntries(details.filter(detail => !asked.includes(detail)).map(detail => [detail.field, ''])),
    }
  }

  useEffect(() => () => request.current?.abort(), [])
  // Each step, and the result, starts at its title for keyboards, screen readers and small screens.
  useEffect(() => {
    if (moved.current) heading.current?.focus()
  }, [at, result])
  // The answer comes at once, so the progress list moves on by time and waits on its last line.
  useEffect(() => {
    if (stage < 0 || stage >= working.length - 1) return
    const timer = window.setTimeout(() => setStage(value => value < 0 ? value : value + 1), stage === 0 ? 1500 : 7000)
    return () => window.clearTimeout(timer)
  }, [stage])

  const planFor = JSON.stringify(sent().wants) + [answers.people, answers.area, answers.guests, answers.cooling, answers.screen, answers.stove, answers.vacuum]
  useEffect(() => {
    if (step !== 'budget') return
    const controller = new AbortController()
    setPlan(undefined)
    setPlanFailed(false)
    // Without the levels an own amount can still be typed.
    api.homePlan({ ...sent(), budgetTomans: 0 }, controller.signal).then(setPlan, () => { if (!controller.signal.aborted) setPlanFailed(true) })
    return () => controller.abort()
  }, [step, planFor, planTry])

  function update(change: Partial<HomeAnswers>) {
    setError('')
    setShortAt(0)
    setAnswers(previous => ({ ...previous, ...change }))
  }

  function go(to: number) {
    moved.current = true
    setError('')
    setShortAt(0)
    setAt(to)
    // A budget set for the whole set is the best first guess for the rest of it.
    if (steps[to] === 'budget' && !answers.budgetTomans && !budgetText && saved.budgetTomans && saved.budgetTomans - kept >= million) {
      typeBudget(String(Math.floor((saved.budgetTomans - kept) / million)))
    }
  }

  function typeBudget(text: string) {
    setBudgetText(text)
    update({ budgetTomans: parseMillions(text) * million })
  }

  // What decides an appliance's size, and so which brands there are.
  const sizes = JSON.stringify([answers.people, answers.area, answers.guests, answers.cooling, answers.screen, answers.stove, answers.vacuum])

  async function readBrands(kind: ApplianceKind) {
    const known = brands[kind]
    if (known?.sizes === sizes && !known.failed) return
    const keep = (value: { list?: HomeBrand[]; failed?: boolean }) =>
      setBrands(current => value.list || value.failed ? current[kind]?.sizes === sizes ? { ...current, [kind]: { sizes, ...value } } : current : { ...current, [kind]: { sizes } })
    keep({})
    await api.homeBrands({ ...sent(), brands: {} }, kind).then(list => keep({ list }), () => keep({ failed: true }))
  }

  function brandLine(kind: ApplianceKind) {
    const chosen = answers.brands[kind]
    const known = brands[kind]?.sizes === sizes ? brands[kind] : undefined
    const name = brands[kind]?.list?.find(brand => brand.code === chosen)?.name ?? chosen
    const choose = (code: string) => {
      const { [kind]: _, ...others } = answers.brands
      update({ brands: code ? { ...others, [kind]: code } : others })
    }
    return <details key={kind} className="step-drive step-maker" data-testid={`brand-${kind}`} onToggle={event => { if (event.currentTarget.open) void readBrands(kind) }}>
      <summary><span>{t(kindName(kind))}</span> <span className="muted"><bdi>{name || t('interview.steps.noPreference')}</bdi></span></summary>
      {!known?.list && !known?.failed && <p className="field-hint" role="status"><span className="spinner" aria-hidden="true" /> {t('homeSet.interview.brandsLoading')}</p>}
      {known?.failed && <p className="field-hint" role="alert">{t('homeSet.interview.brandsFailed')}{' '}
        <button type="button" className="text-button" onClick={() => void readBrands(kind)}>{t('common.retry')}</button></p>}
      {known?.list?.length === 0 && <p className="field-hint">{t('homeSet.interview.brandsNone')}</p>}
      {(known?.list?.length || chosen) && <div className="step-options" role="group" aria-label={t(kindName(kind))}>
        {option(t('interview.steps.noPreference'), !chosen, () => choose(''))}
        {known?.list?.map(brand => option(t('homeSet.interview.brandFrom', { name: brand.name, amount: formatNumber(Math.ceil(brand.fromTomans / million)) }),
          chosen === brand.code, () => choose(brand.code)))}
      </div>}
    </details>
  }

  async function build() {
    if (busy || !ready || !answers.budgetTomans) return
    setError('')
    setShortAt(0)
    setStage(0)
    const controller = new AbortController()
    request.current = controller
    try {
      const value = await api.homeSuggest(sent(), locale, controller.signal)
      if (controller.signal.aborted) return
      moved.current = true
      setResult(value)
    } catch (failure) {
      if (controller.signal.aborted) return
      if (failure instanceof ApiError && failure.code === 'budget_short' && failure.minimumTomans) setShortAt(failure.minimumTomans)
      else {
        const code = errorCode(failure)
        setError(code === 'rate_limited' ? t('homeSet.interview.rateLimited') : code === 'network' ? t('errors.network')
          : code === 'shop_unavailable' || code === 'shops_disabled' ? t('appliances.unavailable') : t('homeSet.interview.failed'))
      }
    } finally {
      if (!controller.signal.aborted) setStage(-1)
    }
  }

  function swap(index: number, product: Appliance) {
    setResult(current => current && {
      ...current,
      items: current.items.map((item, i) => i !== index ? item : {
        ...item, product, why: undefined,
        alternatives: item.alternatives.map(other => other === product ? item.product : other).sort((a, b) => (a.cheapestTomans ?? 0) - (b.cheapestTomans ?? 0)),
      }),
    })
  }

  function use(value: HomeSuggestion) {
    homeSet.put(value.items.map(item => itemFrom(item.kind, item.product, item.why)))
    // The budget for the picks and what was there already; a larger one set before stays.
    homeSet.setBudget(Math.max(saved.budgetTomans ?? 0, kept + value.budgetTomans))
    navigate('/appliances/set')
  }

  const option = (text: string, pressed: boolean, onClick: () => void) => <button key={text} type="button" className="button secondary step-option"
    data-testid="step-option" aria-pressed={pressed} disabled={busy} onClick={onClick}>{text}</button>
  const group = (label: string, options: ReactNode, name: string) => <div className="step-group" role="group" aria-label={label} data-testid={`step-${name}`}>
    <span className="field-hint">{label}</span>
    <div className="step-options">{options}</div>
  </div>

  if (result) {
    const total = result.items.reduce((sum, item) => sum + (item.product.cheapestTomans ?? 0), 0)
    const left = result.budgetTomans - total
    const replaced = result.items.filter(item => inSet(item.kind)).length
    return <section className="container page interview" aria-labelledby="set-result-title">
      <div className="interview-result" data-testid="set-result">
        <header className="interview-summary card">
          <h1 id="set-result-title" ref={heading} tabIndex={-1} className="interview-result-title">{t('homeSet.interview.resultTitle', { total: formatToman(total) })}</h1>
          <p className={left < 0 ? 'field-error' : 'muted'} role="status" data-testid="set-result-left">
            {t(left < 0 ? 'homeSet.interview.resultOver' : 'homeSet.interview.resultLeft', { amount: formatToman(Math.abs(left)) })}
          </p>
          <p className={result.byRules ? 'alert' : 'field-hint'} data-testid={result.byRules ? 'set-by-rules' : undefined}>
            {result.byRules && <Icon name="alert" size="sm" />}<span>{t(result.byRules ? 'homeSet.interview.byRules' : 'homeSet.interview.aiNote')}</span>
          </p>
        </header>
        <ul className="interview-parts">
          {result.items.map((item, index) => <li key={item.kind} className="interview-part" data-testid={`pick-${item.kind}`}>
            <div className="interview-part-head">
              <ProductImage src={item.product.offers.find(offer => offer.image)?.image} size={72} />
              <div>
                <span className="interview-part-category">{t(kindName(item.kind))}{item.choice && <> · {t(choiceKey(item.kind, item.choice, 'name'))}</>}</span>
                <strong id={`pick-${item.kind}`} className="interview-part-name"><bdi>{item.product.title}</bdi></strong>
                {item.otherOrigin && <span className="pill warn">{t('homeSet.interview.otherOrigin')}</span>}
              </div>
            </div>
            <ApplianceOffers offers={item.product.offers} labelledBy={`pick-${item.kind}`} />
            {item.why && <p className="interview-why"><span>{t('homeSet.interview.why')}</span>{item.why}</p>}
            {item.alternatives.length > 0 && <section className="interview-alternatives">
              <h3 className="offers-title">{t('homeSet.interview.others')}</h3>
              <ul>{item.alternatives.map(other => {
                const more = (other.cheapestTomans ?? 0) - (item.product.cheapestTomans ?? 0)
                return <li key={other.ref}><button type="button" className="interview-alternative" data-testid="set-alternative" onClick={() => swap(index, other)}>
                  <span className="interview-alternative-name"><bdi>{other.title}</bdi>
                    <small>{t(more < 0 ? 'homeSet.interview.less' : 'homeSet.interview.more', { amount: formatToman(Math.abs(more)) })}</small></span>
                  <span className="part-choose">{t('homeSet.interview.swap')}</span>
                </button></li>
              })}</ul>
            </section>}
          </li>)}
        </ul>
        {result.leftOut.length > 0 && <section className="interview-tips" data-testid="set-left-out">
          <h2 className="offers-title">{t('homeSet.interview.leftOut')}</h2>
          <ul>{result.leftOut.map(item => <li key={item.kind}>
            <Link href={`/appliances/${item.kind}`}>{t(kindName(item.kind))}</Link>: {t(item.reason === 'budget' ? 'homeSet.interview.leftBudget' : 'homeSet.interview.leftNone')}
          </li>)}</ul>
        </section>}
        {replaced > 0 && <p className="field-hint">{tp('homeSet.interview.replaces', replaced)}</p>}
        <div className="interview-actions">
          <button type="button" className="button primary" data-testid="set-use" onClick={() => use(result)}>{t('homeSet.interview.use')}</button>
          <button type="button" className="button secondary" data-testid="set-edit" onClick={() => { moved.current = true; setAt(0); setResult(undefined) }}>{t('homeSet.interview.edit')}</button>
        </div>
      </div>
    </section>
  }

  let title: string
  let body: ReactNode
  switch (step) {
    case 'home':
      title = t('homeSet.interview.homeTitle')
      body = <>
        {group(t('homeSet.interview.people'), people.map(id => option(t(`homeSet.interview.peopleOf.${id}`), answers.people === id, () => update({ people: id }))), 'people')}
        {group(t('homeSet.interview.area'), areas.map(id => option(t(`homeSet.interview.areaOf.${id}`), answers.area === id, () => update({ area: id }))), 'area')}
        {group(t('homeSet.interview.guests'), [false, true].map(value =>
          option(t(value ? 'homeSet.interview.guestsYes' : 'homeSet.interview.guestsNo'), answers.guests === value, () => update({ guests: value }))), 'guests')}
        <p className="field-hint">{t('homeSet.interview.homeHint')}</p>
      </>
      break
    case 'needs':
      title = t('homeSet.interview.needsTitle')
      body = <>
        <p className="field-hint">{t('homeSet.interview.needsHint')}</p>
        <ul className="need-list">
          {needOrder.map(kind => <li key={kind} data-testid={`need-${kind}`}>
            <span className="need-name"><Icon name={kinds[kind].icon} /><span>{t(kindName(kind))}
              {inSet(kind) && <small>{t('homeSet.interview.already')}</small>}</span></span>
            <span className="need-options" role="group" aria-label={t(kindName(kind))}>
              {wants.map(want => <button key={want} type="button" data-want={want} aria-pressed={(wantOf(kind) ?? 'skip') === want} disabled={busy} onClick={() => {
                touched.current.add(kind)
                const next = { ...answers.wants }
                if (want === 'skip') delete next[kind]
                else next[kind] = want
                update({ wants: next })
              }}>{t(`homeSet.interview.${want}`)}</button>)}
            </span>
          </li>)}
        </ul>
      </>
      break
    case 'details':
      title = t('homeSet.interview.detailsTitle')
      body = asked.map(({ field, kind }) => <div key={field} className="step-group" role="group" aria-label={t(`homeSet.interview.${field}`)} data-testid={`step-${field}`}>
        <span className="field-hint">{t(`homeSet.interview.${field}`)}</span>
        <div className="choice-grid detail-grid">
          {kinds[kind].choices.map(code => {
            // Areas and distances say more to a visitor than BTU and inches.
            const [main, sub] = field === 'cooling' || field === 'screen' ? ['hint', 'name'] as const : ['name', 'hint'] as const
            return <button key={code} type="button" className="choice" data-testid={`${field}-${code}`} aria-pressed={answers[field] === code} disabled={busy}
              onClick={() => update({ [field]: answers[field] === code ? '' : code })}>
              <strong>{t(choiceKey(kind, code, main))}</strong><span>{t(choiceKey(kind, code, sub))}</span>
            </button>
          })}
        </div>
      </div>)
      break
    case 'budget': {
      title = t('homeSet.interview.budgetTitle')
      const typed = parseMillions(budgetText)
      const invalid = budgetText.trim() !== '' && !typed
      // Rounded to 5 million: these are sums of rough prices.
      const guide = (level: HomeLevel) => Math.round((plan?.guide[level] ?? 0) / million / 5) * 5 || 5
      // The level an own amount is nearest to.
      const levelOf = (millions: number): HomeLevel => millions < (guide('economy') + guide('balanced')) / 2 ? 'economy'
        : millions >= (guide('balanced') + guide('premium')) / 2 ? 'premium' : 'balanced'
      body = <>
        <p className="muted">{tp('homeSet.interview.budgetFor', wanted.length)}{kept > 0 && <> {t('homeSet.interview.budgetKept', { amount: formatToman(kept) })}</>}</p>
        {!plan && !planFailed && <p className="field-hint" role="status"><span className="spinner" aria-hidden="true" /> {t('homeSet.interview.guideLoading')}</p>}
        {planFailed && <p className="field-hint" role="alert" data-testid="guide-failed">{t('homeSet.interview.guideFailed')}{' '}
          <button type="button" className="text-button" onClick={() => setPlanTry(value => value + 1)}>{t('common.retry')}</button></p>}
        {plan && <div className="step-levels" data-testid="step-levels">
          {levels.map(level => <button key={level} type="button" className="button secondary step-option step-level" data-testid={`level-${level}`}
            aria-pressed={!budgetText && answers.budgetTomans === guide(level) * million} disabled={busy}
            onClick={() => { setBudgetText(''); update({ budgetTomans: guide(level) * million }) }}>
            <span className="step-level-name">{t(`homeSet.interview.level.${level}`)}</span>
            <span className="step-level-amount">{t('homeSet.interview.budgetAbout', { amount: guide(level) })}</span>
            <span className="step-level-hint">{t(`homeSet.interview.levelHint.${level}`)}</span>
          </button>)}
        </div>}
        {plan && <p className="field-hint">{t('homeSet.interview.budgetGuide')}</p>}
        <div className="field step-budget">
          <label htmlFor="set-step-budget">{t('homeSet.interview.budgetCustom')}</label>
          <input id="set-step-budget" data-testid="step-budget-input" inputMode="numeric" value={budgetText} disabled={busy} aria-invalid={invalid || undefined}
            onChange={event => typeBudget(event.target.value)} />
          {invalid && <span className="field-error">{t('homeSet.interview.budgetHint', { max: formatNumber(maxBudgetMillions) })}</span>}
          {plan && typed > 0 && <span className="field-hint" data-testid="budget-level">{typed < guide('economy')
            ? t('homeSet.interview.budgetLow', { amount: guide('economy') })
            : t('homeSet.interview.budgetLevel', { level: t(`homeSet.interview.level.${levelOf(typed)}`) })}</span>}
        </div>
      </>
      break
    }
    default:
      title = t('homeSet.interview.tasteTitle')
      body = <>
        {group(t('homeSet.interview.origin'), origins.map(id => option(t(`homeSet.interview.originOf.${id || 'any'}`), answers.origin === id, () => update({ origin: id }))), 'origin')}
        <div className="step-group" data-testid="step-brands">
          <span className="field-hint">{t('homeSet.interview.brands')}</span>
          {wanted.map(brandLine)}
        </div>
        {group(t('homeSet.interview.priorities'), priorityIds.map(id => option(t(`homeSet.interview.priority.${id}`), answers.priorities.includes(id),
          () => update({ priorities: answers.priorities.includes(id) ? answers.priorities.filter(other => other !== id) : [...answers.priorities, id] }))), 'priorities')}
        <div className="field">
          <label htmlFor="set-note">{t('homeSet.interview.note')}</label>
          <textarea id="set-note" rows={2} value={answers.note} disabled={busy} placeholder={t('homeSet.interview.notePlaceholder')}
            onChange={event => update({ note: Array.from(event.target.value).slice(0, maxNoteRunes).join('') })} />
        </div>
      </>
  }

  return <section className="container page interview" aria-labelledby="set-interview-title">
    <header className="start-head">
      <Link className="button ghost" href="/appliances/set"><Icon name="back" size="sm" />{t('common.back')}</Link>
      <h1 id="set-interview-title">{t('homeSet.interview.title')}</h1>
      <ListSelect label={t('homeSet.addTo')} disabled={busy} />
    </header>
    <div className="interview-steps card">
      <div className="step-meter">
        <p className="step-progress muted" data-testid="step-progress">{t('homeSet.interview.progress', { current: at + 1, total: steps.length })}</p>
        <span className="progress-track" aria-hidden="true"><i style={{ inlineSize: ((at + 1) / steps.length) * 100 + '%' }} /></span>
      </div>
      <h2 ref={heading} tabIndex={-1} className="step-title">{title}</h2>
      {body}
      {busy && <div className="interview-progress" role="status" data-testid="interview-progress">
        <p className="muted">{t('homeSet.interview.wait')}</p>
        <ol>{working.map((id, index) => <li key={id} className={index < stage ? 'done' : index === stage ? 'now' : undefined}>
          {index < stage ? <Icon name="check" size="sm" /> : index === stage ? <span className="spinner" aria-hidden="true" /> : <span className="interview-pending" aria-hidden="true" />}
          {t(`homeSet.interview.working.${id}`)}
        </li>)}</ol>
      </div>}
      {error && <p className="field-error" role="alert" data-testid="interview-error">{error}</p>}
      {shortAt > 0 && <div className="step-group" role="alert" data-testid="set-budget-short">
        <p className="field-error">{t('homeSet.interview.short', { amount: formatToman(shortAt) })}</p>
        <div className="step-options">
          <button type="button" className="button secondary" onClick={() => go(steps.indexOf('budget'))}>{t('homeSet.interview.shortFix')}</button>
          <button type="button" className="button secondary" onClick={() => go(steps.indexOf('needs'))}>{t('homeSet.interview.needsFix')}</button>
        </div>
      </div>}
      <div className="step-nav">
        {at > 0 && <button type="button" className="button secondary" data-testid="step-back" disabled={busy} onClick={() => go(at - 1)}>{t('homeSet.interview.previous')}</button>}
        {last
          ? <button type="button" className="button primary" data-testid="step-build" disabled={busy || !ready || !answers.budgetTomans} onClick={() => void build()}>{t('homeSet.interview.build')}</button>
          : <button type="button" className="button primary" data-testid="step-next" disabled={busy || !ready} onClick={() => go(at + 1)}>{t('homeSet.interview.next')}</button>}
      </div>
    </div>
  </section>
}
