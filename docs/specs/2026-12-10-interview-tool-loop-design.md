# Interview tool loop: specs before the pick, a Go-checked agent build, web spec lookup

Date: 2026-12-10. Status: draft for owner approval. Builds on
`2026-12-10-interview-guided-steps-design.md` (steps, `Needs`, Go repair) and
`2026-12-07-ai-spec-reading-design.md` (spec reads). Brainstorm notes and the relay
test results are in `2026-12-10-interview-tool-loop-ideas.md`.

**This changes an earlier rule.** The guided-steps spec allowed one AI pick and
no second pick, because the relay was slow. This design lets the AI take more
turns, but only when the first one fails Go's check, and always inside a hard
deadline with a fallback. The owner asked for this direction on 2026-12-10.

**Owner decisions, 2026-12-10:**

- The interview deadline goes from 60 s to 90 s.
- Web lookups run every time a needed field is missing. There is no fixed
  per-build count; only the deadline and the AI budget limit them. The cost
  (about 8.6k input tokens per lookup on the relay) is accepted.
- **The seed catalog is removed.** Part data comes from Digikala and grows in
  our database through spec reads, web lookups and tool calls (section 6).
- Spec data we fetch is stored in the database. The next request reuses it and
  gives it to the AI directly, instead of making another tool call (section 5).

## Why

Today the AI picks from **titles and prices only**. Specs are read after the
pick, and Go then repairs mismatches with at most 3 extra reads
(`maxRepairReads`). The AI guesses socket, memory type and wattage from titles,
so builds fail checks and repairs run out. Spec reads are one AI call per
part, even when Digikala's spec table states the value plainly.

Live relay tests on 2026-12-10 (`dev.xaviro.ir`, `gpt-6.2-sol`):

- Chat Completions with function tools works: about 5 s, 3 parallel tool calls in one turn.
- The Responses API with built-in `web_search` works: about 9 s, correct maker
  specs with the source URL.
- `web_search` together with our own function tool in one Responses request works:
  about 10 s, from a Persian Digikala title to normalized specs and the maker URL.

## Goals

- Go reads the common spec fields from Digikala's spec table without AI.
- The AI sees normalized specs when it picks, not only titles.
- The AI can search Digikala again, ask for specs, and have Go check a build,
  through tools that Go runs.
- When Digikala's table lacks a field the checks need, the AI can look it up on
  the maker's site through web search. The value is validated by Go and stored
  with its source URL.
- Best case stays one AI turn, as today. Extra turns happen only to fix a
  failed check or a missing spec.
- Every build ends inside the request deadline, either from the loop or from the fallback.
- Everything we fetch updates what we store at once (owner rule, 2026-12-10).
- A part's specs are fetched once and then served from the database to every
  later request and to the AI. No tool call or AI read is repeated for a field
  we already hold.
- The curated seed catalog is gone. Stored Digikala parts replace it, growing
  with use.

## Non-goals

- Streaming progress to the UI. It is worth doing next, as a separate spec.
- Changing the guided steps, `Needs` or compatibility rules.
- Replacing `specverify` (background verification against maker pages). It stays.
- Stored part rows as interview candidates. Candidates still come from live
  Digikala searches; stored rows only supply their specs.
- Storing prices for reuse. Prices always come from the live search.

## Anti-goals

- The AI deciding compatibility, budget or brand. `check_build` and the final
  Go check decide; brand is forced by Go in every search.
- A spec value used in a check that Go's normalization did not accept.
- A web-sourced value without a stored source URL, or from a host that is not
  an allowed maker domain.
- An open-ended loop: every turn, tool call, web lookup and second is capped.
- An API key or raw web page text in logs.

## Approaches considered

- **A. Specs in the pick payload, no loop.** Go parser, then cache, then AI read
  before the pick, specs added to the single pick. Cheap and fast, but the AI
  still cannot search again or learn from a failed check.
- **B. Full agent loop from an empty start.** The AI does every search itself.
  Flexible, but every build costs 3–5 turns (30–70 s).
- **C. Hybrid (chosen).** Go runs today's searches and spec reads first, so turn 1
  looks like today's pick but with specs. The AI gets tools only to fix what
  Go's check rejects. Best case is 1 turn; bad cases get real fixes. A is built
  first as phase 2 and stays as the fallback path.

## Design

### 1. Go spec parser (`internal/specparse`, new)

