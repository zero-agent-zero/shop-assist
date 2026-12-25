type OfferLike = { ref: string; inStock: boolean; priceTomans: number | null }
type ResultLike = { offers: OfferLike[] }

export const sells = (offer: { inStock: boolean; priceTomans: number | null }) => offer.inStock && offer.priceTomans !== null

/** How often, and how many times, a search whose comparison was cut short is asked again. */
export const compareAgainMs = 1500
export const compareAgainTimes = 3

/**
 * Puts newly found results into the ones shown. A result that shares a listing with a shown one (or is the same by
 * `same`) replaces it in its place with every offer of both, so nothing jumps; the others are added at the end.
 */
export function mergeResults<T extends ResultLike>(shown: T[], next: T[], same: (a: T, b: T) => boolean = () => false): T[] {
  const out = [...shown]
  for (const result of next) {
    const refs = new Set(result.offers.map(offer => offer.ref))
    const matches = out.filter(item => same(item, result) || item.offers.some(offer => refs.has(offer.ref)))
    if (matches.length === 0) {
      out.push(result)
      continue
    }
    const offers = [...result.offers]
    for (const offer of matches.flatMap(item => item.offers)) if (!offers.some(item => item.ref === offer.ref)) offers.push(offer)
    offers.sort((a, b) => Number(sells(b)) - Number(sells(a)) || (a.priceTomans ?? Infinity) - (b.priceTomans ?? Infinity))
    out[out.indexOf(matches[0])] = { ...matches[0], ...result, offers }
    for (const extra of matches.slice(1)) out.splice(out.indexOf(extra), 1)
  }
  return out
}
