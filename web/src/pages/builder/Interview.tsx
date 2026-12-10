import { useEffect, useRef, useState } from 'react'
import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import {
  api, errorCode, type Alternative, type Category, type Needs, type Part, type Selection, type SuggestResult, type Turn,
} from '../../lib/api'
import { withAlternative } from '../../lib/draft'

type Message = {
  role: Turn['role']; text: string; /** Part of the transcript the server sees. */ sent: boolean
  /** Answers the visitor can tap instead of typing. */ options?: string[]
}

const maxAsks = 4
const maxRunes = 600
const runes = (value: string) => Array.from(value).length
const progressKeys = ['interview.progressNeeds', 'interview.progressPrices', 'interview.progressPick', 'interview.progressCheck'] as const
const errorKeys: Record<string, 'interview.busy' | 'interview.rateLimited' | 'interview.unavailable' | 'errors.invalid_origin' | 'interview.brandUnavailable'> = {
  ai_busy: 'interview.busy', rate_limited: 'interview.rateLimited', invalid_origin: 'errors.invalid_origin',
  brand_unavailable: 'interview.brandUnavailable',
}
const useKeys = ['interview.useGaming', 'interview.useWork', 'interview.useOffice', 'interview.useMixed'] as const
const tipIds = ['ups', 'upgrade_psu', 'left_over'] as const
const brandNames: Record<string, string> = { intel: 'Intel', amd: 'AMD', nvidia: 'Nvidia' }

/** Consecutive visitor messages become one turn, so the server always sees alternating roles. */
function transcript(messages: Message[], dropTrailingAsk = false): Turn[] {
  const turns: Turn[] = []
  const sent = messages.filter(message => message.sent)
  if (dropTrailingAsk && sent[sent.length - 1]?.role === 'assistant') sent.pop()
  for (const message of sent) {
    const last = turns[turns.length - 1]
    if (last && last.role === message.role) last.text += '\n' + message.text
    else turns.push({ role: message.role, text: message.text })
  }
  return turns
}

function priceOf(selection: Selection) {
  return selection.priceSource === 'digikala' && selection.digikala ? selection.digikala.priceTomans : selection.priceTomans
}

