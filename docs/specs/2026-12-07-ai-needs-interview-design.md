# AI needs interview

## Intent
Most visitors don't know which parts to buy. They know what they want to do with the PC and
how much they can spend. This project adds a short chat: the visitor describes their use and
budget, the AI asks a few follow-ups, and the server proposes one complete, compatible build
priced from Digikala, which the visitor can open in the builder and change.

The curated catalog has only 24 parts (3 graphics cards, 4 CPUs, ...), so a catalog-only
interview would give coarse, budget-blind builds. The interview therefore uses catalog parts
where they fit and searches Digikala where they don't. Digikala parts that end up in a build
are **learned**: after the AI confirms their specs against the manufacturer's spec page (or
Wikipedia for CPUs and graphics cards), they are added to the catalog, trusted, so the next
visitor gets them without a new search. The catalog grows from real use.

Compatibility and the budget total are decided by our Go code, never by the AI.

This is project 3 of 3 (roadmap in `CLAUDE.md`). It builds on project 1 (Digikala pricing:
client, signed quotes) and project 2 (AI spec reading: `internal/llm`, `internal/specread`,
AI-field marks).

## Goals
- The builder's start screen gets a third option next to "Start empty" and the presets:
  **"Help me choose"**. It is optional; the other two stay as they are.
- **Short chat.** The visitor writes freely (Persian or English). The AI asks **at most three**
  follow-up questions (e.g. "which games, at what resolution?", "do you need Wi-Fi?"), then
  says it has enough. The visitor can press **"Suggest now"** at any point after giving a
  budget. The AI answers in the visitor's UI language.
- **Budget is required.** If the visitor hasn't given one, the AI's first follow-up asks for
  it. Budgets are in tomans ("۶۰ میلیون", "60m", "60,000,000" all work).
- **One suggested build**, all categories filled, a separate CPU cooler included, except that
  the graphics card may be left out when the use doesn't need one and the CPU is **confirmed**
  to have built-in graphics (see Data). Each part shows its
  Digikala price and stock, a one-line "why", and up to two cheaper/better alternatives from
  the same candidate list that keep the build compatible.
- The build total is **at most the budget**. If no compatible build fits, the visitor gets the
  closest one with an honest note: "This needs about X more tomans" (never a silently
  over-budget build).
- **"Use this build"** opens the builder with every part filled and priced with signed
  Digikala quotes, exactly as if the visitor had picked them. From there everything works as
  today (edit, swap with "Find on Digikala", save after sign-in).
