# Shop Assist design system — "Workbench"

Shop Assist helps people in Iran plan and price a PC before they buy. The interface has to feel like a trustworthy shopping tool, not a gaming theme: calm surfaces, one action colour, and status colours used only for compatibility and money.

Tokens live in `web/src/styles/tokens.css`. Components use semantic tokens only, never raw hex values. The one exception is the case render (`case-visual.css`), which is a product illustration.

## Colour

| Role | Light | Dark | Use |
| --- | --- | --- | --- |
| `--bg` | `#eceff5` | `#0b0f17` | Page background |
| `--surface` / `--surface-2` | `#ffffff` / `#f3f5f9` | `#141b2a` / `#1c2538` | Cards, inputs / quiet fills |
| `--line` / `--line-strong` | `#d0d7e3` / `#a3afc2` | `#303d58` / `#4b5a78` | Borders |
| `--ink` / `--ink-soft` / `--muted` | `#0f172a` / `#334155` / `#4f5b70` | `#e9edf5` / `#c3cbd9` / `#a6b1c5` | Text, all ≥ 4.5:1 on surface |
| `--primary` | `#1d4ed8` | `#7b9bff` | The action colour inside the app: primary buttons, current step, selection |
| `--ok` / `--warn` / `--bad` | `#047857` / `#8a5300` / `#c81e1e` | `#4ade9b` / `#fbbf24` / `#ff7a7a` | Fits / little headroom / conflict. Each has a `-soft` background. Green is also the colour of buying: links out to a shop |
| `--showcase` | `#0d1322` | same | Dark panel behind the case render in both themes |

Dark mode follows `prefers-color-scheme`.

## Type and spacing

- Vazirmatn (variable) for Persian and Latin. Base size 16px, line height 1.65.
- Scale: 13.5 / 15 / 16 / 18 / 22 / 28 px, plus a fluid display size for the landing hero.
- Prices and wattages use tabular numerals (`.money`, `.num`).
- Spacing follows a 4px grid (`--s1` … `--s16`). The side gutter is 16px on phones and 24px from 768px.
- Radii: 8px for controls, 12px for cards, 18px for panels.

## Components

- **Buttons:** `primary` (one per view), `secondary` (outlined), `ghost`, `danger`, `text-button`. Minimum height 44px; `.small` is 40px and only for dense card actions.
- **Buy links:** `BuyLink` opens the product at its shop. Every product shown with a shop price has one: `buy` (filled green) for the card's own offer, `buy-soft` for other shops and lists, `ghost` ("View at") when the shop does not sell it now.
- **Shop prices:** `OfferLine` rows in an `.offer-list`: shop badge, price with the shop's own title under it, then actions, one ruled row per shop. One part's listings can differ in colour, and only that title says so. Another shop's price never shares a line with the price in the build.
- **Long lists:** `useLazyList` + `LoadMore` (12 at a time). It loads as the end comes near and is also a button, for keyboards and for retrying.
- **Status:** `StatusIcon` plus a text label. Colour is never the only signal.
- **Icons:** `components/Icon.tsx`, a stroke set with no emoji. Directional icons mirror in RTL.
- **Messages:** `.notice` (success / `.info`), `.alert` (error, stays until resolved), `.review-status` (`is-ok` / `is-warn` / `is-bad`).

## Flows

1. **Landing:** the primary action ("Start building") goes straight to the first step. The secondary action scrolls to ready builds.
2. **Builder start screen:** opening `/builder` with nothing in progress asks one question: guided questions (recommended, when AI is on) or an empty case. It is never mixed into step one.
3. **Part steps:** options are sorted by fit, and conflicts are grouped last under their own heading. The chosen part stands above the other options with its price, buy link, other shops and edits, and is left out of the list below. "Choose another product" opens an empty search with ideas; only pricing the chosen part searches its name.
4. **Mobile:** a sticky step rail at the top. A bottom bar shows the total, the conflict count, Back and the next action. Tapping the total opens the build summary as a bottom sheet (native `<dialog>`).
5. **Review:** a status banner with direct "Fix" links comes first, then prices, then save, then share.
6. **Saving as a guest:** name first, then the phone and code form opens inline. The build saves as soon as the code is verified, and the user never leaves the page.
7. **Appliances:** size first, then models with every shop's price. Kept models gather in a sticky bar that leads to the comparison. The comparison table scrolls inside its own box with its row names fixed.
8. **Delete:** the confirmation names the build and says it cannot be undone.

## Checks before shipping UI

- No horizontal scroll at 360, 375, 390, 768 and 1440 px in both `fa` (RTL) and `en`. The e2e suite asserts this.
- Visible focus on every control. Errors are shown next to their field, and focus moves to the first invalid field.
- `prefers-reduced-motion` turns off animation.
