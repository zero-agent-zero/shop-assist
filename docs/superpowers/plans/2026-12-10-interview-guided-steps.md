# Interview Guided Steps Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the AI chat with guided tap steps, build every interview part from live Digikala searches with fresh data, and make one AI pick (plus spec reads) the whole AI cost of a build.

**Architecture:** The browser collects `Answers`; Go turns them into `Needs` (`profile.go`) and runs the existing suggester, now Digikala-only (no catalog candidates, no match step). After one pick, Go repairs failed checks itself instead of a second AI pick. Spec reads run in parallel with per-call limits; stored reads expire after 7 days; learned parts upsert.

**Tech Stack:** Go (`internal/interview`, `internal/httpapp`, `internal/specread`, `internal/postgres`, `cmd/*`), React + TypeScript, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-10-interview-guided-steps-design.md` (builds on `2026-12-10-interview-preferences-design.md`).

## Global Constraints

- Interview build parts come only from live Digikala searches; never from `catalog_parts` (seed or learned).
- Steps make no AI calls. A normal build: 1 pick call + spec reads of picked parts (fresh stored reads cost none) + at most 3 repair reads.
- No second AI pick. Per-call limits: pick 20 s, spec read 12 s; request limit stays 45 s.
- `specread.MaxAge` = 7 days. `LearnPart` updates an existing learned row (never a seed row).
- Errors: pick timeout → 503 `ai_slow`; keep `unavailable`, `brand_unavailable`, `budget_needed`, `ai_busy`, `rate_limited`.
- Budget presets 40/70/100/150/250 million tomans; custom amount in million tomans.
- New UI strings in both `fa.json` and `en.json`.
- Final verification: full Playwright in `compose.test.yaml` (CLAUDE.md). Go unit tests from these tasks stay. PostgreSQL tests run with `TEST_DATABASE_URL` against the dev db on `127.0.0.1:5432`.
- Run `graphify update .` after code changes. Never log or commit `OPENAI_API_KEY`.
- The working tree holds the owner's unrelated uncommitted changes; stage only each task's files (split hunks with `git apply --cached` when a file is shared).

## Review Focus

- A Digikala search returns only accessories (e.g. case fans for "کیس") → those are offered; the spec read's `MatchesCategory=false` must make repair try another candidate, not fail the build. (Task 3 test.)
- Every candidate of a category is over its target → still offered (nearest), and budget repair picks the cheapest that fits. (Task 3 test.)
- Office build (no graphics) where no candidate CPU reads as `integratedGraphics: true` → result with `display_output` failure, not an error. (Task 3 test.)
- Visitor taps Back after the budget step and changes use → answers for skipped steps (detail, GPU brand) are cleared. (Task 7 e2e.)
- Custom budget "0", "abc" or above max → Build disabled with a hint, no request. (Task 7 e2e.)

---

### Task 1: Answers → Needs

**Files:** Create `internal/interview/profile.go`, `internal/interview/profile_test.go`.

**Interfaces — Produces:**
```go
type Answers struct {
    Use          string   `json:"use"`    // gaming | work | office | mixed
    Detail       string   `json:"detail"` // 1080p | 1440p | 4k | photo | video | render | ai | ""
    BudgetTomans int64    `json:"budgetTomans"`
    Tier         string   `json:"tier"`
    CPUBrand     string   `json:"cpuBrand"`
    GPUBrand     string   `json:"gpuBrand"`
    Priorities   []string `json:"priorities"`
    Note         string   `json:"note"` // ≤300 runes after trim
}
var ErrInvalidAnswers = errors.New("invalid answers")
func NeedsFrom(a Answers) (Needs, error) // ErrBudgetNeeded for a bad budget, ErrInvalidAnswers for an unknown use/detail
```
Profiles are a `map[string]profile` keyed `use` or `use/detail` with the spec's share table, `needsGraphics`, and a `want` per category (English, short). `gaming` without detail → `gaming/1080p`; `work` without detail → `work/video`. Detail not valid for the use → `ErrInvalidAnswers`. Summary = `"<use> <detail>"` plus `"; note: <note>"` when a note is given (truncate to 200 runes by `Normalize`). Note > 300 runes → truncated, not an error. Queries = `defaultQueries`. Result goes through `Normalize`.

- [ ] **Step 1: Failing tests** `TestNeedsFromProfiles` (table): office → `NeedsGraphics=false`, no graphics part; work/photo → false; gaming/4k → true and graphics share > cpu share; work/ai graphics share is the largest; every result sums to 1 (1e-9). `TestNeedsFromRejects`: use "x" → `ErrInvalidAnswers`; office+detail "4k" → `ErrInvalidAnswers`; budget 0 → `ErrBudgetNeeded`. `TestNeedsFromNote`: note "needs Premiere" appears in `Summary`; 400-rune note does not error. `TestNeedsFromKeepsPreferences`: tier/brands/priorities pass through `Normalize`.
- [ ] **Step 2:** `go test ./internal/interview -run TestNeedsFrom` → FAIL (undefined).
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Same command → PASS; `go test ./internal/interview` → PASS.
- [ ] **Step 5:** Commit "Build interview needs from guided answers".

### Task 2: Digikala-only candidates

**Files:** Modify `internal/interview/candidates.go`, `suggest.go`, `pick.go`, `suggest_test.go`, `cmd/shop-assist/main.go`.

**Interfaces:**
- `Options.Catalog` removed; `CatalogStore`, `match`, `matchPrompt`, `knownNoMatch`, `rememberNoMatch`, `noMatch`, `catalogPlatformFits`, `platformCategories` removed. `candidate.part` removed (all candidates are Digikala, id `d:<productId>`).
- `candidates(ctx, needs) (map[builder.Category][]candidate, error)`: per category, `Search(brandQuery(...))`, keep `sellable` + `matchesBrand`, dedupe, then `closest(list, target)` with `maxPerSource` = 6.
- `integratedGraphics` now takes the read specs: `func hasIntegratedGraphics(s builder.Specs) bool`; `display_output` and the alternatives filter use the selection's specs.
- Test rig: `newRig(parts)` turns each fixture into a Digikala search result for `defaultQueries[category]` (product id 100+i, title = part ID) and a `reader.results` entry with its specs; helper `dk(partID string) string` returns its `d:` id. `goodPicks` uses `dk(...)`.
- [ ] **Step 1: Failing test** `TestSuggestUsesOnlyDigikala`: a fake catalog would no longer be wired; assert every selection has `CatalogID == ""`, `Digikala != nil`, and the pick payload ids all start with `d:`; and searches were made for all 8 queries. Port existing suggest tests to the new rig (delete `TestSuggestUsesCatalogFirst`, `TestMatch*`, `TestSuggestSearchesPlatformWhenCatalogCannotFit`, `TestSuggestCoherentPlatformSkipsSearch`, `TestSuggestSearchesWhenCatalogIsThin`; keep the rest, changing ids).
- [ ] **Step 2:** `go test ./internal/interview` → FAIL.
- [ ] **Step 3:** Implement; drop `Catalog: db` in `cmd/shop-assist/main.go`.
- [ ] **Step 4:** `go vet ./... && go test ./internal/interview ./internal/httpapp` → PASS.
- [ ] **Step 5:** Commit "Take every interview part from a live Digikala search".

### Task 3: One pick, Go repairs, parallel reads, per-call limits

**Files:** Modify `internal/interview/suggest.go`, `pick.go`; create `internal/interview/repair.go`, `repair_test.go`; modify `internal/httpapp/interview.go`, `interview_test.go`.

**Interfaces:**
- `Suggest` makes exactly one pick call; `pickMessages(first)`/`feedback` retry path removed.
- `func (r *run) repair(ctx context.Context, a *attempt) (*attempt, error)` — order cpu, motherboard, memory, cooler, case, power for mismatch/`display_output`; then budget by the part most over its target. For each, try other candidates of that category cheapest first; keep the first that lowers the failure count without adding one. At most `maxRepairReads = 3` reads that are not already in `r.reads`. A candidate whose read says `MatchesCategory=false` is skipped. An invalid pick (unknown id, non-matching category) is repaired the same way: the missing/invalid category gets the cheapest candidate that reads as that category.
- Reads of picked parts run concurrently: `r.reads` guarded by a `sync.Mutex`; `aiBudget.take` guarded by a mutex.
- `const pickTimeout = 20 * time.Second; const readTimeout = 12 * time.Second` (context per call).
- `var ErrAISlow = errors.New("ai slow")` when the pick call's own deadline passes. httpapp maps it to 503 `ai_slow`.
- [ ] **Step 1: Failing tests** `TestRepairFixesSocketMismatch` (pick an AM4 CPU with an AM5 board → result passing, `chat.count("Step: pick") == 1`); `TestRepairFixesBudget` (pick over budget, cheaper fitting parts exist → passing, total ≤ budget; also a category whose every candidate is over its target still gets a part); `TestRepairSkipsWrongCategory` (picked case is a fan pack with `MatchesCategory=false` → another case chosen); `TestRepairOfficeWithoutIGPU` (no CPU reads integrated graphics → result returned with `display_output` failure, no error); `TestRepairReadCap` (more than 3 unread tries → stops, returns best); `TestPickTimeoutIsAISlow` (chat blocks past ctx deadline → `ErrAISlow`); `TestParallelReads` (8 picked parts, reader sleeps 50 ms each → Suggest under 250 ms); httpapp `TestSuggestEndpointAISlow` → 503 `ai_slow`. Delete `TestRetryFixesMismatch`, `TestRetryFailureKeepsFirstAttempt`, `TestAttemptTieBreak` if they only cover the retry.
- [ ] **Step 2:** `go test ./internal/interview ./internal/httpapp -run 'Repair|AISlow|Parallel'` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test -race ./internal/interview ./internal/httpapp` → PASS.
- [ ] **Step 5:** Commit "Pick once and let Go repair the build, with parallel reads and per-call limits".

