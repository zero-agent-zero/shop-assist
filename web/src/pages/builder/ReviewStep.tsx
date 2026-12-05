import { useState, type FormEvent, type RefObject } from 'react'
import { useI18n } from '../../i18n'
import { categories, type Category, type Part } from '../../lib/api'
import { resolvedParts, type Draft } from '../../lib/draft'
import { AmountField } from './fields'

export type ShareState = { token?: string; busy: boolean }

export function ReviewStep({ draft, catalog, stepLabel, nameInput, signedIn, saving, savedId, dirty, share, notice, error,
  onName, onPrice, onEdit, onSave, onShare, onUnshare, onCopyList, onBack }: {
  draft: Draft
  catalog: Part[]
  stepLabel: string
  nameInput: RefObject<HTMLInputElement | null>
  signedIn: boolean
  saving: boolean
  savedId: string
  dirty: boolean
  share: ShareState
  notice: string
  error: string
  onName: (name: string) => void
  onPrice: (category: Category, price: string) => void
  onEdit: (category: Category) => void
  onSave: () => void
  onShare: () => void
  onUnshare: () => void
  onCopyList: () => void
  onBack: () => void
}) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  const resolved = new Map(resolvedParts(draft, catalog).map(part => [part.category, part]))
  const shareUrl = share.token ? `${location.origin}/share/${share.token}` : ''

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
    </header>

    <ul className="review-list">
      {categories.map(category => {
        const part = resolved.get(category)
        return <li key={category} className={part ? 'is-filled' : 'is-missing'}>
          <span className="review-tag" dir="ltr">{t(`categories.${category}.tag`)}</span>
          <div className="review-part">
            <span className="review-category">{t(`categories.${category}.name`)}</span>
            {part ? <bdi className="review-name">{part.label}</bdi> : <span className="review-name muted">—</span>}
          </div>
          {part && <div className="review-price">
            <AmountField id={'review-price-' + category} hideLabel label={`${t('builder.price.label')} — ${t(`categories.${category}.name`)}`} value={draft.parts[category]?.price ?? ''}
              onChange={value => onPrice(category, value)} />
          </div>}
          <button type="button" className="text-button" onClick={() => onEdit(category)}
            aria-label={t('builder.editPart', { name: t(`categories.${category}.name`) })}>
            {part ? t('builder.change') : t('builder.choose')}
          </button>
        </li>
      })}
    </ul>

    <form className="save-form" onSubmit={submit} noValidate>
      <div className="field">
        <label htmlFor="build-name">{t('summary.name')}</label>
        <input ref={nameInput} id="build-name" value={draft.name} dir="auto" maxLength={100}
          placeholder={t('summary.namePlaceholder')} onChange={event => onName(event.target.value)} disabled={saving} />
      </div>
      {!signedIn && <p className="field-hint">{t('summary.guestNote')}</p>}
      <div className="save-actions">
        <button type="submit" className="button primary large" disabled={saving}>
          {saving ? t('summary.saving') : signedIn ? t('summary.save') : t('summary.signInToSave')}
        </button>
        <button type="button" className="button ghost" onClick={onCopyList}>{t('summary.copyList')}</button>
      </div>
      {notice && <p className="notice" role="status">{notice}</p>}
      {error && <p className="field-error" role="alert">{error}</p>}
    </form>

    <section className="share-box" aria-labelledby="share-title">
      <h3 id="share-title">{t('summary.share')}</h3>
      {!savedId || dirty ? <p className="field-hint">{t('summary.shareSaveFirst')}</p> : share.token ? <>
        <p className="field-hint">{t('summary.shareNote')}</p>
        <div className="share-row">
          <input readOnly dir="ltr" value={shareUrl} aria-label={t('summary.share')} onFocus={event => event.target.select()} />
          <button type="button" className="button secondary" onClick={copyLink}>{t('summary.shareCopy')}</button>
        </div>
        {copied && <p className="notice" role="status">{t('summary.shareCopied')}</p>}
        <button type="button" className="text-button danger" disabled={share.busy} onClick={onUnshare}>{t('summary.shareRevoke')}</button>
      </> : <>
        <p className="field-hint">{t('summary.shareNote')}</p>
        <button type="button" className="button secondary" disabled={share.busy} onClick={onShare}>{t('summary.shareCreate')}</button>
      </>}
    </section>

    <div className="step-nav">
      <button type="button" className="button ghost" onClick={onBack}>{t('common.back')}</button>
    </div>
  </section>
}
