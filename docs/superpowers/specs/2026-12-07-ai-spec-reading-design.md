# AI spec reading for Digikala products

## Intent
The catalog has 24 curated parts. Anything else must be added as a custom part, and most
users don't know the specs our compatibility checks need (socket, memory type, board size,
peak power), so those checks end in "not enough data". This project lets a user pick any
Digikala product as a part. The server asks an LLM to read the product's specs into our
normalized fields, marks them "read by AI, please check", and the user can correct them.
Compatibility stays decided by our Go rules, never by the AI.

This is project 2 of 3. It builds on Digikala pricing (project 1, merged). Project 3 (the AI
needs interview) will reuse the LLM client added here.

## Goals
- Each builder step gets **"Find on Digikala"** next to "Add custom part". It opens the
  existing Digikala search window. Picking a product makes it the step's part:
  - It is a custom part named with Digikala's title.
  - It is priced from Digikala, using the existing signed quote, with Update as today.
  - Its specs are read by AI.
- While the AI runs (about 2–5 s), the part card shows a "Reading specs…" state. The rest of
  the builder stays usable.
- The AI fills **only the current category's fields**, the same fields the custom-part form
  has today:

  | Category | Fields |
  |---|---|
  | CPU | socket, peak power |
  | Motherboard | socket, memory type, form factor |
  | Memory | memory type |
  | Case | supported board sizes |
  | Cooler | supported sockets |
  | Graphics | board power |
  | Power supply | rated wattage |
  | Storage | none (no AI call) |

- For a CPU, power means **peak** package power (e.g. 88 W for a Ryzen 5 7600, not 65 W TDP).
  This matches how the power check already works.
- A value missing from the page stays empty. The model is told never to guess. An empty field
  leads to the existing "not enough data" check result.
- AI-filled fields are marked ✨ "Read by AI, please check". Editing a field removes its mark,
  so it counts as entered by the user. The marks persist through save, reopen, share and
  duplicate.
- Everyone can use it, guests included, with a rate limit.
- AI results are stored per Digikala product and category. The next user who picks the same
  product gets the specs instantly, with no AI call.
- If the AI or the relay fails, the part is still added with its title and price, and a note
  says the specs could not be read. The user can type them in the existing spec form.
- Without `OPENAI_API_KEY`, AI reading is off. "Find on Digikala" still works, and the specs
  are left for the user to enter.
- Bilingual (fa/en), RTL-safe, consistent with the current builder.

## Non-goals
- The AI never decides compatibility and never changes catalog parts.
- No AI for prices, product matching or suggestions; those belong to project 3.
- No editing of the shared AI cache by users. A user's edits stay in their own build.
- No image or OCR reading. Text only.

## Anti-goals
- The relay key reaching the browser, logs, `.env.example` or a commit.
- Personal data sent to the relay. Only Digikala product data is sent: title and spec table.
- A wrong AI answer breaking a build. Output passes our existing normalization, and anything
  invalid is dropped. The worst case is an empty field.
- An AI-filled value looking like a user-confirmed one.

## Constraints
- **Relay:** OpenAI-compatible, at `https://dev.xaviro.ir/v1` (owner-provided).
  - Models have relay-specific names. Default `cx/gpt-5.6-luna`: about 2 s per call, and it
    passed a Persian extraction test.
  - `response_format` / structured outputs may not be supported, so rely on prompt
    instructions plus strict server-side parsing.
- **Settings** (server-side only, passed through `compose.yaml`):
  - `OPENAI_BASE_URL`
  - `OPENAI_API_KEY`
  - `OPENAI_MODEL` (default `cx/gpt-5.6-luna`)
  - `OPENAI_PROXY_URL` (optional, same rules as `DIGIKALA_PROXY_URL`)
  - The key is never logged. `.env.example` gets empty placeholders only.
- **Digikala spec table:** not yet confirmed against the live API, because project 1's
  fixtures were hand-built. The client must read it defensively. Expected:
  `data.product.specifications[]` with `title` and `attributes[]` of `{title, values[]}`. If
  it is missing or unreadable, the AI gets the title alone. The live test must also cover the
  product endpoint before release.
- **Timeouts:** server write timeout is 20 s. The spec read, including the Digikala product
  fetch, must finish within that.
- Stdlib only, no new Go module dependencies. Single Go image, no new runtime process.
- Testing rule (CLAUDE.md): frontend Playwright is the final check. Go unit tests from TDD
  steps are fine.

## Approaches
- **Go server calls the relay (chosen).** A small Go client calls `chat/completions`. The key
  stays server-side, results are cached in PostgreSQL, and our normalization is the safety net.
- Browser calls the relay. Rejected: it exposes the key.
- Python or MCP sidecar. Rejected: a second process in the single Go image for one HTTP call.
- Relay structured-output mode. Rejected as a dependency: support varies across relay models.
  Prompt plus strict parsing works with every model.

## Design decisions
- **Endpoint:** `POST /api/specs/digikala` (same-origin `mutation`), body
  `{"digikalaToken": "...", "category": "cpu"}` (see the builder-check decisions below).
  - Response: `{"specs": {...}, "aiFields": ["socket","powerWatts"], "cached": true|false}`.
  - Errors:
    - `ai_disabled` 503
    - `ai_unavailable` 502
    - `rate_limited` 429
    - `invalid_request` 400
    - `digikala_unavailable` 502 (product fetch failed)
- **Rate limits:**
  - Only uncached reads count: 10 per IP per hour.
  - Cached reads are free and unlimited, subject to the existing general limits.
  - `AI_DAILY_LIMIT` (default 500) caps uncached reads per server per day, as a guard against
    distributed abuse. When it is reached, the response is `rate_limited`.
