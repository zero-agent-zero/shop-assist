import { useEffect, useMemo, useRef, useState } from 'react'
import { CaseVisual } from '../components/CaseVisual'
import { useI18n } from '../i18n'
import {
  api, categories, errorCode, isUnauthenticated, ruleCategories,
  type Account, type Category, type Part, type Preset, type Review, type Specs, type Suggestion,
} from '../lib/api'
import {
  amountValue, emptyDraft, fromPreset, fromSelections, isCustomIncomplete, readDraft, rememberDraft,
  resolvedParts, toSelections, type Draft, type DraftPart,
} from '../lib/draft'
import { navigate, useLocation } from '../lib/router'
import { PartStep } from './builder/PartStep'
import { ReviewStep } from './builder/ReviewStep'
import { Summary } from './builder/Summary'
import { SignInForm } from './SignIn'

const reviewIndex = categories.length

export function Builder() {
  const { t, formatToman } = useI18n()
  const { query } = useLocation()
  const [initialId] = useState(() => query.get('id') ?? '')
  const [presetParam] = useState(() => query.get('preset'))
  const [restoredDraft] = useState(() => initialId || presetParam ? null : readDraft())
  const [resuming] = useState(() => query.get('resume') === '1' && restoredDraft !== null)

  const [buildId, setBuildId] = useState(initialId)
  const [draft, setDraft] = useState<Draft>(restoredDraft ?? emptyDraft)
  const [snapshot, setSnapshot] = useState('')
  const [shareToken, setShareToken] = useState<string>()
  const [shareBusy, setShareBusy] = useState(false)
  const [catalog, setCatalog] = useState<Part[]>()
  const [presets, setPresets] = useState<Preset[]>([])
  const [account, setAccount] = useState<Account | null>()
  const [loadError, setLoadError] = useState('')
  const [retry, setRetry] = useState(0)
  const [step, setStep] = useState(() => resuming ? categories.length : 0)
  const [review, setReview] = useState<Review>()
  const [reviewError, setReviewError] = useState('')
  const [suggestions, setSuggestions] = useState<Suggestion[]>()
  const [notice, setNotice] = useState(restoredDraft ? t('builder.draftRestored') : '')
  const [saveNotice, setSaveNotice] = useState('')
  const [saveError, setSaveError] = useState('')
  const [saving, setSaving] = useState(false)
  const [reauth, setReauth] = useState(false)
  const [confirmClear, setConfirmClear] = useState(false)
  const nameInput = useRef<HTMLInputElement>(null)
  const rail = useRef<HTMLElement>(null)

  const selections = useMemo(() => toSelections(draft), [draft])
  const selectionKey = JSON.stringify(selections)
  const dirty = Boolean(buildId) && snapshot !== JSON.stringify(draft)
  const category = categories[step] as Category | undefined

  // Load the catalog, account and (when editing) the saved build together.
  useEffect(() => {
    const controller = new AbortController()
    setLoadError('')
    Promise.all([
      api.catalog(controller.signal),
      api.presets(controller.signal),
      api.me(controller.signal).catch(failure => {
        if (isUnauthenticated(failure)) return null
        throw failure
      }),
      initialId ? api.build(initialId, controller.signal) : Promise.resolve(null),
    ]).then(([parts, ready, current, saved]) => {
      setCatalog(parts)
      setPresets(ready)
      setAccount(current)
      if (saved) {
        const loaded = fromSelections(saved.name, saved.budgetTomans, saved.selections)
        setDraft(loaded)
        setSnapshot(JSON.stringify(loaded))
        setShareToken(saved.shareToken || undefined)
        setStep(reviewIndex)
      } else if (presetParam) {
        const preset = ready.find(item => item.id === presetParam)
        if (preset) {
          setDraft(current => fromPreset(preset, current))
          setNotice(t('builder.presetApplied', { name: t(`presets.${preset.id}.name`) }))
          setStep(reviewIndex)
        }
      }
    }).catch(failure => {
      if (!controller.signal.aborted) setLoadError(t(`errors.${errorCode(failure)}`))
    })
    return () => controller.abort()
  }, [initialId, presetParam, retry])

  // Drop the one-time resume flag from the address after returning from sign-in.
  useEffect(() => {
    if (resuming) navigate('/builder', { replace: true })
  }, [resuming])

  // Keep unsaved guest work in this browser.
  useEffect(() => {
    if (!buildId) rememberDraft(draft)
  }, [draft, buildId])

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  // Server-side review: totals, rules and power for the current selections.
  useEffect(() => {
    if (!catalog) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      api.review(JSON.parse(selectionKey), controller.signal)
        .then(result => { setReview(result); setReviewError('') })
        .catch(failure => { if (!controller.signal.aborted) setReviewError(t(`errors.${errorCode(failure)}`)) })
    }, 160)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [catalog, selectionKey])

  // Fit hints for every option in the current step.
  useEffect(() => {
    if (!catalog || !category) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      api.suggestions(category, JSON.parse(selectionKey), controller.signal)
        .then(setSuggestions)
        .catch(() => { if (!controller.signal.aborted) setSuggestions(undefined) })
    }, 160)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [catalog, category, selectionKey])

  const conflicts = useMemo(() => {
    const flagged = new Set<Category>()
    review?.checks.filter(check => check.status === 'mismatch')
      .forEach(check => ruleCategories[check.rule].forEach(item => draft.parts[item] && flagged.add(item)))
    return [...flagged]
  }, [review, draft.parts])

  const installed: Partial<Record<Category, string>> = {}
  for (const item of categories) {
    const part = draft.parts[item]
    if (part && !isCustomIncomplete(part)) installed[item] = part.source + ':' + part.name
  }
  const installedCount = Object.keys(installed).length

  function goTo(index: number) {
    setStep(Math.max(0, Math.min(reviewIndex, index)))
    setSuggestions(undefined)
    if (window.matchMedia('(max-width: 1023px)').matches) rail.current?.scrollIntoView({ block: 'start' })
  }

  // Keep the current step's chip visible in the horizontal rail on small screens.
  useEffect(() => {
    rail.current?.querySelector('[aria-current="step"]')?.scrollIntoView({ inline: 'nearest', block: 'nearest' })
  }, [step])

  function edit(update: (current: Draft) => Draft) {
    setNotice('')
    setSaveNotice('')
    setDraft(update)
  }

  function setPart(target: Category, part?: DraftPart) {
    edit(current => {
      const parts = { ...current.parts }
      if (part) parts[target] = part
      else delete parts[target]
      return { ...current, parts }
    })
  }

  function choose(part: Part) {
    if (draft.parts[part.category]?.source === part.id) return
    setPart(part.category, { source: part.id, name: '', specs: {}, price: '' })
  }

  function addCustom(target: Category, name: string, specs: Specs) {
    const current = draft.parts[target]
    const sameName = current?.source === 'custom' && current.name.trim() === name
    setPart(target, {
      source: 'custom', name, specs,
      price: sameName ? current.price : '',
      priceEdited: sameName ? current.priceEdited : undefined,
      priceUpdatedAt: sameName ? current.priceUpdatedAt : undefined,
    })
  }

  function setPrice(target: Category, price: string) {
    const current = draft.parts[target]
    if (current) setPart(target, { ...current, price, priceEdited: true, priceUpdatedAt: undefined })
  }

  function applyPreset(preset: Preset) {
    edit(current => fromPreset(preset, current))
    setNotice(t('builder.presetApplied', { name: t(`presets.${preset.id}.name`) }))
    goTo(reviewIndex)
  }

  function clearBuild() {
    edit(current => ({ ...current, parts: {} }))
    setConfirmClear(false)
    setNotice(t('builder.cleared'))
    goTo(0)
  }

  const signInPath = '/signin?next=' + encodeURIComponent('/builder' + (buildId ? '?id=' + buildId : '?resume=1'))

  async function save() {
    setSaveNotice('')
    setSaveError('')
    if (!account) {
      rememberDraft(draft)
      navigate(signInPath)
      return
    }
    if (!draft.name.trim()) {
      setSaveError(t('summary.nameRequired'))
      nameInput.current?.focus()
      return
    }
    const budget = amountValue(draft.budget)
    const badPrice = Object.values(draft.parts).some(part => part && Number.isNaN(amountValue(part.price)))
    if (badPrice || Number.isNaN(budget) || Object.values(draft.parts).some(isCustomIncomplete)) {
      setSaveError(t('summary.fixInputs'))
      return
    }
    setSaving(true)
    try {
      const saved = await api.save(buildId, { name: draft.name.trim(), budgetTomans: budget, selections })
      const loaded = fromSelections(saved.name, saved.budgetTomans, saved.selections)
      if (!buildId) rememberDraft(null)
      setDraft(loaded)
      setSnapshot(JSON.stringify(loaded))
      setReview(saved)
      setShareToken(saved.shareToken || undefined)
      setBuildId(saved.id)
      navigate('/builder?id=' + encodeURIComponent(saved.id), { replace: true })
      setSaveNotice(t('summary.saved'))
    } catch (failure) {
      if (isUnauthenticated(failure)) {
        if (buildId) setReauth(true)
        else {
          rememberDraft(draft)
          navigate(signInPath)
        }
        return
      }
      setSaveError(t(`errors.${errorCode(failure)}`))
    } finally {
      setSaving(false)
    }
  }

  async function resumeAfterSignIn() {
    const current = await api.me()
    if (account && current.phone !== account.phone) {
      navigate('/profile')
      return
    }
    setAccount(current)
    setReauth(false)
    setSaveNotice(t('summary.reauthDone'))
  }

  async function toggleShare(on: boolean) {
    setShareBusy(true)
    setSaveError('')
    try {
      if (on) setShareToken((await api.share(buildId)).shareToken)
      else {
        await api.unshare(buildId)
        setShareToken(undefined)
        setSaveNotice(t('summary.shareRevoked'))
      }
    } catch (failure) {
      setSaveError(t(`errors.${errorCode(failure)}`))
    } finally {
      setShareBusy(false)
    }
  }

  async function copyList() {
    const lines = [t('summary.listHeader', { name: draft.name.trim() || t('summary.unnamed') }), '']
    for (const part of resolvedParts(draft, catalog ?? [])) {
      const price = typeof part.price === 'number' && !Number.isNaN(part.price) ? ' — ' + formatToman(part.price) : ''
      lines.push(`${t(`categories.${part.category}.name`)}: ${part.label}${price}`)
    }
    lines.push('', `${t('summary.total')}: ${formatToman(review?.totalTomans ?? 0)}`)
    try {
      await navigator.clipboard.writeText(lines.join('\n'))
      setSaveNotice(t('summary.copiedList'))
    } catch {
      setSaveError(t('errors.internal_error'))
    }
  }

  const stepLabel = t('builder.stepOf', { current: step + 1, total: reviewIndex + 1 })
  const psuWattage = (() => {
    const part = draft.parts.power
    if (!part) return undefined
    return catalog?.find(item => item.id === part.source)?.specs.wattage ?? part.specs.wattage
  })()

  if (loadError) {
    return <section className="container page narrow empty-state">
      <p className="field-error" role="alert">{loadError}</p>
      {initialId && account === null
        ? <a className="button primary" href={signInPath}>{t('nav.signIn')}</a>
        : <button className="button primary" type="button" onClick={() => setRetry(value => value + 1)}>{t('common.retry')}</button>}
    </section>
  }
  if (!catalog) {
    return <section className="container page"><p role="status" className="loading">{t('common.loading')}</p></section>
  }

  return <section className="builder">
    <div className="container builder-head">
      <div>
        <h1>{draft.name.trim() || t('builder.title')}</h1>
        <p className="builder-progress">{t('builder.caseLabel', { count: installedCount, total: categories.length })}</p>
      </div>
      {installedCount > 0 && (confirmClear
        ? <div className="inline-confirm" role="group" aria-label={t('builder.clearConfirm')}>
          <span>{t('builder.clearConfirm')}</span>
          <button type="button" className="button danger small" onClick={clearBuild}>{t('builder.clearYes')}</button>
          <button type="button" className="button ghost small" onClick={() => setConfirmClear(false)}>{t('common.cancel')}</button>
        </div>
        : <button type="button" className="text-button" onClick={() => setConfirmClear(true)}>{t('builder.clear')}</button>)}
    </div>

    {notice && <div className="container"><p className="notice banner" role="status">{notice}</p></div>}
    {reauth && <div className="container"><section className="account-panel reauth" aria-labelledby="reauth-title">
      <h2 id="reauth-title">{t('summary.reauthTitle')}</h2>
      <p>{t('summary.reauthBody')}</p>
      <SignInForm initialPhone={account?.phone} onVerified={resumeAfterSignIn} />
    </section></div>}

    <div className="container builder-grid">
      <nav className="step-rail" ref={rail} aria-label={t('builder.stepsLabel')}>
        <ol>
          {categories.map((item, index) => {
            const part = resolvedParts(draft, catalog).find(entry => entry.category === item)
            const state = conflicts.includes(item) ? 'conflict' : installed[item] ? 'done' : 'empty'
            return <li key={item}>
              <button type="button" className={'rail-step is-' + state} aria-current={step === index ? 'step' : undefined} onClick={() => goTo(index)}>
                <span className="rail-tag" dir="ltr">{t(`categories.${item}.tag`)}</span>
                <span className="rail-text">
                  <span className="rail-name">{t(`categories.${item}.name`)}</span>
                  <bdi className="rail-part">{part?.label ?? ''}</bdi>
                </span>
              </button>
            </li>
          })}
          <li>
            <button type="button" className="rail-step is-review" aria-current={step === reviewIndex ? 'step' : undefined} onClick={() => goTo(reviewIndex)}>
              <span className="rail-tag" dir="ltr">{t('builder.reviewTag')}</span>
              <span className="rail-text"><span className="rail-name">{t('builder.reviewStep')}</span></span>
            </button>
          </li>
        </ol>
      </nav>

      <div className="step-panel">
        {step === 0 && installedCount === 0 && !buildId && presets.length > 0 && <section className="start-picker" aria-labelledby="start-title">
          <h2 id="start-title">{t('builder.startTitle')}</h2>
          <div className="start-options">
            {presets.map(preset => <button key={preset.id} type="button" className="start-option" onClick={() => applyPreset(preset)}>
              <span className="start-name">{t(`presets.${preset.id}.name`)}</span>
              <span className="start-use">{t(`presets.${preset.id}.use`)}</span>
            </button>)}
          </div>
        </section>}

        {category
          ? <PartStep key={category} category={category} parts={catalog.filter(part => part.category === category)}
            selected={draft.parts[category]} suggestions={suggestions} stepLabel={stepLabel} isFirst={step === 0}
            onChoose={choose} onCustom={(name, specs) => addCustom(category, name, specs)}
            onRemove={() => setPart(category, undefined)} onPrice={price => setPrice(category, price)}
            onBack={() => goTo(step - 1)} onNext={() => goTo(step + 1)} />
          : <ReviewStep draft={draft} catalog={catalog} stepLabel={stepLabel} nameInput={nameInput}
            signedIn={Boolean(account)} saving={saving} savedId={buildId} dirty={dirty}
            share={{ token: shareToken, busy: shareBusy }} notice={saveNotice} error={saveError}
            onName={name => edit(current => ({ ...current, name }))} onPrice={setPrice}
            onEdit={target => goTo(categories.indexOf(target))} onSave={save}
            onShare={() => toggleShare(true)} onUnshare={() => toggleShare(false)} onCopyList={copyList}
            onBack={() => goTo(reviewIndex - 1)} />}
      </div>

      <aside className="builder-side" aria-label={t('summary.title')}>
        <div className="case-frame">
          <CaseVisual installed={installed} conflicts={conflicts} active={category}
            label={installedCount === categories.length ? t('builder.caseComplete') : t('builder.caseLabel', { count: installedCount, total: categories.length })}
            partLabel={(item, isIn) => isIn ? t('builder.editPart', { name: t(`categories.${item}.name`) }) : t('builder.emptySlot', { name: t(`categories.${item}.name`) })}
            onSelect={item => goTo(categories.indexOf(item))} />
        </div>
        <Summary review={review} reviewError={reviewError} budget={draft.budget}
          onBudget={budget => edit(current => ({ ...current, budget }))}
          partCount={installedCount} totalParts={categories.length} psuWattage={psuWattage} />
        {step !== reviewIndex && <button type="button" className="button secondary wide" onClick={() => goTo(reviewIndex)}>{t('builder.toReview')}</button>}
      </aside>
    </div>

    <div className="mobile-bar">
      <div>
        <span>{t('summary.total')}</span>
        <strong className="money">{review && review.missingPrices < installedCount ? formatToman(review.totalTomans) : '—'}</strong>
      </div>
      {step < reviewIndex
        ? <button type="button" className="button primary" onClick={() => goTo(step + 1)}>{step === reviewIndex - 1 ? t('builder.toReview') : t('common.next')}</button>
        : <button type="button" className="button primary" disabled={saving} onClick={save}>{account ? t('summary.save') : t('summary.signInToSave')}</button>}
    </div>
  </section>
}
