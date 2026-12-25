import type { IconName } from '../../components/Icon'
import type { MessageKey } from '../../i18n'
import type { ApplianceKind } from '../../lib/api'

type KindInfo = {
  icon: IconName
  /** The sizing answers; mirrors internal/appliance/kinds.go. */
  choices: string[]
  /** The unit of its size; none for a kind chosen by its sort. */
  unit?: MessageKey
}

const sizes = ['small', 'medium', 'large']

export const kinds: Record<ApplianceKind, KindInfo> = {
  refrigerator: { icon: 'fridge', choices: sizes, unit: 'appliances.units.refrigerator' },
  washer: { icon: 'washer', choices: sizes, unit: 'appliances.units.washer' },
  dishwasher: { icon: 'dishwasher', choices: sizes, unit: 'appliances.units.dishwasher' },
  tv: { icon: 'tv', choices: sizes, unit: 'appliances.units.tv' },
  airconditioner: { icon: 'wind', choices: sizes, unit: 'appliances.units.airconditioner' },
  vacuum: { icon: 'vacuum', choices: ['canister', 'stick', 'robot'] },
  microwave: { icon: 'microwave', choices: sizes, unit: 'appliances.units.microwave' },
  airfryer: { icon: 'fryer', choices: sizes, unit: 'appliances.units.airfryer' },
  stove: { icon: 'stove', choices: ['standing', 'builtin'] },
  ricecooker: { icon: 'pot', choices: sizes, unit: 'appliances.units.ricecooker' },
  teamaker: { icon: 'kettle', choices: ['stacked', 'beside'] },
  iron: { icon: 'iron', choices: ['steam', 'steamer'] },
}

export const isKind = (value: string | null): value is ApplianceKind => value !== null && Object.hasOwn(kinds, value)
export const kindName = (kind: ApplianceKind): MessageKey => `appliances.kinds.${kind}.name`
/** Choice codes differ by kind, so the key is checked by the i18n script's key sets, not by its type. */
export const choiceKey = (kind: ApplianceKind, choice: string, text: 'name' | 'hint') =>
  `appliances.kinds.${kind}.choices.${choice}.${text}` as MessageKey