`Parse(category, rows []pricing.SpecRow) (builder.Specs, []string)` returns the
fields it read and their names. It is a pure function, table-tested on real
Digikala rows from `internal/digikala/testdata`.

- It matches row labels in Persian and English (e.g. «سوکت», «نوع حافظه»,
  «فرم فاکتور», «توان», Socket, Memory Type, Form Factor, Wattage). Values go
  through the existing `builder.NormalizeSpecs` rules (AM5, LGA1700, DDR5, MATX,
  watts with Persian digits).
- It covers the fields the checks use: `socket`, `sockets`, `memory`,
  `formFactor`, `formFactors`, `powerWatts`, `integratedGraphics`, RAM sticks
  and capacity, board slots, drive type and capacity.
- A field it cannot read cleanly is left out, never guessed.

`specread.Reader` uses it on every miss: parse first, then send the AI only the
fields still missing for `builder.CategoryFields(category)`. When the parse
covers every field, there is no AI call. `ParserVersion` becomes 4.

Each field records where it came from: `parsed` (Go), `table` (AI read of the
Digikala table), or `web` (web lookup). `AIFields` keeps its meaning (any field
not read by Go) so the UI's "AI-read, editable" marking still works.

### 2. Web spec lookup (`internal/specread`, new step)

When fields the checks need are still missing after parse and table read, the
reader can make one web lookup:

- One **Responses API** call (`POST {OPENAI_BASE_URL}/responses`) with the
  built-in `{"type":"web_search"}` tool, plus a `save_specs` function tool whose
  JSON schema lists only the missing fields, with enums where the values are fixed.
  - The input is the Digikala title, the category and the missing fields.
  - The prompt asks the AI to search the maker's site and call `save_specs`
    with values and `sourceUrl`.
- `internal/llm` gets a `Respond(ctx, input, tools)` method for this path, using
  the same base URL, key, proxy, timeouts and log redaction as `Converse`.
- Go accepts a value only when:
  - `sourceUrl` is https and its host is in the maker allowlist
    (`msi.com`, `asus.com`, `gigabyte.com`, `asrock.com`, `amd.com`,
    `intel.com`, `nvidia.com`, `corsair.com`, `kingston.com`, `samsung.com`,
    `wdc.com`/`westerndigital.com`, `seagate.com`, `lian-li.com`,
    `deepcool.com`, `coolermaster.com`, plus local makers the owner adds);
    subdomains count;
  - the value passes `NormalizeSpecs` / `ValidateSpecs`.
- Go always sends the allowlist as `filters.allowed_domains` on `web_search`.
  A live test on 2026-12-10 confirmed the relay accepts it: it searched only
  gigabyte.com and read the B760M DS3H DDR4 board correctly as LGA1700 / DDR4 / MATX.
  The host check on `sourceUrl` stays as a second guard.
- The result is saved in the part store (section 5) with source `web` and the URL.
- Limits: 15 s per lookup. A lookup runs every time a needed field is missing
  (owner decision), limited only by the request deadline and the AI budget.
  A lookup that would pass the deadline goes to the background (`Learner`)
  instead, so the next visitor gets the stored value.
- Config: `WEB_SPEC_LOOKUP=on|off` (default `off` until phase 3 ships).

### 3. Specs in the pick (phase 2, also the fallback path)

`Suggester.candidates` stays as it is: live searches, brand forced, sellable
only, size fit, nearest to target. After it runs, Go reads specs for every
candidate in parallel: cache, then parse, then the AI table read only for
missing fields. This uses the existing `run.read`, with no web lookup here.

- `pickPayload` items gain `specs` with the normalized fields.
- Go marks, but does not drop, candidates that cannot pair with any candidate
  of a dependent slot (e.g. a board whose socket matches no CPU candidate). It
  drops them only when the slot still has another candidate.
- Repair works as today, but with specs already read, so its 3-read cap
  rarely matters.

This phase alone should make failed checks rare. It ships before the loop.

### 4. Agent loop (`internal/interview/agent.go`)

It runs on Chat Completions through `llm.Client.Converse`, which already handles tools.

**Turn 1** carries what today's pick carries: needs, budget, targets,
preferences and candidate lists, plus the specs from section 3. The system
prompt is today's `pickPrompt` (`Step: build`) plus the tool rules. If the AI's
first reply is a final pick that passes Go's check, the build is done in one
turn, as today.

