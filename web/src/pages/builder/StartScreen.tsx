import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'

export function StartScreen({ interview, onEmpty, onInterview }: {
  interview: boolean
  onEmpty: () => void
  onInterview: () => void
}) {
  const { t } = useI18n()
  return <section className="container page start-screen" aria-labelledby="start-title">
    <header className="start-head">
      <p className="eyebrow">{t('builder.title')}</p>
      <h1 id="start-title">{t('builder.startTitle')}</h1>
      <p className="lede">{t('builder.startBody')}</p>
    </header>

    <div className="start-options">
      {interview && <button type="button" className="start-option card is-main" data-testid="interview-start" onClick={onInterview}>
        <span className="start-option-icon"><Icon name="sparkle" size="lg" /></span>
        <strong>{t('interview.startTitle')}</strong>
        <span>{t('interview.startBody')}</span>
        <span className="button primary start-option-cta">{t('interview.startCta')}<Icon name="arrow" size="sm" /></span>
      </button>}
      <button type="button" className={'start-option card' + (interview ? '' : ' is-main')} onClick={onEmpty}>
        <span className="start-option-icon"><Icon name="wrench" size="lg" /></span>
        <strong>{t('builder.startEmpty')}</strong>
        <span>{t('builder.startEmptyBody')}</span>
        <span className={'button start-option-cta ' + (interview ? 'secondary' : 'primary')}>{t('builder.startEmptyCta')}<Icon name="arrow" size="sm" /></span>
      </button>
    </div>
  </section>
}