- **Cache:** table `ai_spec_reads(product_id bigint, category text, specs jsonb,
  ai_fields text[], model text, read_at timestamptz, PRIMARY KEY (product_id, category))`.
  - Only successful reads are stored, including reads with all fields empty, so a hopeless
    page isn't retried forever.
  - Failures are not stored.
- **Prompt:**
  - The system message lists only the category's fields, with allowed formats and examples:
    - Sockets like `AM5` / `LGA1700`.
    - Memory `DDR4` / `DDR5`.
    - Form factors `ATX` / `Micro-ATX` / `Mini-ITX`.
    - Watts as integers.
    - CPU power means peak or maximum package power (PPT / Max Turbo Power), and GPU power
      means total board power.
  - It requires a single JSON object, with `null` for anything not stated.
  - The user message holds the product title and the spec table as plain "title: value" lines.
- **Parsing:**
  - Take the first JSON object in the reply.
  - Map it onto `builder.Specs`, keep only the category's fields, and run `NormalizeSpecs`.
  - Drop values the existing known-value checks reject (unknown socket, out-of-range watts).
  - `aiFields` lists the fields that survived.
- **Data model:**
  - Selections gain `aiFields` (field names) for custom parts. A new column
    `build_selections.ai_fields text[]` is added by migration.
  - The server keeps `aiFields` only for fields that are present in the selection's specs.
  - The client removes a field from `aiFields` when the user edits it. No signing: specs are
    user-editable by design, and the mark is informational.
- **Frontend:**
  - "Find on Digikala" reuses `DigikalaPicker`. Picking creates a custom part with
    `withDigikalaPrice` and then calls the spec endpoint.
  - The part card shows ✨ per AI field, and the custom spec form shows the same marks.
  - Shared and profile views show the marks read-only.
- **Settings and availability:** `/api/features` gains `{"aiSpecs": bool}`. It is true when
  Digikala is enabled and a key is set.
- **Tests:**
  - Go unit tests for the LLM client against an `httptest` fake: a good JSON reply, JSON
    wrapped in prose or code fences, an invalid value dropped, timeout or 5xx mapped to
    `ai_unavailable`, and the key sent only in the header.
  - Go unit tests for the parser per category, the cache and the rate limits.
  - Playwright, against a fake OpenAI-compatible endpoint in `compose.test.yaml` (extend the
    fake Digikala server or add one): find a CPU on Digikala, see ✨ specs and the price, edit
    one field so its mark goes away, save, reopen, and the marks persist.
  - Also check that the part is still added when the fake LLM returns 500.

## Decisions from the builder check (my calls)
- **The request carries the picked product's signed quote token.**
  - The endpoint takes `{"digikalaToken": "...", "category": "cpu"}` instead of a bare product
    id, and the server reads the product id from the verified token. Only products the server
    itself returned can be read, which stops guests spending AI calls on arbitrary ids.
  - An invalid token returns `invalid_quote` 400.
- **Wrong category.**
  - The model also returns `"matchesCategory": true|false`. When it is false, the part is
    still added. The card warns "This doesn't look like a CPU — check the product", and no
    fields are marked.
  - The row is cached together with the flag.
- **Cache freshness.**
  - Reads made from the title alone, because the spec table was missing or unreadable, are
    **not cached**.
  - Cached rows carry `parser_version` (an integer constant in code) and `read_at`. A row with
    an older parser version, or older than 90 days, counts as a miss and is re-read.
  - Bumping the constant after a parser fix re-reads stale results gradually, with no manual
    DB work.
- **Changing the part replaces specs and marks.**
  - Picking another product, switching to a catalog part, or clearing the part replaces
    `specs` and `aiFields` wholesale.
  - Update (re-quote) never touches specs.
  - Editing the custom name keeps the specs and marks.
  - Re-picking the same product uses the cache.
- **Saving during a read.** While a read is in progress, the Save button shows "Reading
  specs…" and is disabled. Reads take about 2–5 s and are bounded by the timeout, so a save
  can never store a half-read part.
- **Time budget and concurrency.**
  - Digikala product fetch: 6 s. LLM call: 12 s. The two run sequentially, inside the 20 s
    write timeout.
  - The cache write uses a context detached from the request, bounded to 2 s, so a finished
    read is kept even if the browser left.
  - Identical concurrent reads (same product and category) are collapsed: one LLM call, and
    the other requests wait for its result. This uses a small in-process map; it is stdlib, so
    no new dependency.
- **Rate-limit counting.**
  - The per-IP hourly limit counts attempts that reach the LLM. Cache hits and collapsed
    waiters don't count.
  - The `AI_DAILY_LIMIT` counter is in memory and resets on restart. This is accepted:
    restarts are rare, and the per-IP limit still applies.
- **Digikala client.**
  - A separate optional interface, `pricing.SpecSource` with
    `Specs(ctx, id) (ProductSpecs, error)`, is implemented by the Digikala client. It returns
    the title plus `[]SpecRow{Group, Title, Value}`.
  - The handler checks for this capability. `PriceSource` and the existing fakes stay
    unchanged.
  - It reuses the same `/v2/product/{id}/` response and cache as `Product()`.
- **Form factors.** The prompt asks for our canonical tokens (`EATX`, `ATX`, `MATX`, `ITX`),
  and the existing `formFactorAliases` also map the long names. The UI keeps showing the
  labels it shows today.

## Left to the builder
- Exact prompt wording and examples, the JSON extraction helper, and per-call timeouts within
  the 20 s budget.
- UI copy, the ✨ treatment, and where "Find on Digikala" sits beside "Add custom part".
- Whether the fake LLM lives in `cmd/fake-digikala` or its own command.
- What the search window is pre-filled with for "Find on Digikala" (empty or the category
  name).
