import { useI18n } from '../i18n'
import { Icon } from './Icon'
import { driveTypes, type Category, type Check, type FieldSources, type SpecField, type Specs, type Status } from '../lib/api'

export function StatusIcon({ status }: { status: Status }) {
  const paths: Record<Status, string> = {
    match: 'M5 10.5l3.2 3.2L15 7',
    warning: 'M10 5.5v5.5M10 14.2v.3',
    mismatch: 'M6.5 6.5l7 7M13.5 6.5l-7 7',
    insufficient: 'M6 10h8',
  }
  return <svg className={'status-icon status-' + status} viewBox="0 0 20 20" aria-hidden="true">
    <circle cx="10" cy="10" r="8.5" />
    <path d={paths[status]} />
  </svg>
}

export function CheckList({ checks }: { checks: Check[] }) {
  const { t, tp } = useI18n()
  const conflicts = checks.filter(check => check.status === 'mismatch').length
  return <div className="check-list">
    <p className={'check-headline ' + (conflicts ? 'has-conflict' : '')} role="status">
      {conflicts ? tp('checks.conflicts', conflicts) : t('checks.allClear')}
    </p>
    <ul>
      {checks.map(check => <li key={check.rule} className={'check status-' + check.status}>
        <StatusIcon status={check.status} />
        <div>
          <span className="check-name">{t(`checks.${check.rule}.name`)}</span>
          {check.actual && check.expected
            ? <span className="check-detail" dir="auto">{t(`checks.${check.rule}.detail`, { actual: check.actual, expected: check.expected })}</span>
            : null}
        </div>
        <span className="check-status">{t(`status.${check.status}`)}</span>
      </li>)}
    </ul>
  </div>
}

/** Short Latin spec chips; values stay left-to-right inside RTL text. Chips the AI read carry a spark mark. */
export function SpecChips({ category, specs, aiFields }: { category: Category; specs: Specs; aiFields?: SpecField[] }) {
  const { t, formatWatts, formatNumber } = useI18n()
  const chips: { field: SpecField; text: string }[] = []
  if (specs.socket) chips.push({ field: 'socket', text: specs.socket })
  if (specs.memory) chips.push({ field: 'memory', text: specs.memory })
  if (specs.formFactor) chips.push({ field: 'formFactor', text: specs.formFactor })
  if (specs.formFactors?.length) chips.push({ field: 'formFactors', text: specs.formFactors.join(' / ') })
  if (specs.sockets?.length) chips.push({ field: 'sockets', text: specs.sockets.slice(0, 4).join(' / ') + (specs.sockets.length > 4 ? ' …' : '') })
  if (specs.powerWatts) chips.push({ field: 'powerWatts', text: formatWatts(specs.powerWatts) })
  if (specs.wattage) chips.push({ field: 'wattage', text: formatWatts(specs.wattage) })
  if (specs.stickGB) chips.push({ field: 'stickGB', text: t('specs.chips.stickGB', { value: formatNumber(specs.stickGB) }) })
  if (specs.sticks) chips.push({ field: 'sticks', text: t('specs.chips.sticks', { value: formatNumber(specs.sticks) }) })
  if (specs.memorySlots) chips.push({ field: 'memorySlots', text: t('specs.chips.memorySlots', { value: formatNumber(specs.memorySlots) }) })
  if (specs.m2Slots) chips.push({ field: 'm2Slots', text: t('specs.chips.m2Slots', { value: formatNumber(specs.m2Slots) }) })
  const driveType = driveTypes.find(type => type === specs.driveType)
  if (driveType) chips.push({ field: 'driveType', text: t(`specs.driveTypes.${driveType}`) })
  if (specs.capacityGB) chips.push({ field: 'capacityGB', text: specs.capacityGB >= 1000 && specs.capacityGB % 1000 === 0
    ? t('specs.chips.tb', { value: formatNumber(specs.capacityGB / 1000) })
    : t('specs.chips.gb', { value: formatNumber(specs.capacityGB) }) })
  if (!chips.length) return null
  return <ul className="spec-chips" aria-label={t(`categories.${category}.name`)}>
    {chips.map(({ field, text }) => {
      const ai = aiFields?.includes(field)
      return <li key={field} className={ai ? 'is-ai' : undefined}>
        <bdi>{text}</bdi>
        {ai && <span className="ai-mark" data-testid="ai-mark" role="img" title={t('builder.ai.mark')} aria-label={t('builder.ai.mark')}><Icon name="sparkle" size="sm" /></span>}
      </li>
    })}
  </ul>
}

/** Identifies the source of web-verified fields with its hostname. */
export function SpecSourceLink({ sourceUrl, fieldSources }: { sourceUrl?: string; fieldSources?: FieldSources }) {
  const { t } = useI18n()
  if (!sourceUrl || !Object.values(fieldSources ?? {}).includes('web')) return null
  let url: URL
  try { url = new URL(sourceUrl) } catch { return null }
  if ((url.protocol !== 'https:' && url.protocol !== 'http:') || url.username || url.password) return null
  return <a className="spec-link" data-testid="spec-source-link" href={url.href} target="_blank" rel="noopener noreferrer"
    title={t('common.manufacturerSpec')}><bdi>{url.hostname}</bdi><span className="visually-hidden"> {t('common.opensNewTab')}</span></a>
}