- **Learning.** A Digikala part picked into a build is verified and, if confirmed, inserted into
  `catalog_parts` as a trusted catalog part (owner's decision: no review step). It then appears
  for everyone, in the builder's catalog lists and in future interviews.

## Non-goals
- Other shops, or the cheapest combination across shops (later; prices stay behind
  `pricing.PriceSource`).
- Budget bands, budget-grouped presets, or several builds per visit.
- Saving chat transcripts. The chat lives in the browser tab only.
- An admin review screen for learned parts.
- Paid search providers (Brave, Google). The verification tool sits behind one interface so
  one can be added later.

## Anti-goals (failure even if it "works")
- A suggested build that fails our Go compatibility checks, or is over budget without saying so.
- The AI deciding compatibility, or numbers (prices, totals) coming from the AI.
- A part entering the catalog whose specs could not be confirmed by an outside source.
- The API key reaching the browser, logs, errors, commits or `.env.example`.
- Scraping search engines (Google/Bing/DuckDuckGo results pages, SearXNG). Shop Assist is
  commercial; only fetch manufacturer pages and Wikipedia.

## Constraints
- Stdlib Go only, no new module dependencies, one Go image. React 19/TS frontend, Persian and
  English, RTL.
- No code from `digikala-mcp` / `iran-mcp`.
- Reuse the project 2 settings: `OPENAI_BASE_URL`, `OPENAI_API_KEY`, `OPENAI_MODEL`,
  `OPENAI_PROXY_URL`, `AI_DAILY_LIMIT`. The feature is on only when Digikala and AI are both
  enabled; otherwise "Help me choose" is hidden (`/api/features` gains `"interview"`).
- The relay must support OpenAI-style tool calls (`tools` / `tool_calls`) for verification.
  This is unconfirmed. If it doesn't, verification fails, so builds still work but nothing is
  learned. A `TestLive` (like project 2's) checks this against the real relay.
- Tests: final check is frontend Playwright only via `compose.test.yaml`, with a fake
  OpenAI-compatible endpoint, fake Digikala, and fake manufacturer/Wikipedia pages, never the
  real relay or real sites (see `CLAUDE.md`).

## Approaches considered
- **A. The AI runs the whole interview with tools** (search catalog, search Digikala, check
  build). Most flexible, but needs tool support for every step, has no bound on calls per
  visitor, and is hard to fake reliably in Playwright.
- **B. Fixed steps, AI at chosen points (picked).** Chat → shopping list → candidates (catalog
  first, Digikala search where the catalog has nothing suitable) → AI picks one per category →
  Go checks compatibility and budget, one retry. Few, predictable AI calls; fits the existing
  fake endpoint; reuses project 2 unchanged.
- **C. The AI picks from one big list** of catalog plus Digikala results. Simplest, but huge
  prompts, and models add prices badly, so many builds fail the check.

Verification source (owner's decision): **manufacturer spec pages first, Wikipedia as a second
source for CPUs and graphics cards**, exposed to the AI as tools. Search engines without a key
were rejected (terms of use, CAPTCHAs); paid search APIs were deferred.

## How it works

### 1. Chat (`POST /api/interview/chat`)
- The browser sends the whole transcript each turn (stateless server). Limits: at most 4
  visitor messages, 600 characters each; a longer transcript is rejected.
- The server sends a system prompt plus the transcript to the AI. The AI replies with JSON:
  either `{"ask": "<question>"}` or `{"ready": true, "needs": {...}}`. The question count is
  enforced by the server: after the third follow-up, or when the visitor presses "Suggest now",
  the server asks the AI for `needs` only.
- `needs` (the **shopping list**) holds: budget in tomans, use summary (one line, shown back to
  the visitor), whether a graphics card is needed, and per category: what it should be (a short
  description, e.g. "RTX 4060-class card for 1080p high settings"), a Digikala search query,
  and a rough share of the budget. Go validates it (known categories, budget > 0 and
  ≤ `MaxPriceTomans`, queries non-empty and short) and fills in missing optional bits.

### 2. Candidates
For each category in the shopping list:
- **Catalog parts** (seed + learned) of that category. Each needs a Digikala price:
  - If the part has a stored `digikala_product_id`, fetch the product (existing client, cache).
  - Otherwise search Digikala for "manufacturer model"; the AI says which result, if any, is the
    same product; the id is stored on the catalog part (trusted at once, like learned parts).
  - Catalog parts out of stock or without a price are dropped from candidates.
- **Digikala search** with the shopping list's query, only when fewer than two catalog
  candidates are priced and within roughly twice the category's budget share. Up to 5 in-stock,
  priced results. Results whose product id is already a catalog part are treated as that part.
- Candidates are filtered by Go against what is already fixed (e.g. a known socket), when
  their specs are known.

### 3. Pick
- One AI call gets the needs and the candidate lists (id, title, price, known specs) and returns
  one pick per category, a one-line "why" per part, and up to two alternatives per category.
- Go reads specs for picked Digikala parts with the project 2 reader (`specread.Reader`,
  cached per product), builds `builder.Selection`s, and runs `builder.ReviewSelections` plus the
  budget total.
- A build **fails** on any compatibility mismatch or a total over the budget. Warnings (e.g. a
  power supply under the recommended headroom) don't fail it, but a passing build without
  warnings is preferred over one with warnings when both fit the budget.
- On a failed check, one retry: the AI gets the failing rules / overage and picks again. If it
  still fails: return the cheapest passing build found if any, else the best attempt with the
  failures listed, and the "needs about X more" note when over budget. Checks with "not enough
  data" don't fail the build; they show as today.
- Alternatives are shown only if Go confirms the build stays compatible with each swap and
  introduces no mismatch.

### 4. Answer
The response carries the build as builder selections: catalog parts by `catalogId`, unlearned
Digikala parts as custom parts with `aiFields` (the ✨ marks), all with a signed Digikala quote
(`pricing.Signer`), plus the "why" lines, alternatives and the total. The browser shows it; "Use
this build" loads it into the builder state the same way a preset does.

### 5. Verify and learn (in the background, after the answer is sent)
For each Digikala part in the build that isn't in the catalog yet:
- One AI conversation with two tools:
  - `fetch_spec_page(url)`: the AI proposes the manufacturer's spec page; the server fetches it
    only if the host is on an allowlist of manufacturer domains (amd.com, intel.com,
    nvidia.com, asus.com, msi.com, gigabyte.com, asrock.com, corsair.com, kingston.com, ...),
    over HTTPS, size- and time-limited, HTML reduced to text.
  - `search_wikipedia(query)` / `read_wikipedia(title)`, CPUs and graphics cards only, through
    the MediaWiki API.
  - At most 4 tool calls per part.
- The AI returns, per spec field: confirmed / different (with the value and the page it came
  from) / not found, and the manufacturer + model name.
- Go decides:
  - The source must first confirm the part's **identity**: the page is about the same
    manufacturer and model as the Digikala listing. Without that, nothing is learned.
  - Identity confirmed and every compatibility field for the category confirmed or corrected
    by a source (storage has no such fields, so identity alone is enough) → insert
    into `catalog_parts` with `origin = 'learned'`, `source_url` = the page used,
    `digikala_product_id`, `learned_at`; corrected values replace the AI-read ones.
  - anything not found → not learned (the visitor's build is unaffected).
- Verification counts against `AI_DAILY_LIMIT` and is skipped when the cap is reached.

### Data
- Migration `006_ai_needs_interview.sql` adds to `catalog_parts`: `origin text NOT NULL DEFAULT
  'seed'`, `digikala_product_id bigint UNIQUE NULL`, `learned_at timestamptz NULL`. CPU specs
  gain `integratedGraphics` (bool).
- Seed upsert keeps touching only seed ids, so learned parts survive restarts.
- `builder.Specs` gains `IntegratedGraphics *bool` (cpu). The seed CPUs get the flag curated
  in `seed.json`; for learned CPUs the verification step must confirm it (it becomes a
  compatibility field for CPUs there). The project 2 spec reader is **not** changed.
- **Display output is checked only by the interview, not added as a general builder rule**, so
  builder drafts without a graphics card yet, saved and shared builds and MCP are unaffected.
  The interview may drop the graphics card only when the chosen CPU has
  `IntegratedGraphics = true` from the catalog; unknown counts as no.

### Limits and cost
- The chat is stateless, so limits sit on requests, per visitor IP, with the existing
  `limiter`: chat turns 20 per hour; the suggest step (steps 2–4) 3 per hour.
- One suggest step makes at most 12 AI calls (matching, pick, retry, spec reads of picked
  Digikala parts; cached reads are free). Seed-part matching happens once per part and is then
  stored, so it is a one-off cost, not per visit.
- Background verification: at most 8 parts per build and 5 AI turns per part, and in total at
  most a quarter of `AI_DAILY_LIMIT` per day, so learning can't starve visitors.
- Every AI call (chat turns, matching, pick, retry, spec reads, verification) counts against
  the shared `AI_DAILY_LIMIT`; when it is reached, "Help me choose" answers
  "AI is busy today" and the rest of the site works.
- Time budget for the "suggest" step: 45 s end to end, with a progress list in the UI
  ("Reading your needs → Checking prices → Picking parts → Checking compatibility").

### UI sketch
```
┌ Help me choose ────────────────────────────────┐
│ 🤖 What will you use the PC for, and what's   │
│    your budget?                                │
│                 gaming and some editing, 60m 👤│
│ 🤖 Which games, and at what resolution?        │
│ [ type…                         ] [Send]       │
│                               [Suggest now]    │
└────────────────────────────────────────────────┘

┌ Your build · 58,400,000 of 60,000,000 tomans ──┐
│ CPU  Ryzen 5 7600   12.1m  in stock            │
│      why: strong for games, AM5 upgrade path   │
│      alternatives: i5-14400F (-1.3m)           │
│ GPU  RTX 4060 …  ✨  19.8m  in stock           │
│ …                                              │
│ ✓ all compatibility checks pass                │
│ [Use this build]   [Start over]                │
└────────────────────────────────────────────────┘
```

### Owner tools
- `shop-assist catalog learned` lists learned parts (id, name, source, date).
- `shop-assist catalog unmatch <id>` clears a catalog part's stored Digikala match, so the
  next interview matches it again.
- `shop-assist catalog remove <id>` deletes a learned part (refuses seed parts; builds that
  used it keep their saved copy via the existing snapshot columns, or the builder decides how
  `catalog_id` references are handled).

## Decisions made with the owner
- Project 3 is the AI needs interview (the budget-first suggested-builds idea was dropped).
- Short chat, not a single box.
- Parts come from the catalog plus Digikala, not the catalog alone.
- Learned Digikala parts are added to the catalog and **trusted at once** (no review queue).
- Before a part is added, the AI checks its specs with tools; sources are manufacturer spec
  pages first and Wikipedia second for CPUs and graphics cards, no API key.
- Approach B.
- Digikala is the only shop for now; other shops and cross-shop price combinations later.
- The interview is optional.

## My calls (owner can override)
- At most three follow-ups; "Suggest now" button; budget required.
- One build per interview plus up to two alternatives per part.
- Hard cap at the budget, with an honest "needs about X more" note.
- Stateless chat, transcript not stored.
- Verification and learning run after the answer, so the visitor doesn't wait for them.
- A part is learned only if every compatibility field is confirmed by a source; if a source
  disagrees with the AI's Digikala read, the source wins.
- Catalog-to-Digikala matching (seed parts) is also trusted at once and stored.
- Built-in graphics flag and the "display output" rule, so a no-graphics-card build is checked.
- Limits: 3 interviews/hour/IP; all AI calls share `AI_DAILY_LIMIT`.
- Manufacturer domain allowlist; optional `SPEC_SOURCES_PROXY_URL` for fetching makers' pages
  and Wikipedia from Iran.
- Owner CLI to list and remove learned parts and clear a wrong Digikala match.
- A separate cooler is always included (simpler budget split; boxed coolers aren't modelled).
- Learning needs the source to confirm the part's identity; storage is learned on identity
  alone.
- Display output is an interview-only check; no-graphics-card builds need a catalog CPU with
  confirmed built-in graphics.
- Warnings don't fail a build; mismatches and over-budget do.
- Request limits: 20 chat turns and 3 suggestions per hour per IP; at most 12 AI calls per
  suggestion; learning capped at a quarter of the daily AI limit.
- The stdio MCP server keeps reading the embedded seed catalog (learned parts appear only in the
  HTTP MCP endpoint, which reads the database).

## Left to the builder
- Prompt wording, JSON shapes, and package layout (suggested: `internal/interview`,
  `internal/specverify`, tool-call support added to `internal/llm`).
- The exact manufacturer allowlist and HTML-to-text reduction.
- How the fake endpoint in `cmd/fake-digikala` scripts the chat, pick, tool-call and
  verification flows, and how tests point the allowlist and Wikipedia at fake hosts.
- How `catalog remove` treats builds that reference the removed part.
- Persian/English strings, following the existing i18n files.
