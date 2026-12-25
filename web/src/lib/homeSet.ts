import { useEffect, useSyncExternalStore } from 'react'
import { api, applianceKinds, errorCode, type Appliance, type ApplianceKind, type HomeItem, type HomeSet } from './api'
import { sells } from './results'

/**
 * One home list. All of them live in this browser; for someone signed in, each change is also saved to the account.
 * `revision` is the account's copy this one was made from (0: not there yet, missing: made by a guest), `dirty` that it changed since.
 */
export type HomeList = { id: string; name: string; budgetTomans: number | null; items: HomeItem[]; revision?: number; dirty?: boolean; updatedAt?: string }

/** guest: not signed in. choose: the open list was changed here and elsewhere, and the user has to pick one. full: no room in the account. */
export type SyncState = 'unknown' | 'guest' | 'saving' | 'saved' | 'failed' | 'full' | 'choose'

/** What the browser keeps: the open list is `current`, and `deleted` are lists still to be deleted from the account. */
type Stored = { lists: HomeList[]; current: string; deleted: string[] }
type State = Stored & { status: Exclude<SyncState, 'choose'>; conflicts: Record<string, HomeSet> }
/** The open list, with all of them. `account` is the account's copy of it when the two differ. */
type Snapshot = HomeList & { lists: HomeList[]; sync: SyncState; account?: HomeSet }

const storageKey = 'shop-assist:home-set'
export const maxQuantity = 9
export const maxOwnItems = 40
/** As in internal/homeset/set.go. */
export const maxLists = 20
export const maxListName = 60
const listeners = new Set<() => void>()

/** crypto.randomUUID needs a secure page; this does not. */
const newId = () => Array.from(crypto.getRandomValues(new Uint8Array(12)), byte => byte.toString(16).padStart(2, '0')).join('')
const newList = (name = ''): HomeList => ({ id: newId(), name, budgetTomans: null, items: [] })
/** The list everyone starts with, until something is put in it. */
export const isBlank = (list: HomeList) => !list.name && !list.items.length && list.budgetTomans === null

function readList(value: Partial<HomeList> | null): HomeList[] {
  if (!value || !Array.isArray(value.items)) return []
  return [{
    id: typeof value.id === 'string' ? value.id : newId(), name: typeof value.name === 'string' ? value.name : '',
    budgetTomans: typeof value.budgetTomans === 'number' ? value.budgetTomans : null,
    items: value.items.filter(item => typeof item?.id === 'string' && typeof item.name === 'string'
      && (!item.kind || (applianceKinds as readonly string[]).includes(item.kind))),
    revision: value.revision, dirty: value.dirty, updatedAt: value.updatedAt,
  }]
}

function read(): Stored {
  let lists: HomeList[] = [], current: unknown, deleted: string[] = []
  try {
    const value = JSON.parse(localStorage.getItem(storageKey) ?? 'null')
    if (Array.isArray(value?.lists)) {
      lists = value.lists.flatMap(readList)
      current = value.current
      if (Array.isArray(value.deleted)) deleted = value.deleted.filter((id: unknown) => typeof id === 'string')
    } else lists = readList(value && { ...value, revision: undefined, dirty: undefined }) // from when there was one list
  } catch {
    // Unreadable: start anew.
  }
  if (!lists.length) lists = [newList()]
  return { lists, current: (lists.find(list => list.id === current) ?? lists[0]).id, deleted }
}

let state: State = { ...read(), status: 'unknown', conflicts: {} }
let snapshot = view()

function view(): Snapshot {
  const open = state.lists.find(list => list.id === state.current) ?? state.lists[0]
  const account = state.conflicts[open.id]
  return { ...open, lists: state.lists, sync: account ? 'choose' : state.status, account }
}

function show(next: State) {
  state = next
  snapshot = view()
  listeners.forEach(listener => listener())
}

const signedIn = ({ status }: State) => status !== 'unknown' && status !== 'guest'

function set(change: Partial<State>) {
  const next = { ...state, ...change }
  // A blank list made while signed in is saved once something is put in it.
  if (!next.lists.length) next.lists = [signedIn(next) ? { ...newList(), revision: 0 } : newList()]
  if (!next.lists.some(list => list.id === next.current)) next.current = next.lists[0].id
  const { lists, current, deleted } = next
  try {
    if (lists.length > 1 || deleted.length || !isBlank(lists[0]) || lists[0].revision) localStorage.setItem(storageKey, JSON.stringify({ lists, current, deleted }))
    else localStorage.removeItem(storageKey)
  } catch {
    // Storage may be blocked; the lists then last for this page, and in the account.
  }
  show(next)
}

const patch = (id: string, next: (list: HomeList) => HomeList) => state.lists.map(list => list.id === id ? next(list) : list)