/** The "Help me choose" chat and its suggested build. */
export function Interview({ catalog, onUse, onCancel }: {
  catalog: Part[]
  onUse: (result: SuggestResult) => Promise<void>
  onCancel: () => void
}) {
  const { t, locale, formatToman, formatNumber } = useI18n()
  const opening = (): Message => ({ role: 'assistant', text: t('interview.opening'), sent: false, options: useKeys.map(key => t(key)) })
  const [messages, setMessages] = useState<Message[]>(() => [opening()])
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [step, setStep] = useState(-1)
  const [error, setError] = useState('')
  const [result, setResult] = useState<SuggestResult>()
  const [using, setUsing] = useState(false)
  const [checking, setChecking] = useState(false)
  const swaps = useRef(0)
  const pending = useRef<Needs | undefined>(undefined)
  const [asked, setAsked] = useState<Needs>()
  const input = useRef<HTMLInputElement>(null)
  const controller = useRef<AbortController | undefined>(undefined)
  const log = useRef<HTMLDivElement>(null)

  useEffect(() => () => controller.current?.abort(), [])
  useEffect(() => {
    if (log.current) log.current.scrollTop = log.current.scrollHeight
  }, [messages, busy])
  // The server answers a suggest once, so the progress list advances on a timer and holds on the last step.
  useEffect(() => {
    if (step < 0 || step >= progressKeys.length - 1) return
    const timer = window.setTimeout(() => setStep(value => Math.min(value + 1, progressKeys.length - 1)), 4000)
    return () => window.clearTimeout(timer)
  }, [step])

  useEffect(() => { if (!busy) input.current?.focus() }, [busy])

  // The server joins nothing: consecutive visitor messages are merged client-side, so they share the 600-rune limit.
  const sentMessages = messages.filter(message => message.sent)
  let used = 0
  for (let at = sentMessages.length - 1; at >= 0 && sentMessages[at].role === 'visitor'; at--) used += runes(sentMessages[at].text) + 1
  const allowance = Math.max(0, maxRunes - used)
  const asks = messages.filter(message => message.sent && message.role === 'assistant').length
  const hasVisitor = messages.some(message => message.role === 'visitor')
  const last = messages[messages.length - 1]

  function fail(code: string, all: Message[]) {
    if (code === 'budget_needed') {
      setMessages([...all, { role: 'assistant', text: t('interview.budgetNeeded'), sent: false }])
      return
    }
    setError(t(errorKeys[code] ?? 'interview.unavailable'))
  }

  async function suggest(needs: Needs, all: Message[], signal: AbortSignal) {
    setStep(0)
    pending.current = needs
    setAsked(needs)
    try {
      setResult(await api.interviewSuggest(needs, locale, signal))
      pending.current = undefined
    } catch (failure) {
      if (signal.aborted) return
      const code = errorCode(failure)
      if (code === 'budget_needed') pending.current = undefined
      fail(code, all)
    } finally {
      if (!signal.aborted) { setStep(-1); setBusy(false) }
    }
  }

  async function send(forceSuggest: boolean, tapped?: string) {
    const value = (tapped ?? text).trim()
    if (busy || (!value && !forceSuggest) || runes(value) > allowance) return
    if (!value && pending.current) {
      // A suggest that failed is retried as it was, without another chat call.
      setError('')
      setBusy(true)
      controller.current?.abort()
      const retry = new AbortController()
      controller.current = retry
      await suggest(pending.current, messages, retry.signal)
      return
    }
    pending.current = undefined
    const all = value ? [...messages, { role: 'visitor' as const, text: value, sent: true }] : messages
    setMessages(all)
    setText('')
    setError('')
    setBusy(true)
    controller.current?.abort()
    const next = new AbortController()
    controller.current = next
    try {
      const answer = await api.interviewChat(transcript(all, forceSuggest && !value), locale, forceSuggest || asks >= maxAsks, next.signal)
      if (next.signal.aborted) return
      if (answer.needs) {
        await suggest(answer.needs, all, next.signal)
        return
      }
      if (answer.ask) setMessages([...all, { role: 'assistant', text: answer.ask, sent: true, options: answer.options }])
      setBusy(false)
    } catch (failure) {
      if (next.signal.aborted) return
      fail(errorCode(failure), all)
      setBusy(false)
    }
  }

  function restart() {
    controller.current?.abort()
    setMessages([opening()])
    setAsked(undefined)
    setText('')
    setError('')
    setResult(undefined)
    swaps.current++
    setChecking(false)
    pending.current = undefined
    setBusy(false)
    setStep(-1)
  }

  async function use(value: SuggestResult) {
    if (using) return
    setUsing(true)
    setError('')
    try { await onUse(value) } catch { setError(t('interview.unavailable')); setUsing(false) }
  }

  async function swap(category: Category, index: number) {
    if (!result || checking) return
    const options = result.alternatives[category] ?? []
    const chosen = options[index]
    const current = result.selections.find(selection => selection.category === category)
    if (!chosen || !current) return
    // The pick that was swapped out stays on offer, priced against the new pick.
    const swapped: Alternative[] = options.map((option, at) => at === index
      ? { selection: current, deltaTomans: -chosen.deltaTomans }
      : { ...option, deltaTomans: option.deltaTomans - chosen.deltaTomans })
    const next = withAlternative(result, category, chosen)
    // The server checked each alternative alone; the combination of swaps is checked again before it is shown.
    const id = ++swaps.current
    setChecking(true)
    setError('')
    try {
      const review = await api.review(next.selections)
      if (id !== swaps.current) return
      const rules = review.checks.filter(check => check.status === 'mismatch').map(check => check.rule as string)
      const kept = (result.failures ?? []).filter(failure => failure === 'display_output')
      const failures = [...rules, ...kept, ...(next.failures ?? []).filter(failure => failure === 'budget')]
      setResult({
        ...next, review, failures: failures.length ? failures : undefined, passing: failures.length === 0,
        alternatives: { ...next.alternatives, [category]: swapped },
      })
    } catch {
      if (id === swaps.current) setError(t('interview.unavailable'))
    } finally {
      if (id === swaps.current) setChecking(false)
    }
  }

  function nameOf(selection: Selection) {
    const part = catalog.find(item => item.id === selection.catalogId)
    if (part) return `${part.manufacturer} ${part.model}`
    return selection.customName || selection.digikala?.title || '—'
  }

  function delta(amount: number) {
    return <bdi>{t('interview.delta', { amount: `${amount < 0 ? '−' : '+'}${formatToman(Math.abs(amount))}` })}</bdi>
  }

  if (result) {
    return <section className="container page interview" aria-labelledby="interview-title">
      <div className="interview-result card" data-testid="interview-result">
        <h1 id="interview-title" className="interview-result-title">
          {t('interview.resultTitle', { total: formatToman(result.totalTomans), budget: formatToman(result.budgetTomans) })}
        </h1>
        {asked && <p className="interview-prefs muted" data-testid="interview-prefs">
          {t('interview.tier', { tier: t(`interview.tiers.${asked.tier ?? 'balanced'}`) })}
          {[asked.cpuBrand, asked.gpuBrand].filter(brand => brand && brandNames[brand])
            .map(brand => <span key={brand}> · <bdi>{brandNames[brand!]}</bdi></span>)}
        </p>}
        <ul className="interview-parts">
          {result.selections.map(selection => {
            const price = priceOf(selection)
            const options = result.alternatives[selection.category] ?? []
            const why = result.why[selection.category]
            return <li key={selection.category} className="interview-part" data-testid={`interview-part-${selection.category}`}>
              <div className="interview-part-head">
                <span className="interview-part-category">{t(`categories.${selection.category}.name`)}</span>
                <strong className="interview-part-name"><bdi>{nameOf(selection)}</bdi></strong>
                {selection.aiFields?.length ? <span className="ai-mark" role="img" title={t('builder.ai.mark')} aria-label={t('builder.ai.mark')}>✨</span> : null}
              </div>
              <div className="interview-part-meta">
                {price !== null && price !== undefined ? <span className="money"><bdi>{formatToman(price)}</bdi></span> : <span className="muted">{t('builder.price.unavailable')}</span>}
                {selection.digikala && (selection.digikala.inStock
                  ? <span className="pill ok">{t('interview.inStock')}</span>
                  : <span className="pill warn">{t('builder.price.outOfStock')}</span>)}
              </div>
              {why && <p className="interview-why" data-testid="interview-why"><span>{t('interview.why')}: </span>{why}</p>}
              {options.length > 0 && <div className="interview-alternatives">
                <span className="field-hint">{t('interview.alternatives')}</span>
                {options.map((option, index) => <button key={index} type="button" className="button secondary interview-alternative"
                  data-testid="interview-alternative" disabled={checking} onClick={() => void swap(selection.category, index)}>
                  <bdi>{nameOf(option.selection)}</bdi> <small>{delta(option.deltaTomans)}</small>
                </button>)}
              </div>}
            </li>
          })}
        </ul>
        {result.tips?.some(tip => (tipIds as readonly string[]).includes(tip)) && <div className="interview-tips">
          <span className="field-hint">{t('interview.tips')}</span>
          <ul data-testid="interview-tips">
            {result.tips.filter((tip): tip is typeof tipIds[number] => (tipIds as readonly string[]).includes(tip))
              .map(tip => <li key={tip}>{t(`interview.tip.${tip}`)}</li>)}
          </ul>
        </div>}
        {error && <p className="field-error" role="alert" data-testid="interview-error">{error}</p>}
        {result.shortTomans > 0 && <p className="pill warn interview-short" data-testid="interview-short">
          {t('interview.short', { amount: formatNumber(result.shortTomans) })}
        </p>}
        {result.passing
          ? <p className="pill ok interview-checks"><Icon name="check" size="sm" />{t('landing.presetChecks')}</p>
          : <p className="pill bad interview-checks" role="alert">{t('interview.failed')}</p>}
        <div className="interview-actions">
          <button type="button" className="button primary" data-testid="interview-use" disabled={using || checking} onClick={() => void use(result)}>{t('interview.use')}</button>
          <button type="button" className="button secondary" data-testid="interview-restart" onClick={restart}>{t('interview.restart')}</button>
        </div>
      </div>
    </section>
  }

  return <section className="container page interview" aria-labelledby="interview-title">
    <header className="start-head">
      <button type="button" className="button ghost" onClick={onCancel}><Icon name="back" size="sm" />{t('common.back')}</button>
      <h1 id="interview-title">{t('interview.startTitle')}</h1>
    </header>
    <div className="interview-chat card">
      <div className="interview-log" ref={log} role="log" aria-live="polite">
        {messages.map((message, index) => <p key={index} className="interview-message" data-testid="interview-message" data-role={message.role}>
          {message.text}
        </p>)}
      </div>
      {!busy && last?.role === 'assistant' && last.options?.length ? <div className="interview-options">
        {last.options.map(option => <button key={option} type="button" className="button secondary interview-option"
          data-testid="interview-option" onClick={() => void send(false, option)}>{option}</button>)}
      </div> : null}
      {step >= 0 && <ol className="interview-progress" data-testid="interview-progress">
        {progressKeys.map((key, index) => <li key={key} className={index < step ? 'done' : index === step ? 'now' : undefined}>
          {index < step ? <Icon name="check" size="sm" /> : index === step ? <span className="spinner" aria-hidden="true" /> : <span className="interview-pending" aria-hidden="true" />}
          {t(key)}
        </li>)}
      </ol>}
      {error && <p className="field-error" role="alert" data-testid="interview-error">{error}</p>}
      <form className="interview-form" onSubmit={event => { event.preventDefault(); void send(false) }}>
        <input data-testid="interview-input" value={text} onChange={event => setText(Array.from(event.target.value).slice(0, allowance).join(''))} disabled={busy} ref={input}
          placeholder={t('interview.placeholder')} aria-label={t('interview.placeholder')} />
        <button type="submit" className="button primary" data-testid="interview-send" disabled={busy || !text.trim()}>{t('interview.send')}</button>
      </form>
      <button type="button" className="button secondary interview-suggest-now" data-testid="interview-suggest-now"
        disabled={busy || !hasVisitor} onClick={() => void send(true)}>{t('interview.suggestNow')}</button>
    </div>
  </section>
}
