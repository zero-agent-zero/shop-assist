# General home page with PC assembly as a vertical

## Intent
Shop Assist should read as a general shopping assistant. PC assembly is its first
vertical, not the whole product. Other verticals are announced as "coming soon".

## Goals
- `/` is a general home: a general hero, a verticals grid, and the shared value points
  (totals in tomans, no sign-up to start, MCP).
- Verticals: **PC assembly** (live, links to `/pc`), and **Laptops**, **Mobile phones**,
  **Home appliances** (coming soon, not clickable, marked "Coming soon").
- `/pc` is the former landing page, unchanged: assembly animation, ready builds, checks, MCP.
- `/builder` stays where it is.
- The nav shows "PC assembly" and "My builds". The brand mark becomes a neutral shopping bag
  with a check mark. The meta title, description and footer tagline become general.
- Bilingual (fa/en), RTL-safe.

## Non-goals
- No waitlist or email capture for the coming-soon verticals.
- No backend changes beyond serving `/pc` as a client route.

## Approaches
- **A (chosen):** a new general `/`, with the PC landing moved to `/pc`. Each page tells one
  story, and future verticals plug in as their own routes.
- B: one long page with the PC sections stacked under the verticals grid. Rejected: it stays
  mostly about PCs.
- C: tabs that switch verticals on `/`. Rejected: overbuilt while only one vertical is live.

## Left to the builder
- Copy, icons and card styling, following the existing design system.
- The `landing.*` translation keys stay for the PC page. New keys go under `home.*`.
