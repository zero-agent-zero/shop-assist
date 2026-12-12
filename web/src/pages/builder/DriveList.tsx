import { Icon } from '../../components/Icon'
import { ShopMark } from '../../components/Shop'
import { useI18n } from '../../i18n'
import type { Part } from '../../lib/api'
import { driveSlots, nextDriveSlot, resolvedParts, type Draft, type Slot } from '../../lib/draft'

/** The build's drives, numbered in order: pick one to edit, remove one, or add another while fewer than four. */
export function DriveList({ draft, catalog, active, onSelect, onRemove, onAdd }: {
  draft: Draft
  catalog: Part[]
  active: Slot
  onSelect: (slot: Slot) => void
  onRemove: (slot: Slot) => void
  onAdd: () => void
}) {
  const { t, formatToman } = useI18n()
  const drives = resolvedParts(draft, catalog).filter(part => part.category === 'storage')
  const next = nextDriveSlot(draft)
  const activeIsNew = !draft.parts[active]
  if (drives.length === 0) return null
  return <div className="drive-list card" role="group" aria-label={t('categories.storage.name')}>
    <ol>
      {driveSlots.map((slot, index) => {
        const drive = drives.find(part => part.slot === slot)
        const label = t('builder.drive', { n: index + 1 })
        if (!drive) {
          return slot === active && activeIsNew
            ? <li key={slot} className="drive-item is-active is-new"><span className="drive-number">{label}</span><span className="muted">{t('builder.notChosen')}</span></li>
            : null
        }
        return <li key={slot} className={'drive-item' + (slot === active ? ' is-active' : '')} data-testid="drive-row">
          <button type="button" className="drive-pick" aria-pressed={slot === active} onClick={() => onSelect(slot)}>
            <span className="drive-number">{label}</span>
            <bdi className="drive-name">{drive.label}</bdi>
            {draft.parts[slot]?.signed && <ShopMark code={draft.parts[slot]!.signed!.offer.shop} labelled />}
            <span className="money small">{typeof drive.price === 'number' && !Number.isNaN(drive.price) ? formatToman(drive.price) : '—'}</span>
          </button>
          <button type="button" className="button ghost icon-button small" data-testid="drive-remove"
            aria-label={t('builder.removeDrive', { n: index + 1 })} onClick={() => onRemove(slot)}>
            <Icon name="trash" size="sm" />
          </button>
        </li>
      })}
    </ol>
    {next && !activeIsNew && <button type="button" className="text-button" data-testid="drive-add" onClick={onAdd}>
      <Icon name="plus" size="sm" />{t('builder.addDrive')}
    </button>}
  </div>
}
