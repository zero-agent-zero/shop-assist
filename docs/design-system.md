# Shop Assist design system — "Lapis & Saffron"

Shop Assist helps people in Iran decide what to buy: plan a PC that fits together, or compare one appliance across shops. People arrive with a task and a budget, mostly on a phone, mostly in Persian. The interface has to get them into the task in one tap, make prices easy to compare, and never hide a problem.

Tokens live in `web/src/styles/tokens.css`. Components use semantic tokens only, never raw hex values. The one exception is the case render (`case-visual.css`), which is a product illustration.

## What we took from other sites

| Source | Taken | Left out |
| --- | --- | --- |
| Torob, idealo (price comparison) | Categories reachable straight from the home page; one deep brand colour; dense, flat price rows | Ads, sponsored rows, promo carousels |
| BuildCores (PC builder) | A dark stage for the case, with the compatibility result next to it | Neon accents on every control |
| PCPartPicker, NZXT BLD (from reviews, not visited) | A guided start next to a manual one; the best price among several shops; the running total always in view | Spec tables as the first thing a beginner sees |
| Baymard (list and filter research) | Applied filters shown together and removable one by one; one card per model, with its shops inside | |

## Principles

1. **The task comes first.** The home page opens with the things you can do, not with a pitch.
2. **One action colour.** Lapis means "do this here". Green means "buy this at the shop". Saffron means "best price".
3. **Flat until it floats.** Cards have a border and no shadow. A shadow is only for what sits above the page: bars, sheets, sticky actions.
4. **Say the state in words.** Colour is never the only signal.
5. **Persian first.** Layout uses logical properties; `fa` (RTL) and `en` (LTR) are both designed, not mirrored by luck.

## Colour

| Role | Light | Dark | Use |
| --- | --- | --- | --- |
| `--bg` | `#f4f6fb` | `#0a0f22` | Page background |
| `--surface` / `--surface-2` / `--surface-sunken` | `#ffffff` / `#eef1f8` / `#dce2ef` | `#131a35` / `#1c2547` / `#2a3560` | Cards and inputs / quiet fills / tracks |
| `--line` / `--line-strong` | `#d8deeb` / `#7f8ba6` | `#2a3459` / `#6b79a8` | Dividers / control borders (≥ 3:1) |
| `--ink` / `--ink-soft` / `--muted` | `#111a3a` / `#3a4567` / `#586382` | `#eef1fb` / `#c6cee6` / `#a0abcb` | Text, all ≥ 4.5:1 |
| `--primary` | `#2740b8` | `#9dadff` | Lapis: actions, the current step, selection |
| `--deep` / `--on-deep` / `--on-deep-soft` | `#152163` / `#ffffff` / `#cdd5f7` | `#131c4e` / same | Lapis ground of the hero bands |
| `--accent` / `--on-accent` | `#ffc02e` / `#2b1d00` | same | Saffron: the best-price tag, and the main call on a lapis ground. Never text on a light ground |
| `--ok` / `--warn` / `--bad` | `#08704a` / `#855000` / `#bd2328` | `#56d9a0` / `#f7bd4d` / `#ff8a8a` | Fits, and links out to a shop / little headroom, out of stock / conflict. Each has a `-soft` ground |
| `--showcase` | `#0c1230` | same | Stage behind the case render |

Light is the default. The header switch chooses the theme and it is remembered.

## Type and spacing

- Vazirmatn (variable) for Persian and Latin. Base 16px, line height 1.65.
- Scale: 13 / 14.5 / 16 / 18 / 21 / 27 px, plus one fluid display size (32–56px) for the hero of the home page and the PC page.
- Weights: 400 text, 600 labels, 700 controls and names, 800 headings and prices.
- Prices and wattages use tabular numerals. A price is never wrapped or cut.
- 4px spacing grid (`--s1` … `--s16`). Side gutter 16px on phones, 24px from 768px.
- Radii: 8px controls, 12px cards, 16px panels. Only tags and status pills are fully round.

## Navigation

