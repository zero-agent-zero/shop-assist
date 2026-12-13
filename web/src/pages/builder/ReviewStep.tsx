import { useEffect, useRef, useState, type FormEvent, type RefObject } from 'react'
import { Icon } from '../../components/Icon'
import { ShopBadge } from '../../components/Shop'
import { useI18n } from '../../i18n'
import { categories, requiredCategories, ruleCategories, shopSubtotal, type Part, type Review } from '../../lib/api'
import { driveSlots, resolvedParts, slotId, type Draft, type Slot } from '../../lib/draft'
import { SignInForm } from '../SignIn'
import { AmountField } from './fields'
import { CheaperHint, type ShopActions } from './PartStep'
import { BuyLink } from '../../components/Offers'
import { OtherOffers } from '../../components/OtherOffers'
import { ProductImage } from './ShopPicker'
import { PriceBreakdown } from './PriceBreakdown'

export type ShareState = { token?: string; busy: boolean }

export function ReviewStep({ draft, catalog, review, shopActions, stepLabel, nameInput, signedIn, signInOpen, saving, reading, savedId, dirty, share, notice, error,
  onName, onPrice, onEdit, onSave, onSignedIn, onCancelSignIn, onShare, onUnshare, onCopyList, onBack }: {
  draft: Draft
  catalog: Part[]
  review?: Review
  shopActions: ShopActions
  stepLabel: string
  nameInput: RefObject<HTMLInputElement | null>
  signedIn: boolean
  signInOpen: boolean
  saving: boolean
  /** A spec read is running: saving waits for it. */
  reading: boolean
  savedId: string
  dirty: boolean
  share: ShareState
  notice: string
  error: string
  onName: (name: string) => void
  onPrice: (slot: Slot, price: string) => void
  onEdit: (slot: Slot) => void
  onSave: () => void
  onSignedIn: () => Promise<void>
  onCancelSignIn: () => void
  onShare: () => void
  onUnshare: () => void
  onCopyList: () => void
  onBack: () => void
}) {
  const { t, tp, formatToman, formatDate } = useI18n()
  const [copied, setCopied] = useState(false)
  const [updating, setUpdating] = useState<Slot | 'all' | null>(null)
  const [priceMessage, setPriceMessage] = useState('')
  const signInBox = useRef<HTMLDivElement>(null)
  const resolvedList = resolvedParts(draft, catalog)
  const filled = new Set(resolvedList.map(part => part.category))
  const driveCount = resolvedList.filter(part => part.category === 'storage').length
  const shareUrl = share.token ? `${location.origin}/share/${share.token}` : ''
  const conflicts = review?.checks.filter(check => check.status === 'mismatch') ?? []
  const missing = requiredCategories.filter(category => !filled.has(category))
  const shopParts = resolvedList.map(part => part.slot).filter(slot => signedQuote(slot))
  const hasPrices = review ? shopSubtotal(review.prices).count + review.prices.manualCount + review.missingPrices > 0 : false

  function signedQuote(slot: Slot) {
    const part = draft.parts[slot]
    return part?.signed
  }

  /** The price of every unit together, for a part the build holds more than one of. */
  function lineTotal(part: (typeof resolvedList)[number]) {
    if (part.quantity <= 1 || typeof part.lineTotal !== 'number' || Number.isNaN(part.lineTotal)) return null
    return <span className="line-total">{t('builder.lineTotal', { amount: formatToman(part.lineTotal) })}</span>
  }

  async function updatePrices(targets: Slot[], key: Slot | 'all') {
    setUpdating(key)
    setPriceMessage('')
    try {
      setPriceMessage(await shopActions.onUpdate(targets))
    } finally {
      setUpdating(null)
    }
  }

  useEffect(() => {
    if (signInOpen) signInBox.current?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  }, [signInOpen])

  function submit(event: FormEvent) {
    event.preventDefault()
    onSave()
  }

  async function copyLink() {
    try {
      await navigator.clipboard.writeText(shareUrl)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return <section className="part-step review-step" aria-labelledby="step-title">
    <header className="step-head">
      <p className="step-count">{stepLabel}</p>
      <h2 id="step-title">{t('builder.reviewStep')}</h2>
      <p className="step-hint">{t('builder.reviewHint')}</p>
    </header>

    {/* What still needs attention, with a direct way to fix each item. */}
    {conflicts.length > 0 ? <div className="review-status is-bad" role="status">
      <Icon name="alert" />
      <div>
        <strong>{tp('checks.conflicts', conflicts.length)}</strong>
        <ul>{conflicts.map(check => <li key={check.rule}>
          {t(`checks.${check.rule}.name`)}
          <button type="button" className="text-button" onClick={() => onEdit(ruleCategories[check.rule][0])}>{t('builder.fix')}</button>
        </li>)}</ul>
      </div>
    </div> : missing.length > 0 ? <div className="review-status is-warn" role="status">
      <Icon name="info" />
      <div>
        <strong>{tp('builder.missingRequired', missing.length)}</strong>
        <ul>{missing.map(category => <li key={category}>
          {t(`categories.${category}.name`)}
          <button type="button" className="text-button" onClick={() => onEdit(category)}>{t('builder.choose')}</button>
        </li>)}</ul>
      </div>
    </div> : <div className="review-status is-ok" role="status">
      <Icon name="shield" />
      <div><strong>{t('builder.readyTitle')}</strong><p>{t('builder.readyBody')}</p></div>
    </div>}

    {(hasPrices || shopParts.length > 0) && <div className="review-prices card">
      {review && <PriceBreakdown prices={review.prices} missing={review.missingPrices} />}
      {shopActions.enabled && shopParts.length > 0 && <button type="button" className="button secondary small" data-testid="digikala-update-all"
        disabled={updating !== null} onClick={() => updatePrices(shopParts, 'all')}>
        {updating === 'all' ? t('builder.price.updating') : t('builder.price.updateAll')}
      </button>}
      <p className={priceMessage ? 'field-error' : 'visually-hidden'} role="status">{priceMessage}</p>
    </div>}

    <h3 className="block-title">{t('builder.partsTitle')}</h3>
    <ul className="review-list">
      {categories.flatMap(category => {
        const rows = resolvedList.filter(part => part.category === category)
        if (rows.length === 0) return [<li key={category} className="is-missing">
          <div className="review-part">
            <span className="review-category">{t(`categories.${category}.name`)}</span>
            <span className="review-name muted">{t('builder.notChosen')}</span>
          </div>
          <button type="button" className="button secondary small" onClick={() => onEdit(category)}
            aria-label={t('builder.choose') + ' — ' + t(`categories.${category}.name`)}>{t('builder.choose')}</button>
        </li>]
        return rows.map(part => {
          const slot = part.slot
          const signed = signedQuote(slot)
          const priceUpdatedAt = draft.parts[slot]?.priceUpdatedAt
          const name = category === 'storage' && driveCount > 1
            ? `${t(`categories.${category}.name`)} (${t('builder.drive', { n: driveSlots.indexOf(slot) + 1 })})`
            : t(`categories.${category}.name`)
          const offer = signed?.offer
          return <li key={slot} className="is-filled" data-testid="review-row">
            <div className="review-head">
              <ProductImage src={offer?.image || part.catalogPart?.image} size={56} />
              <div className="review-part">
                <span className="review-category">{name}</span>
                <span><bdi className="review-name">{part.label}</bdi>
                  {part.quantity > 1 && <> <span className="times">{t('summary.times', { n: part.quantity })}</span></>}</span>
              </div>
              <button type="button" className="button ghost small" onClick={() => onEdit(slot)}
                aria-label={t('builder.change') + ' — ' + name}>
                <Icon name="edit" size="sm" />{t('builder.change')}
              </button>
            </div>
            {offer ? <div className="review-dk">
              <div className="shop-card">
                <div className="shop-card-price">
                  <ShopBadge code={offer.shop} />
                  {offer.priceTomans !== null
                    ? <strong className="price">{formatToman(offer.priceTomans)}</strong>
                    : <span className="muted">{t('builder.price.unavailable')}</span>}
                  {!offer.inStock && <span className="pill warn">{t('builder.price.outOfStock')}</span>}
                  {lineTotal(part)}
                  <span className="field-hint">{offer.priceTomans !== null
                    ? t('builder.price.fetchedAt', { date: formatDate(offer.fetchedAt) })
                    : t('builder.price.checkedAt', { date: formatDate(offer.checkedAt) })}</span>
                </div>
                <div className="review-actions">
                  {shopActions.enabled
                    ? <button type="button" className="text-button" data-testid="digikala-update" disabled={updating !== null}
                      onClick={() => updatePrices([slot], slot)}>
                      <Icon name="refresh" size="sm" />{updating === slot ? t('builder.price.updating') : t('builder.price.update')}
                      <span className="visually-hidden"> — {name}</span>
                    </button>
                    : <button type="button" className="text-button" onClick={() => shopActions.onManual(slot)}>
                      {t('builder.price.useManual')}<span className="visually-hidden"> — {name}</span>
                    </button>}
                  <BuyLink shop={offer.shop} url={offer.url} available={offer.inStock && offer.priceTomans !== null} strong productName={part.label} />
                </div>
              </div>
              <CheaperHint slot={slot} actions={shopActions} name={name} />
              <OtherOffers current={offer} />
            </div>
              : <div className="review-manual">
                <AmountField id={'review-price-' + slotId(slot)} label={t('builder.price.amount')} value={draft.parts[slot]?.price ?? ''}
                  onChange={value => onPrice(slot, value)}
                  note={priceUpdatedAt ? t('builder.price.updated', { date: formatDate(priceUpdatedAt) }) : undefined} />
                {lineTotal(part)}
              </div>}
          </li>
        })
      })}
    </ul>

    <form className="save-card card" onSubmit={submit} noValidate>
      <h3>{savedId ? t('summary.saveTitleSaved') : t('summary.saveTitle')}</h3>
      <div className="field">
        <label htmlFor="build-name">{t('summary.name')}</label>
        <input ref={nameInput} id="build-name" value={draft.name} dir="auto" maxLength={100}
          placeholder={t('summary.namePlaceholder')} onChange={event => onName(event.target.value)} disabled={saving}
          aria-invalid={error === t('summary.nameRequired') || undefined} aria-describedby={error ? 'save-error' : undefined} />
      </div>
      {error && <p className="field-error" id="save-error" role="alert">{error}</p>}
      {!signInOpen && <>
        {!signedIn && <p className="field-hint"><Icon name="info" size="sm" className="inline-icon" />{t('summary.guestNote')}</p>}
        <div className="save-actions">
          <button type="submit" className="button primary large" disabled={saving || reading}>
            {saving ? t('summary.saving') : reading ? t('builder.ai.waitToSave') : signedIn ? t('summary.save') : t('summary.signInToSave')}
          </button>
          <button type="button" className="button ghost" onClick={onCopyList}><Icon name="copy" size="sm" />{t('summary.copyList')}</button>
        </div>
      </>}
      {notice && <p className="notice" role="status"><Icon name="check" size="sm" /><span>{notice}</span></p>}
    </form>

    {signInOpen && <div className="signin-inline card" ref={signInBox}>
      <h3>{t('summary.signInTitle')}</h3>
      <p className="muted">{t('summary.signInBody')}</p>
      <SignInForm onVerified={onSignedIn} />
      <button type="button" className="text-button quiet" onClick={onCancelSignIn}>{t('common.cancel')}</button>
    </div>}

    <section className="share-card card" aria-labelledby="share-title">
      <h3 id="share-title"><Icon name="link" size="sm" />{t('summary.share')}</h3>
      {!savedId || dirty ? <p className="field-hint">{t('summary.shareSaveFirst')}</p> : share.token ? <>
        <p className="field-hint">{t('summary.shareNote')}</p>
        <div className="share-row">
          <input readOnly dir="ltr" value={shareUrl} aria-label={t('summary.share')} onFocus={event => event.target.select()} />
          <button type="button" className="button secondary" onClick={copyLink}><Icon name="copy" size="sm" />{copied ? t('summary.shareCopied') : t('summary.shareCopy')}</button>
        </div>
        <button type="button" className="text-button danger" disabled={share.busy} onClick={onUnshare}>{t('summary.shareRevoke')}</button>
      </> : <>
        <p className="field-hint">{t('summary.shareNote')}</p>
        <button type="button" className="button secondary" disabled={share.busy} onClick={onShare}>{t('summary.shareCreate')}</button>
      </>}
    </section>

    <div className="step-nav">
      <button type="button" className="button ghost" onClick={onBack}><Icon name="back" />{t('common.back')}</button>
    </div>
  </section>
}