### Task 4: Fresh part data

**Files:** Modify `internal/specread/reader.go` (+ its test), `internal/postgres/catalog.go`, `internal/postgres/catalog_test.go`.

**Interfaces:** `specread.MaxAge = 7 * 24 * time.Hour`. `LearnPart` → `INSERT … ON CONFLICT (id) DO UPDATE SET category, manufacturer, model, source_url, specs, learned_at = excluded.* WHERE catalog_parts.origin='learned'`; a unique violation on `digikala_product_id` (a seed row owns the product) returns `(false, nil)`. Returns true when inserted or updated.
- [ ] **Step 1: Failing tests** specread `TestCachedReadExpiresAfterAWeek` (stored read 8 days old → read again, row replaced; 6 days → reused). postgres: change `TestLearnPartAndList`'s relearn to expect `ok == true` and add `TestLearnPartUpdatesLearnedRow` (relearn with a new model and specs → row shows them; `learned_at` updated) and `TestLearnPartNeverTouchesSeed`.
- [ ] **Step 2:** `go test ./internal/specread` → FAIL; `TEST_DATABASE_URL=postgres://shop_assist:$POSTGRES_PASSWORD@127.0.0.1:5432/shop_assist?sslmode=disable go test ./internal/postgres -run LearnPart` → FAIL (`POSTGRES_PASSWORD` from `.env`, not printed).
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Same commands → PASS; `go test ./internal/specverify` → PASS.
- [ ] **Step 5:** Commit "Keep stored part data fresh: weekly spec reads, learned parts update".

