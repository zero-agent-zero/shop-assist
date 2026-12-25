import { useId, useState, type FormEvent } from 'react'
import { Icon } from '../../components/Icon'
import { useI18n } from '../../i18n'
import { applianceKinds, type Appliance, type ApplianceKind } from '../../lib/api'
import { homeSet, itemFrom, maxListName, totalsOf, useHomeSet } from '../../lib/homeSet'
import { sells } from '../../lib/results'
import { Link } from '../../lib/router'

/** A list's name; one never named is the household's set. */
export function useListName() {
  const { t } = useI18n()
  return (list: { name: string }) => list.name || t('homeSet.title')
}

/** Which list is open, for someone with several. */
export function ListSelect({ label, disabled, onOpen }: { label?: string; disabled?: boolean; onOpen?: (id: string) => void }) {
  const { t } = useI18n()
  const { id, lists } = useHomeSet()
  const nameOf = useListName()
  if (lists.length < 2) return null
  return <label className="list-select">{label ?? t('homeSet.list')}
    <select data-testid="list-select" value={id} disabled={disabled} onChange={event => { homeSet.open(event.target.value); onOpen?.(event.target.value) }}>
      {lists.map(list => <option key={list.id} value={list.id}>{nameOf(list)}</option>)}
    </select>
  </label>
}

/** Asks for the name of a list. */
export function ListNameForm({ initial = '', action, onSave, onCancel }: { initial?: string; action: string; onSave: (name: string) => void; onCancel: () => void }) {
  const { t } = useI18n()
  const id = useId()
  const [name, setName] = useState(initial)
  function submit(event: FormEvent) {
    event.preventDefault()
    if (name.trim()) onSave(name.trim())
  }
  return <form className="list-form" onSubmit={submit} data-testid="list-form">
    <div className="field">
      <label htmlFor={id}>{t('homeSet.listName')}</label>
      <input id={id} value={name} autoFocus autoComplete="off" placeholder={t('homeSet.listNamePlaceholder')}
        onChange={event => setName(Array.from(event.target.value).slice(0, maxListName).join(''))} />
    </div>
    <div className="actions">
      <button type="submit" className="button primary" disabled={!name.trim()}>{action}</button>
      <button type="button" className="button ghost" onClick={onCancel}>{t('common.cancel')}</button>
    </div>
  </form>
}

/** The way into the household's set: what it is, or how far it has come. */
export function SetDoor() {
  const { t, formatToman } = useI18n()
  const list = useHomeSet()
  const { items } = list
  const nameOf = useListName()
  const chosen = items.filter(item => item.kind).length
  return <section className="set-door" aria-labelledby="set-door-title" data-testid="set-door">
    <div className="set-door-text">
      <h2 id="set-door-title">{items.length ? <bdi>{nameOf(list)}</bdi> : t('homeSet.doorTitle')}</h2>
      <p>{items.length
        ? <>{t('homeSet.chosenOf', { count: chosen, total: applianceKinds.length })} · <bdi>{formatToman(totalsOf(items).total)}</bdi></>
        : t('homeSet.doorBody')}</p>
    </div>
    <div className="actions">
      {items.length
        ? <>
          <Link className="button accent" href="/appliances/set">{t('homeSet.doorOpen')}<Icon name="arrow" size="sm" /></Link>
          {list.lists.length > 1 && <Link className="button on-deep" href="/profile">{t('homeSet.allLists')}</Link>}
        </>
        : <>
          <Link className="button accent" href="/appliances/set/interview"><Icon name="sparkle" size="sm" />{t('homeSet.doorInterview')}</Link>
          <Link className="button on-deep" href="/appliances/set">{t('homeSet.doorOwn')}</Link>
        </>}
    </div>
  </section>
}

/** Puts a model in the set, or takes it out. A set has one model of each kind. */
export function AddToSet({ kind, product, describedBy }: { kind: ApplianceKind; product: Appliance; describedBy: string }) {
  const { t } = useI18n()
  const chosen = useHomeSet().items.find(item => item.kind === kind)
  const inSet = product.offers.some(offer => offer.ref === chosen?.ref)
  return <>
    <button type="button" className={'button small keep-button ' + (inSet ? 'secondary' : 'primary')} aria-pressed={inSet} aria-describedby={describedBy}
      data-testid="add-to-set" disabled={!inSet && !product.offers.some(sells)}
      onClick={() => inSet ? homeSet.remove(chosen!.id) : homeSet.put([itemFrom(kind, product)])}>
      <Icon name={inSet ? 'check' : chosen ? 'swap' : 'plus'} size="sm" />{t(inSet ? 'homeSet.added' : chosen ? 'homeSet.replace' : 'homeSet.add')}
    </button>
    {inSet && <Link className="text-button" href="/appliances/set" data-testid="see-set">{t('homeSet.see')}</Link>}
  </>
}