- **From 900px:** the sections are in the header. The current one has a lapis underline.
- **Below 900px:** a bottom tab bar (`.tabbar`) with Home, PC, Appliances and My lists. `/builder` has its own bottom bar with the total and the next action, so the tab bar is left out there and My lists moves to the header.
- `--tabbar-h` holds the bar's height. Anything sticky at the bottom adds it.

## Components

- **Buttons:** `primary` (one per view), `secondary` (outlined), `ghost`, `danger`, `accent` (only on `--deep`), `text-button`. Minimum height 44px; `.small` is 40px, for dense rows.
- **Best-price tag:** `BestTag`, a saffron price tag with a punched hole. It is the mark of the brand, so it appears only on the cheapest offer of a compared product.
- **Buy links:** `BuyLink` opens the product at its shop. `buy` (filled green) for the card's own offer, `buy-soft` for other shops, `ghost` ("View at") when the shop does not sell it now.
- **Shop prices:** `OfferLine` rows in an `.offer-list`: shop, price with the shop's own title under it, then actions. One part's listings can differ in colour, and only that title says so.
- **Build total:** `.summary` reads like a shop's pro-forma invoice: the total on top, a perforated edge, then budget, power and checks.
- **Filters:** `.catalog` puts filters in a sticky side column from 1024px and above the results on smaller screens. What is applied shows as `.applied` chips over the results, each removable.
- **Steps:** the builder's rail joins its steps with a line because their order is the order of assembly. The interview shows a progress track.
- **Long lists:** `useLazyList` + `LoadMore` (12 at a time), also a button for keyboards and for retrying.
- **Status:** `StatusIcon` plus a text label.
- **Icons:** `components/Icon.tsx`, one stroke set, no emoji. Directional icons mirror in RTL.
- **Messages:** `.notice` (success / `.info`), `.alert` (error, stays until resolved), `.review-status` (`is-ok` / `is-warn` / `is-bad`).

## Flows

1. **Home:** the hero holds two doors, PC assembly and appliances. The appliance kinds follow, so a washing machine is one tap away. Unfinished work is offered before anything else is explained.
2. **PC page:** the case assembles itself next to a checklist that ticks along with it.
3. **Builder start screen:** one question: guided questions (recommended, when AI is on) or an empty case.
4. **Part steps:** options are sorted by fit, and conflicts are grouped last under their own heading. The chosen part stands above the other options with its price, buy link, other shops and edits.
5. **Phone builder:** a sticky step rail on top; a bottom bar with the total, the conflict count, Back and the next action. Tapping the total opens the summary as a bottom sheet.
6. **Review:** a status banner with direct "Fix" links, then prices, save and share.
7. **Saving as a guest:** the phone and code form opens inline; the user never leaves the page.
8. **Appliances:** size first, then models with every shop's price. Kept models gather in a sticky bar that leads to the comparison, whose table scrolls in its own box with its row names fixed.
9. **Home set (جهیزیه):** one model per appliance, with the total against the budget always first. The interview asks about the home, what is needed, sizes, budget and taste, then shows the picks before saving any. Appliances not chosen yet are one tap from their models. With several lists, a picker names the open one wherever something can be added to it; with one list there is no picker.
10. **My lists:** one section per category (PC builds, home appliances), each with its saved work or one way to start. A new category gets its own section here. Guests see the home lists kept in their browser.
11. **Delete:** the confirmation names the build and says it cannot be undone.

## Style files

`tokens` → `base` (reset, buttons, forms, messages) → `components` (offers, products, cards shared by pages) → `case-visual` → `shell` (header, footer, tab bar, home, PC page) → `builder` → `appliances` → `account`.

## Checks before shipping UI

- No horizontal scroll at 360, 375, 390, 768 and 1440 px in both `fa` and `en`. The e2e suite asserts this.
- Visible focus on every control. Errors are shown next to their field, and focus moves to the first invalid field.
- Text ≥ 4.5:1 and control borders ≥ 3:1 in both themes.
- `prefers-reduced-motion` turns off animation.
