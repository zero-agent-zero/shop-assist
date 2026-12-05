import { useI18n } from '../i18n'
import type { Category, Check, Specs, Status } from '../lib/api'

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

/** Short Latin spec chips; values stay left-to-right inside RTL text. */
export function SpecChips({ category, specs }: { category: Category; specs: Specs }) {
  const { t, formatWatts } = useI18n()
  const chips: string[] = []
  if (specs.socket) chips.push(specs.socket)
  if (specs.memory) chips.push(specs.memory)
  if (specs.formFactor) chips.push(specs.formFactor)
  if (specs.formFactors?.length) chips.push(specs.formFactors.join(' / '))
  if (specs.sockets?.length) chips.push(specs.sockets.slice(0, 4).join(' / ') + (specs.sockets.length > 4 ? ' …' : ''))
  if (specs.powerWatts) chips.push(formatWatts(specs.powerWatts))
  if (specs.wattage) chips.push(formatWatts(specs.wattage))
  if (!chips.length) return null
  return <ul className="spec-chips" aria-label={t(`categories.${category}.name`)}>
    {chips.map(chip => <li key={chip}><bdi>{chip}</bdi></li>)}
  </ul>
}