### Task 5: Suggest takes answers; chat removed

**Files:** Modify `internal/httpapp/interview.go`, `interview_test.go`, `cmd/shop-assist/main.go`; delete `internal/interview/chat.go`, `chat_test.go` (move the `Normalize`/preference tests to `needs_test.go`).

**Interfaces:** `RegisterInterview(mux, suggester Suggester, origin string, daily *aiquota.Daily)`; only `POST /api/interview/suggest` with body `{answers: Answers, locale}`. `NeedsFrom` errors: `ErrBudgetNeeded` → 422 `budget_needed`, `ErrInvalidAnswers` → 400 `invalid_request`. Chat limiter and `chatTimeout`/`chatWrite` removed. `POST /api/interview/chat` → 404.
- [ ] **Step 1: Failing tests** update httpapp suggest tests to send `answers`; add `TestSuggestEndpointAnswers` (office answers → suggester receives `NeedsGraphics=false`), `TestSuggestEndpointBadAnswers` (unknown use → 400), `TestChatEndpointGone` (404). Delete chat endpoint tests.
- [ ] **Step 2:** `go test ./internal/httpapp` → FAIL.
- [ ] **Step 3:** Implement; update `main.go`.
- [ ] **Step 4:** `go vet ./... && go test ./internal/...` (PG tests skip without the env) → PASS.
- [ ] **Step 5:** Commit "Suggest builds from guided answers and retire the interview chat".