**Tools**, all run by Go:

| Tool | Arguments | Go returns |
|---|---|---|
| `search_digikala` | `slot`, `query` (Persian or English), optional `maxTomans` | Up to 8 new candidates: `id`, `title`, `priceTomans`, `count`, and `specs` from cache or parse only. Go applies the visitor's brand, the sellable check, the slot check, the size fit and `maxTomans`. Ids join the run's candidate set. |
| `get_specs` | `ids` (at most 6) | Normalized specs per id with each field's source, from cache, parse, table read, and web lookup when allowed and within limits. |
| `check_build` | `picks` (`{slot: id}`) | `passing`, `failures` (rule id plus a short English reason with both values, e.g. "cpu socket AM5, board socket LGA1700"), `totalTomans`, `budgetTomans`, `shortTomans`, per-slot `targetTomans`. |

The **final answer** is today's JSON: `picks`, `why`, `alternatives`, using
only known ids. Then:

1. Go runs the full check.
2. If the check fails and the loop has a turn and time left, Go replies once
   with the failures as a tool-style user message and continues.
3. Otherwise Go runs today's `repair` on the final picks and returns the result.

**Limits.** One `loopBudget` is shared by turns, spec reads and web lookups:

| Limit | Value |
|---|---|
| Turns | 5 |
| Tool calls per build | 12, of which at most 6 searches |
| AI calls (`MaxAICalls`) | 24, turns, table reads and web lookups together; a safety stop, not a quota |
| Per-turn timeout | 22 s (today's `pickTimeout`), one retry on a stall, as today |
| Request deadline | `suggestTimeout` raised from 60 s to 90 s; `suggestWrite` to 95 s |

When less than 25 s remains, Go stops offering tools (`tool_choice: "none"`) and
asks for the final answer.

**Fallback.** If the loop fails (relay error, malformed or unknown ids, out of
turns without a final answer), Go uses the best attempt it saw. That is the
last `check_build` with the fewest failures, or the initial candidates' cheapest
valid set. It runs `repair` on that attempt and returns it, with failures shown
as today. Only a relay failure on turn 1 with no time left returns
`ErrAISlow` / `ErrUnavailable`, as today.

**Untrusted text.** Digikala titles and web-sourced values are data. Go never
acts on text inside them. Every id, value and price the AI returns is checked
against what Go itself fetched.

**Switch.** `INTERVIEW_AGENT=on|off` (default `off`). Off runs the phase 2
pipeline. This allows comparing the two on the live relay before switching
the default.

### 5. Stored part store (reuse instead of another tool call)

`ai_spec_reads` becomes the **part store**: one row per Digikala product and
category. A migration renames it to `digikala_parts` and adds:

| Column | Purpose |
|---|---|
| `title`, `title_en`, `brand` | Last seen Digikala title and brand, for listing and search |
| `field_sources` (jsonb) | Per field: `parsed`, `table`, `web` or `user` |
| `source_url` | Maker page a `web` field came from |
| `first_seen_at`, `seen_at` | When we first and last fetched the product |
| `verified_at` | Last `specverify` confirmation, if any |

`specs`, `ai_fields`, `matches_category`, `model`, `parser_version` and
`read_at` stay.

**Reuse rule.** A product's specs do not change, so a stored field is reused
with no expiry. The 7-day `MaxAge` for spec reads is removed. A field is read
again only when:

- it is missing and a check needs it;
- a `ParserVersion` bump adds a field we never read;
- `specverify` reports a different value.

Prices are never stored for reuse; they come from the live search.

**The AI gets stored data first.**

- Candidates in the pick payload carry stored specs.
- `search_digikala` results carry stored specs for every product already in
  the store.
- `get_specs` answers stored fields straight from the database, with no AI
  call; it reads only the fields still missing.
- The prompt tells the AI that a candidate with full `specs` needs no `get_specs` call.

Every fetch updates the store at once: a search refreshes `title` and `seen_at`
for known products, and a read or lookup saves its fields. The interview, the
manual builder's spec reads and `specverify` all write to the same store.

### 6. Seed catalog removal

The curated seed (`internal/catalog/seed.json`, 24 parts, loaded into
`catalog_parts` by `postgres.seed`) is removed. So are the presets built on it
(`presets.json`).

- **Manual builder** (`Builder.tsx`, `GET` catalog in `httpapp/builds.go`):
  - the part list per category becomes stored parts from the part store,
    newest `seen_at` first, plus the live Digikala search the builder already
    has (`findOnDigikala`);
  - prices for listed stored parts come from a live search or quote when
    shown, never from the store;
  - when the store is empty for a category, the builder opens the Digikala
    search directly.
- **Catalog suggestions** (`catalog.Suggest`, `httpapp` `.suggestions()`):
  rank stored parts against the build with the same rules.
- **Presets** (`httpapp` `.presets()`, MCP `get_presets`): removed. The
  interview replaces them.
- **MCP server** (`internal/mcp`): its "browse curated parts" tools list stored
  parts, and the instruction text drops "curated" and "presets".
- **Saved builds** that point to seed part ids: the rows in `catalog_parts`
  stay, marked `origin='retired'` and hidden from listings, so old builds still
  open. Startup no longer seeds.
- `catalog_parts` rows of other origins (user custom parts) stay as they are.

### 7. Result and UI

`interview.Result` is unchanged, except that each selection's specs carry their
field sources and, for web fields, `sourceUrl`. In the build result
(`Interview.tsx`, `PartSpecs` in `PartStep.tsx`), AI-read fields keep their
editable marking. Web fields also show the maker host as a link
(e.g. "msi.com"). Persian and English strings go through `useI18n`.

The wait screen copy changes to mention a longer wait ("up to about a
minute and a half"). Real progress is a follow-up.

## Errors

Unchanged codes: `ai_slow`, `unavailable`, `brand_unavailable`,
`choice_unavailable`, `rate_limited`. A build that leaves the loop through the
fallback is not an error. It returns with `passing` set as Go found it.

## Config summary

| Variable | Default | Purpose |
|---|---|---|
| `INTERVIEW_AGENT` | `off` | Run the tool loop instead of the single pick |
| `WEB_SPEC_LOOKUP` | `off` | Allow Responses API web lookups for missing spec fields |

Both are server-side only, added to `.env.example` (no secrets) and passed through `compose.yaml`.

## Testing

Per CLAUDE.md, the final check is the Playwright suite (`web/e2e`). Go unit
tests added by the plan's TDD steps may stay.

- **Go unit tests:**
  - `specparse` table tests on testdata rows;
  - the reader skips the AI when the parse covers all fields;
  - web lookup accepts allowlisted hosts and rejects others or invalid values;
  - the loop's tool dispatch, limits, deadline switch and fallback, with a fake `Converse`.
- **Fake relay** (`cmd/fake-digikala`):
  - add `Step: build` replies: a one-turn final pick, and a scripted
    `check_build` → `search_digikala` → final sequence for a socket mismatch;
  - add `POST /openai/v1/responses` returning a `save_specs` call with a URL on
    the fake maker host (`SPEC_SOURCE_HOSTS`).
- **Playwright** (`web/e2e/interview.spec.ts`), with `INTERVIEW_AGENT=on` and
  `WEB_SPEC_LOOKUP=on` in `compose.test.yaml`:
  1. A build passes in one turn.
  2. A first pick with a socket mismatch ends as a passing build after the loop.
  3. A part with a missing socket in its Digikala table shows the value with a
     maker-host source link.
  4. A relay failure shows today's error message.
  5. A second interview for the same parts makes no spec read or web lookup.
     The fake relay counts calls, and the test checks the count did not grow.
  6. The manual builder lists parts stored by an earlier interview, with no
     seed parts and no presets; an empty category opens the Digikala search.
  7. A saved build made before the seed removal still opens.

## Phases

1. Go spec parser, with the reader using it (`ParserVersion` 4).
2. Part store: migration to `digikala_parts`, field sources, no-expiry reuse,
   stored specs in search results.
3. Specs in the pick payload, with the Go pairing marks.
4. Web spec lookup (`llm.Respond`, `allowed_domains`, host check), behind `WEB_SPEC_LOOKUP`.
5. Agent loop, behind `INTERVIEW_AGENT`. Compare on the live relay, then the
   owner decides the default.
6. Seed catalog removal: manual builder, suggestions and MCP move to the part
   store; presets removed; seed rows retired.

Each phase ships on its own and leaves the interview and the manual builder working.

## Open questions for the owner

1. The maker allowlist in section 2 is a starting list. Which local or other
   brands should be added (for example Green, Tsco)?