// Another tab changed the lists, and saves them. This tab keeps its own open list.
window.addEventListener('storage', event => {
  if (event.key !== storageKey) return
  const stored = read()
  show({ ...state, ...stored, current: stored.lists.some(list => list.id === state.current) ? state.current : stored.current })
})

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

/** Whether two lists hold the same things; prices read at other times do not make them differ. */
const holdsSame = (a: HomeList | HomeSet, b: HomeList | HomeSet) => {
  const key = (value: HomeList | HomeSet) => JSON.stringify([value.name, value.budgetTomans,
    value.items.map(item => [item.kind ?? '', item.ref ?? item.name, item.quantity, item.bought]).sort()])
  return key(a) === key(b)
}
const adopt = (account: HomeSet): HomeList => ({ ...account, dirty: false })

/** Brings the browser's lists and the account's together. Neither side's changes are dropped. */
function merge(account: HomeSet[]) {
  const conflicts: Record<string, HomeSet> = {}
  const here = account.filter(theirs => !state.deleted.includes(theirs.id))
  let { current } = state
  const lists = here.map(theirs => {
    const mine = state.lists.find(list => list.id === theirs.id)
    if (!mine || !mine.dirty || holdsSame(mine, theirs)) return adopt(theirs)
    if (mine.revision !== theirs.revision) conflicts[theirs.id] = theirs
    return mine
  })
  for (const mine of state.lists) {
    if (here.some(theirs => theirs.id === mine.id)) continue
    if (mine.revision && !mine.dirty) continue // deleted on another device
    if (isBlank(mine)) continue
    // The same list made twice, as when a guest's copy was saved before.
    const twin = mine.revision === undefined && here.find(theirs => holdsSame(mine, theirs))
    if (twin) {
      if (current === mine.id) current = twin.id
      continue
    }
    lists.push({ ...mine, revision: 0, dirty: true })
  }
  if (!lists.some(list => list.id === current) && lists.length) {
    current = [...lists].sort((a, b) => (b.updatedAt ?? '').localeCompare(a.updatedAt ?? ''))[0].id
  }
  set({ lists, current, conflicts, deleted: state.deleted.filter(id => account.some(theirs => theirs.id === id)), status: lists.some(list => list.dirty) ? 'saving' : 'saved' })
}

const failed = (failure: unknown) => set({ status: errorCode(failure) === 'sign_in_required' ? 'guest' : 'failed' })

let connecting: Promise<void> | undefined
let saving: Promise<void> | undefined

/** Reads the account's lists and brings the two sides together. */
export function connectHomeSet(): Promise<void> {
  connecting ??= (async () => {
    try {
      await saving // what is read must not be older than a save
      merge(await api.homeSets())
    } catch (failure) {
      failed(failure)
    } finally {
      connecting = undefined
    }
    if (state.status === 'saved' || state.status === 'saving') save()
  })()
  return connecting
}

/** Sends what changed to the account, one list after another. */
function save() {
  if (saving || connecting) return // the end of either looks again
  // Cleared from outside: with nothing to send, the inside ends before `saving` is set.
  saving = (async () => {
    const noRoom = new Set<string>()
    let reread = false
    try {
      while (!reread) {
        const gone = state.deleted[0]
        if (gone) {
          await api.deleteHomeSet(gone)
          set({ deleted: state.deleted.filter(id => id !== gone) })
          continue
        }
        const sent = state.lists.find(list => list.dirty && list.revision !== undefined && !state.conflicts[list.id] && !noRoom.has(list.id))
        if (!sent) break
        set({ status: 'saving' })
        try {
          const { revision } = await api.saveHomeSet({ id: sent.id, name: sent.name, budgetTomans: sent.budgetTomans, items: sent.items, revision: sent.revision! })
          // Changed while it was being saved: those changes go next.
          set({ lists: patch(sent.id, now => ({ ...now, revision, dirty: now.items !== sent.items || now.budgetTomans !== sent.budgetTomans || now.name !== sent.name })) })
        } catch (failure) {
          const code = errorCode(failure)
          if (code === 'set_limit') noRoom.add(sent.id)
          else if (code === 'set_changed') reread = true
          else throw failure
        }
      }
      if (!reread) set({ status: noRoom.size ? 'full' : 'saved' })
    } catch (failure) {
      failed(failure)
    }
    return reread
  })().then(reread => {
    saving = undefined
    if (reread) void connectHomeSet()
  })
}

let timer: number | undefined

/** Sends the changes soon. Typing a budget or a price is one change, not one for each digit. */
function saveSoon() {
  if (!signedIn(state)) return
  set({ status: 'saving' })
  window.clearTimeout(timer)
  timer = window.setTimeout(save, 500)
}

/** Changes the open list. */
function change(next: Partial<Pick<HomeList, 'name' | 'budgetTomans' | 'items'>>) {
  set({ lists: patch(snapshot.id, list => ({ ...list, ...next, dirty: list.revision === undefined ? undefined : true })) })
  saveSoon()
}

