# Interview guided steps and a faster build

Date: 2026-12-10. Status: draft for owner approval. Replaces the chat part of
`2026-12-10-interview-preferences-design.md`. Its preferences (tier, brands,
priorities), brand enforcement, share nudges and tips stay.

## Why

The live relay (`gpt-6.2-sol` through `dev.xaviro.ir`) answers in 3–18 s and
sometimes stalls for more than 40 s. Today one interview makes 6–9 AI calls:
up to 4 chat questions, 1 shopping-list call, 1 catalog match, 1–2 picks and
several spec reads. Any slow call fails the whole interview. On 2026-12-10 the
owner saw it fail twice: once on the second pick (45 s limit), once on the
very first chat question (40 s stall).

The win is fewer AI calls on the visitor's path, not faster ones.

## Goals

- The questions take no AI calls: fixed steps with tap answers, instant and
  unable to fail.
- Go builds `Needs` from the answers deterministically.
- One AI call (the pick) on the normal build path; spec reads only for picked
  Digikala parts, in parallel.
- No second AI pick: Go repairs a failed check itself.
- Every part comes from a live Digikala search; no stored or seed part is
  offered because it is in our database (owner decision, 2026-12-10).
- Part data we fetch updates what we store, at once.
- Errors say what happened: the AI is slow, or nothing fits the budget.

## Non-goals

- Changing the manual builder or compatibility rules. The seed catalog stays
  for the manual builder until the owner decides otherwise.
- Streaming or showing partial builds.
- A free-form AI conversation (the old chat). It is removed.

## Anti-goals

- The AI deciding compatibility, budget or brand.
- A build part chosen from stored data that was not checked against Digikala
  on this build.
- A step the visitor cannot skip or go back from.
- More than 2 AI calls before the spec reads.

## Approaches considered

- **A. Guided steps, AI only builds (chosen).** Fixed steps, Go-built needs,
  one pick. Fastest and most reliable; less conversational.
- B. Leaner AI chat: one combined question, shorter prompt, lower timeout and a
  fallback-model retry. Still 3–5 AI calls before the build.

## Design

### Steps (`web/src/pages/builder/Interview.tsx`)

One card, one step at a time, with Back, and a progress line ("2 of 5").
Each step is tap answers; the last step has an optional note.

1. **Use**: Gaming / Work: editing, rendering, AI / Office & study / A bit of
   everything.
2. **Detail** (only for Gaming and Work):
   - Gaming → monitor: 1080p / 1440p / 4K.
   - Work → main work: Photo & design / Video editing / 3D rendering / AI & ML.
3. **Budget**: chips 40 / 70 / 100 / 150 / 250 million tomans, and a number
   field for another amount (million tomans, 1–max).
4. **Tier**: Economy / Balanced / Premium (default Balanced).
5. **Brands** (skipped for Office): CPU Intel / AMD / No preference; and when
   there is a graphics card, GPU Nvidia / AMD / No preference. Work → AI & ML
   pre-selects Nvidia with a one-line reason (CUDA).
6. **Priorities** (multi-select, optional): quiet, upgrade later, power cuts,
   small case, RGB, Wi-Fi; and an optional note (≤300 characters).
7. **Build** button → `/api/interview/suggest`.

The answers are kept in one `Answers` object in the page; Back keeps them.

### Needs from answers (Go, `internal/interview/profile.go`)

`POST /api/interview/suggest` body becomes `{answers, locale}`:

```
Answers {
  use:        "gaming" | "work" | "office" | "mixed"
  detail:     "1080p" | "1440p" | "4k" | "photo" | "video" | "render" | "ai" | ""
  budgetTomans: int
  tier, cpuBrand, gpuBrand, priorities   // as in Needs today
  note:       string (≤300 runes, trimmed)
}
```

`NeedsFrom(a Answers) (Needs, error)` builds `Needs`, then `Normalize`:

