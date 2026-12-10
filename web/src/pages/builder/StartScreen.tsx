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

    <button type="button" className="start-empty card" onClick={onEmpty}>
      <span className="start-empty-icon"><Icon name="plus" size="lg" /></span>
      <span className="start-empty-text">
        <strong>{t('builder.startEmpty')}</strong>
        <span>{t('builder.startEmptyBody')}</span>
      </span>
      <Icon name="arrow" />
    </button>

    {interview && <button type="button" className="start-empty card" data-testid="interview-start" onClick={onInterview}>
      <span className="start-empty-icon"><span aria-hidden="true">✨</span></span>
      <span className="start-empty-text">
        <strong>{t('interview.startTitle')}</strong>
        <span>{t('interview.startBody')}</span>
      </span>
      <Icon name="arrow" />
    </button>}

  </section>
}