/** Adds a list and opens it. It takes the place of a blank one. */
function add(list: HomeList) {
  set({ lists: [...state.lists.filter(other => !isBlank(other) || other.revision), signedIn(state) ? { ...list, revision: 0, dirty: true } : list], current: list.id })
  saveSoon()
}

/** Tries again after a failed save. */
export const retryHomeSet = () => { void connectHomeSet() }

/** Settles which copy of the open list stays when the browser's and the account's differ. */
export function keepHomeSet(which: 'browser' | 'account') {
  const { id, account } = snapshot
  if (!account) return
  const { [id]: _, ...conflicts } = state.conflicts
  set({ conflicts, lists: patch(id, list => which === 'account' ? adopt(account) : { ...list, revision: account.revision, dirty: true }) })
  if (which === 'browser') saveSoon()
}

/** After signing out: the account's lists do not stay behind on a shared computer. */
export function forgetHomeSet() {
  window.clearTimeout(timer)
  set({ lists: state.lists.filter(list => list.revision === undefined), deleted: [], conflicts: {}, status: 'guest' })
}

/** The set's line for a model: its cheapest offer on sale. */
export function itemFrom(kind: ApplianceKind, product: Appliance, why?: string): HomeItem {
  const offer = product.offers.find(sells) ?? product.offers[0]
  return {
    id: newId(), kind, name: Array.from(product.title).slice(0, 400).join(''), ref: offer.ref, url: offer.url,
    image: offer.image ?? product.offers.find(other => other.image)?.image, size: product.size,
    priceTomans: offer.priceTomans, soldOut: !sells(offer) || undefined, checkedAt: new Date().toISOString(), quantity: 1, bought: false, why,
  }
}

/** Changes to the open list, and to which lists there are. */
export const homeSet = {
  /** Opens a list: what is added next goes in it. */
  open: (id: string) => { if (id !== state.current && state.lists.some(list => list.id === id)) set({ current: id }) },
  create: (name: string) => {
    const list = newList(name)
    add(list)
    return list.id
  },
  /** A copy under another name, with everything still to buy. */
  copy: (id: string, name: string) => {
    const from = state.lists.find(list => list.id === id)
    if (from) add({ ...newList(name), budgetTomans: from.budgetTomans, items: from.items.map(item => ({ ...item, id: newId(), bought: false })) })
  },
  rename: (name: string) => change({ name }),
  delete: (id: string) => {
    const list = state.lists.find(other => other.id === id)
    if (!list) return
    const { [id]: _, ...conflicts } = state.conflicts
    // Also one not saved yet: a save of it may be on its way.
    set({ lists: state.lists.filter(other => other !== list), conflicts, deleted: list.revision === undefined ? state.deleted : [...state.deleted, id] })
    if (signedIn(state)) save()
  },
  setBudget: (budgetTomans: number | null) => change({ budgetTomans }),
  /** Puts items in the list; each takes the place of the one of its kind. */
  put: (items: HomeItem[]) => change({ items: [...snapshot.items.filter(old => !old.kind || !items.some(item => item.kind === old.kind)), ...items] }),
  addOwn: (name: string, priceTomans: number | null) => change({ items: [...snapshot.items, { id: newId(), name, priceTomans, quantity: 1, bought: false }] }),
  update: (id: string, next: Partial<HomeItem>) => change({ items: snapshot.items.map(item => item.id === id ? { ...item, ...next } : item) }),
  remove: (id: string) => change({ items: snapshot.items.filter(item => item.id !== id) }),
  /** Takes over prices read just now; a line removed or bought meanwhile stays as it is. */
  applyPrices: (prices: { ref: string; priceTomans: number | null; inStock: boolean }[]) => change({
    items: snapshot.items.map(item => {
      const price = item.bought ? undefined : prices.find(other => other.ref === item.ref)
      if (!price) return item
      return { ...item, priceTomans: price.inStock ? price.priceTomans : item.priceTomans, soldOut: !price.inStock || undefined, checkedAt: new Date().toISOString() }
    }),
  }),
}

export function useHomeSet(): Snapshot {
  return useSyncExternalStore(subscribe, () => snapshot, () => snapshot)
}

/** The lists, kept in step with the account while the page is open. */
export function useSyncedHomeSet(): Snapshot {
  useEffect(() => { void connectHomeSet() }, [])
  return useHomeSet()
}

const lineOf = (item: HomeItem) => (item.priceTomans ?? 0) * item.quantity

export function totalsOf(items: HomeItem[]) {
  const total = items.reduce((sum, item) => sum + lineOf(item), 0)
  const bought = items.filter(item => item.bought).reduce((sum, item) => sum + lineOf(item), 0)
  return { total, bought, left: total - bought, unpriced: items.filter(item => item.priceTomans === null).length }
}