### Task 6: Fake relay without chat

**Files:** Modify `cmd/fake-digikala/main.go`.
- [ ] **Step 1:** Remove `Step: chat` and `Step: match` handling and `chatReply`/`matchReply`; update the header comment.
- [ ] **Step 2:** `go build ./cmd/fake-digikala && go vet ./cmd/fake-digikala` → no output.
- [ ] **Step 3:** Commit "Drop chat and match from the fake relay".

### Task 7: Guided steps UI

**Files:** Modify `web/src/lib/api.ts`, `web/src/pages/builder/Interview.tsx`, `web/src/i18n/locales/{fa,en}.json`, `web/src/styles/pages.css`, `web/e2e/interview.spec.ts`.

**Interfaces (TS):** `type Answers = { use; detail; budgetTomans; tier; cpuBrand; gpuBrand; priorities: string[]; note }`; `api.interviewSuggest(answers, locale, signal)`; `interviewChat` and `Turn` removed; `errorCodes` add `'ai_slow'`. Steps: `use → detail (gaming/work) → budget → tier → brands (not office; GPU row only with graphics) → priorities+note → Build`. Step chips `data-testid="step-option"` (`aria-pressed` for the chosen one), `step-back`, `step-next`, `step-build`, `step-budget-input`, `step-note`, progress `step-progress` ("2 / 5"). Changing use clears `detail` and `gpuBrand`. Work→AI pre-selects Nvidia with a reason line. Result screen, alternatives, prefs line and tips unchanged; prefs line reads from `Answers`. i18n keys under `interview.steps.*` for every label (fa + en), `interview.aiSlow` + `errors.ai_slow` ("The AI is slow right now. Try again in a minute.").
- [ ] **Step 1: Failing e2e** (keep exactly two real `/suggest` calls in the file):
  - "steps walk to a priced build": Gaming → 1440p → 100 million → Premium → AMD + Nvidia → power cuts → Build; result has all 8 parts, prefs shows premium/AMD/Nvidia, tips show `tip.ups`; then the existing swap + "use this build" assertions.
  - "an over-budget build reports the shortfall": Office → custom 10 → Balanced → Build (no brands step shown) → `interview-short` visible.
  - "back keeps answers and changing use clears detail": walk to budget, Back twice, choose Office → no detail step, brands skipped.
  - "custom budget validates": "0" and "abc" keep Build disabled.
  - `ai_slow` and `brand_unavailable` via `page.route` 503/422 → messages.
  - Keep "hidden when AI is off", "invalid_origin" (now on `/suggest`), landing/builder entry tests.
- [ ] **Step 2:** Run in Docker: `docker compose -f compose.test.yaml build migrate && docker compose -f compose.test.yaml run --rm e2e sh -c "npm ci --no-audit --no-fund >/dev/null && npx playwright test e2e/interview.spec.ts --reporter=line"` → FAIL.
- [ ] **Step 3:** Implement; `npm run build --prefix web` → OK.
- [ ] **Step 4:** Same e2e command → all PASS.
- [ ] **Step 5:** Commit "Replace the interview chat with guided steps".

### Task 8: Final verification

- [ ] `graphify update .`; `go vet ./...`; `go test -race ./internal/...` → PASS.
- [ ] Full Playwright in `compose.test.yaml` → all PASS.
- [ ] Restart the dev API (`docker restart shop-assist-api-1`) only if the owner agrees, then one real build from the steps to measure time.