- `needsGraphics`: false for office and work→photo; true otherwise.
- Shares per use (renormalized as today; office drops graphics):

  | use / detail | cpu | graphics | board | memory | storage | power | case | cooler |
  |---|---|---|---|---|---|---|---|---|
  | gaming 1080p | .18 | .34 | .11 | .08 | .08 | .09 | .07 | .05 |
  | gaming 1440p/4k | .17 | .40 | .10 | .07 | .07 | .09 | .06 | .04 |
  | work photo | .30 | — | .16 | .18 | .14 | .08 | .08 | .06 |
  | work video/render | .26 | .24 | .12 | .12 | .10 | .07 | .05 | .04 |
  | work ai | .18 | .40 | .10 | .10 | .08 | .07 | .04 | .03 |
  | office | .30 | — | .18 | .15 | .15 | .08 | .09 | .05 |
  | mixed | .20 | .30 | .12 | .08 | .08 | .09 | .07 | .06 |

- `want` per category from a fixed Persian/English text table per profile
  (e.g. gaming 1440p graphics: "graphics card for 1440p high settings";
  work ai memory: "32 GB or more"). `query` stays the default Persian query
  plus the brand word (existing `brandQuery`).
- `summary`: the use, detail and the note, joined; the note reaches the pick
  prompt as "Visitor note: …" so it still steers the choice.
- Then the existing tier/priority share nudges and brand enforcement.

The numbers above are starting values; they live in one table so they are
easy to tune.

### Digikala-only parts and fresh data

- **Candidates.** For every needed category Go searches Digikala with the
  profile query plus the brand word, keeps sellable, in-stock results that
  match the brand, and offers the 6 priced nearest the category target. The
  seed and learned rows of `catalog_parts` are no longer candidates, so the
  `match` step, the `noMatch` memory and the `CatalogStore` dependency of the
  suggester are removed. Price and stock always come from the live search or
  product call (the client's 2-minute cache stays).
- **Specs.** A picked part's specs come from the spec read. A stored read is
  reused only while fresh: `specread.MaxAge` 90 days → 7 days. A read that is
  older, or from an older parser, is read again and the stored row replaced.
- **Updating stored data.** When the verifier confirms a Digikala part,
  `LearnPart` upserts: name, manufacturer, specs and `learned_at` are
  replaced on the existing row (keyed by Digikala product id) instead of the
  new data being dropped. Seed rows are never overwritten by this.

### Faster build (`internal/interview`)

1. **No AI retry.** After the single pick, if a check fails (mismatch,
   `display_output` or `budget`), Go repairs it: for each failing category, in
   a fixed order (cpu, motherboard, memory, cooler, case, power, then budget
   by the most over-target part), try that category's other candidates,
   cheapest first, and keep the first one that removes the failure without a
   new one. A candidate is read only when tried (a fresh stored read costs no
   AI call), and at most 3 repair reads per build. If nothing repairs it,
   return the best build with its failures, as today.
2. **No matching.** The catalog match call is gone (see above).
3. **Parallel spec reads.** Picked Digikala parts are read concurrently
   (bounded by `MaxAICalls`, `aiBudget` made safe for concurrent use).
4. **Time limits.** One per-call limit for AI calls on this path (20 s pick,
   12 s spec read) inside the existing 45 s request limit, so one stall
   cannot use the whole budget.
5. **Errors.** A pick that times out → 503 `ai_slow` ("The AI is slow right
   now. Try again in a minute."). Nothing usable → the existing
   `unavailable`. `brand_unavailable` and `budget_needed` stay.

### Removed

- The interview's catalog candidates and catalog matching (`match`,
  `matchPrompt`, `noMatch`, `MatchCatalogPart` use in the interview).
- `POST /api/interview/chat`, `ChatPrompt`, `ParseChat`, transcript
  validation, chat rate limiter, the fake relay's `Step: chat`, the chat UI
  and its e2e tests. `ChatReply.Options` goes with them.

### Tests

- Go (TDD): candidates come only from Digikala searches even when the
  catalog has parts; a stale stored read (8 days) is read again; `LearnPart`
  updates an existing learned row; `NeedsFrom` per profile (graphics flag, shares sum to 1, note in
  summary, invalid answers rejected); repair fixes a socket mismatch and a
  budget overrun without a second pick call; parallel reads respect the call cap; `ai_slow` mapping.
- Playwright: walk the steps by taps (Back keeps answers; Office skips
  brands); a build appears; the note is sent; `ai_slow` and
  `brand_unavailable` messages. The file keeps to two real `/suggest` calls.

## Left to the builder

- Exact Persian wording of steps and `want` texts.
- Step layout and styling within the existing card styles.
- Whether repair also tries the AI's listed alternatives first (fine either way).
