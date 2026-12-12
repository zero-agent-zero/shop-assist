import { useI18n } from '../i18n'

/** The shop code of a "shop:id" listing ref. */
export const shopOfRef = (ref: string) => ref.slice(0, ref.indexOf(':'))

/**
 * A shop's icon: its own logo from public/shops, set per shop in pages.css.
 * A shop without one gets a neutral square with its initial, so a new shop needs nothing here.
 * Give `labelled` where no shop name is written next to it.
 */
export function ShopMark({ code, labelled }: { code: string; labelled?: boolean }) {
  const { shopName } = useI18n()
  return <span className="shop-mark" data-shop-mark={code} data-letter={code.charAt(0).toUpperCase()}
    {...(labelled ? { role: 'img', 'aria-label': shopName(code), title: shopName(code) } : { 'aria-hidden': true })} />
}

/** Where a product or price came from: the shop's icon and name, or a sentence naming it. */
export function ShopBadge({ code, label, testId }: { code: string; label?: string; testId?: string }) {
  const { shopName } = useI18n()
  return <span className="shop-badge" data-testid={testId}><ShopMark code={code} />{label ?? shopName(code)}</span>
}
