import { useEffect, useState } from 'react'
import { useI18n } from '../i18n'
import { api, type Offer } from '../lib/api'
import { OfferLine } from './Offers'

// Other shops are looked up in the background after "Help me choose" and
// matched one part at a time, which can take a few minutes; a part with no
// other shop yet is asked about again every 30 s for up to 6 minutes.
const retries = 12
const retryMs = 30_000

/**
 * The other shops' offers for each listing ref ("shop:id"), starting from
 * what is already known and asking again, while none is known, for a part the
 * background lookup may still join with another shop.
 */
export function useLaterOffers(refs: string[], known: Record<string, Offer[]> | undefined): Record<string, Offer[]> {
  const [later, setLater] = useState<Record<string, Offer[]>>({})
  const waiting = refs.filter(ref => !(known?.[ref]?.length)).sort().join(' ')

  useEffect(() => {
    if (!waiting) return
    const controller = new AbortController()
    let timer = 0
    let tries = 0
    let open = waiting.split(' ')
    const load = () => {
      Promise.all(open.map(ref => api.partOffers(ref, controller.signal)
        .then(result => [ref, result.offers.filter(offer => `${offer.shop}:${offer.listingId}` !== ref)] as const)
        .catch(() => [ref, [] as Offer[]] as const)))
        .then(found => {
          if (controller.signal.aborted) return
          const joined = found.filter(([, offers]) => offers.length > 0)
          if (joined.length) setLater(current => ({ ...current, ...Object.fromEntries(joined) }))
          open = found.filter(([, offers]) => offers.length === 0).map(([ref]) => ref)
          if (open.length && ++tries < retries) timer = window.setTimeout(load, retryMs)
        })
    }
    timer = window.setTimeout(load, retryMs)
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [waiting])

  return later
}

/**
 * The other shops' last known offers of the part a build uses, with how each
 * price differs from the one in the build. Prices are as last stored, not live;
 * "Update price" refreshes the build's own offer. Shows nothing when no other shop sells the part.
 */
export function OtherOffers({ current }: { current: Offer }) {
  const { t, formatDate } = useI18n()
  const [offers, setOffers] = useState<Offer[]>([])
  const ref = `${current.shop}:${current.listingId}`

  // Reloaded when the build's own offer is refreshed, which also stores the other shops' newest prices.
  // While none is known yet it asks again (see retries).
  useEffect(() => {
    const controller = new AbortController()
    let timer = 0
    let tries = 0
    const load = () => {
      api.partOffers(ref, controller.signal)
        .then(result => {
          if (controller.signal.aborted) return
          const others = result.offers.filter(offer => offer.shop !== current.shop || offer.listingId !== current.listingId)
          setOffers(others)
          if (others.length === 0 && ++tries < retries) timer = window.setTimeout(load, retryMs)
        })
        .catch(() => { if (!controller.signal.aborted) setOffers([]) })
    }
    load()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [ref, current.fetchedAt, current.checkedAt])

  if (offers.length === 0) return null
  return <section className="other-offers" data-testid="other-offers">
    <h4 className="offers-title">{t('builder.price.otherShops')}</h4>
    <ul className="offer-list">
      {offers.map(offer => <OfferLine key={`${offer.shop}:${offer.listingId}`} testId="other-offer" shop={offer.shop} url={offer.url}
        priceTomans={offer.priceTomans} inStock={offer.inStock} title={offer.title}
        difference={offer.priceTomans !== null && current.priceTomans !== null ? offer.priceTomans - current.priceTomans : null}
        note={t('builder.price.checkedAt', { date: formatDate(offer.checkedAt) })} />)}
    </ul>
  </section>
}
