import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import type { Part, Preset } from '../../lib/api'

export function TierMeter({ tier }: { tier: number }) {
  return <span className="tier-meter" aria-hidden="true">{[1, 2, 3].map(level =>
    <i key={level} className={level <= tier ? 'on' : undefined} />)}</span>
}

/** Ready-build card shared by the landing page and the builder's start screen. */
export function PresetCard({ preset, catalog, action }: { preset: Preset; catalog: Part[]; action: React.ReactNode }) {
  const { t, formatWatts } = useI18n()
  const partName = (id?: string) => {
    const part = catalog.find(item => item.id === id)
    return part ? `${part.manufacturer} ${part.model}` : '—'
  }
  return <article className="preset-card card">
    <header className="preset-head">
      <TierMeter tier={preset.tier} />
      <span className="pill ok"><Icon name="check" size="sm" />{t('landing.presetChecks')}</span>
    </header>
    <h3>{t(`presets.${preset.id}.name`)}</h3>
    <p className="preset-use">{t(`presets.${preset.id}.use`)}</p>
    <dl className="preset-parts">
      {(['cpu', 'graphics', 'memory'] as const).map(category => <div key={category}>
        <dt>{t(`categories.${category}.name`)}</dt>
        <dd><bdi>{partName(preset.parts[category])}</bdi></dd>
      </div>)}
    </dl>
    {preset.review.power && <p className="preset-power">
      <Icon name="bolt" size="sm" />{t('landing.presetPower', { value: formatWatts(preset.review.power.estimatedWatts) })}
    </p>}
    <div className="preset-action">{action}</div>
  </article>
}

/** The first decision in the builder, on its own screen: empty case or a ready build. */
export function StartScreen({ presets, catalog, interview, onEmpty, onInterview, onPreset }: {
  presets: Preset[]
  catalog: Part[]
  interview: boolean
  onEmpty: () => void
  onInterview: () => void
  onPreset: (preset: Preset) => void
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

    {presets.length > 0 && <>
      <h2 className="start-subtitle">{t('builder.startPreset')}</h2>
      <div className="preset-grid">
        {presets.map(preset => <PresetCard key={preset.id} preset={preset} catalog={catalog}
          action={<button type="button" className="button secondary wide" onClick={() => onPreset(preset)}>{t('landing.presetUse')}</button>} />)}
      </div>
    </>}
  </section>
}
