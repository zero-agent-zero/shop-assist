# Interview Preferences Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The "Help me choose" interview asks with tappable answers and collects tier, CPU/GPU brand and priorities; Go enforces brand, nudges budget shares, and returns fixed tips.

**Architecture:** `Needs` gains four validated fields (normalized in `Normalize`). The chat reply gains `options`. A new `internal/interview/prefs.go` holds the deterministic preference logic (share nudges, brand keywords, tips); `candidates.go` filters by brand, `pick.go` passes tier/priorities to the model, `suggest.go` applies nudges and tips. The React interview renders option chips and tips.

**Tech Stack:** Go 1.x (`internal/interview`, `internal/httpapp`, `cmd/fake-digikala`), React + TypeScript (`web/src`), Playwright (`web/e2e`).

**Spec:** `docs/superpowers/specs/2026-12-10-interview-preferences-design.md`

## Global Constraints

- Tier values: `economy` | `balanced` | `premium`; default `balanced`.
- CPU brand: `intel` | `amd` | `""`. GPU brand: `nvidia` | `amd` | `intel` | `""`; cleared when `needsGraphics` is false.
- Priorities: subset of `quiet`, `upgrade`, `power_cuts`, `small`, `rgb`, `wifi`; unknown and duplicate values dropped.
- Options per question: 0–4, each 1–40 runes after trimming; invalid ones dropped, never an error.
- `maxQuestions` 4, `maxTurns` 9, `maxVisitorTurns` 5; frontend `maxAsks` 4.
- Compatibility stays in Go rules; the LLM never overrides a brand.
- Every new user-facing string exists in both `web/src/i18n/locales/fa.json` and `en.json`.
- Final verification is Playwright (`make docker-test` or `npm run test:e2e --prefix web`), per CLAUDE.md. Go unit tests added here stay.
- After code changes run `graphify update .`.
- Never log or expose `OPENAI_API_KEY`.
- The working tree already holds unrelated uncommitted changes (Makefile, compose, llm client, config, and small edits in `internal/httpapp/interview.go` and `Interview.tsx`). Commit only each task's own hunks (`git add -p`), and leave the rest uncommitted.

## Review Focus

- A brand the model writes in mixed case or Persian ("AMD", "اینتل") → normalized or dropped, never a 400. (Task 1 test.)
- Visitor types instead of tapping after options were shown → free text still sent, old chips gone. (Task 6 e2e.)
- Brand chosen but Digikala has no in-stock part of that brand → 422 `brand_unavailable` with a readable message, not "unavailable". (Task 4 test + Task 6 i18n.)
- A forged `/suggest` body with `priorities: ["x","quiet","quiet"]` or `tier: "ultra"` → normalized, not rejected. (Task 1 test.)
- Nudges applied twice (chat Normalize, then suggest) → shares identical to applying once. (Task 3 test.)

---

### Task 1: Preference fields on `Needs`

**Files:**
- Modify: `internal/interview/needs.go`
- Test: `internal/interview/chat_test.go`

**Interfaces:**
- Produces (Go):
  ```go
  const (TierEconomy = "economy"; TierBalanced = "balanced"; TierPremium = "premium")
  // Needs new fields:
  Tier       string   `json:"tier"`
  CPUBrand   string   `json:"cpuBrand"`
  GPUBrand   string   `json:"gpuBrand"`
  Priorities []string `json:"priorities"`
  ```
  Priority constants: `PriorityQuiet="quiet"`, `PriorityUpgrade="upgrade"`, `PriorityPowerCuts="power_cuts"`, `PrioritySmall="small"`, `PriorityRGB="rgb"`, `PriorityWifi="wifi"`. `Priorities` after `Normalize` is non-nil, in the canonical order listed.

- [ ] **Step 1: Write the failing test** `TestNormalizePreferences` (table):
  - `{Tier:"", ...}` → `Tier=="balanced"`.
  - `{Tier:" Premium "}` → `"premium"`; `{Tier:"ultra"}` → `"balanced"`.
  - `{CPUBrand:"AMD"}` → `"amd"`; `{CPUBrand:"اینتل"}` → `"intel"`; `{CPUBrand:"via"}` → `""`.
  - `{GPUBrand:"Nvidia", NeedsGraphics:false}` → `""`; with `NeedsGraphics:true` → `"nvidia"`.
  - `{Priorities:["x","quiet","QUIET","power_cuts"]}` → `["quiet","power_cuts"]`; nil → `[]string{}`.
  - Also extend `TestNormalizeIdempotentAndDefaults` so `Normalize(Normalize(n)) == Normalize(n)` with all four fields set.
- [ ] **Step 2: Run** `go test ./internal/interview -run 'TestNormalize' -v` — expect FAIL (unknown fields).
- [ ] **Step 3: Implement** the fields and constants, and in `Normalize` call `normBrand(s string, allowed map[string][]string) string` (lower-case + trim, then map aliases: intel ← `intel`, `اینتل`; amd ← `amd`, `ای ام دی`, `ای‌ام‌دی`; nvidia ← `nvidia`, `انویدیا`) and `normPriorities([]string) []string`.
- [ ] **Step 4: Run** `go test ./internal/interview -run 'TestNormalize' -v` — expect PASS.
- [ ] **Step 5: Commit** `git commit -m "Add tier, brand and priority preferences to interview needs"`

### Task 2: Chat options and four questions

**Files:**
- Modify: `internal/interview/chat.go`
- Test: `internal/interview/chat_test.go`

**Interfaces:**
- Consumes: Task 1 fields.
- Produces: `ChatReply{Ask string; Options []string \`json:"options,omitempty"\`; Needs *Needs}`. Constants `maxQuestions=4`, `maxTurns=9`, `maxVisitorTurns=5`, `maxOptions=4`, `maxOptionRunes=40`.

- [ ] **Step 1: Write failing tests**
  - `TestValidateTranscript`: "five visitors" becomes `ok: true`; add "six visitors" (11 turns) `ok: false`.
  - `TestFinal`: three asks → not final; four asks → final.
  - `TestParseChatOptions`: `{"ask":"Tier?","options":["Economy"," Balanced ","", "x…(41 runes)","Balanced","Premium","Extra"]}` → `Options == ["Economy","Balanced","Premium","Extra"]` (trimmed, empty/long/duplicate dropped, capped at 4). `{"ask":"q","options":"bad"}` → `Options` nil, no error. Bare-text ask → `Options` nil.
  - `TestChatPromptMentionsPreferences`: system prompt contains `"options"`, `"tier"`, `"cpuBrand"`, `"gpuBrand"`, `"priorities"`, `"power_cuts"`.
- [ ] **Step 2: Run** `go test ./internal/interview -run 'TestValidateTranscript|TestFinal|TestParseChat|TestChatPrompt' -v` — expect FAIL.
- [ ] **Step 3: Implement.** Raise the constants. Add `parseOptions(raw json.RawMessage) []string`; `askReply(ask string, options []string)`. Rewrite `chatPrompt` (keep first line `Step: chat`):
  - One short question per turn, each with 2–4 short answer options in `"options"`; skip what the visitor already said; never name prices.
  - Topics in order of need: use, budget, tier (economy / balanced / premium), brand preference only for gaming or work builds and always with a "no preference" option, priorities (quiet, upgrade later, power cuts, small case, RGB, Wi-Fi).
  - Final JSON example adds `"tier": "balanced", "cpuBrand": "", "gpuBrand": "nvidia", "priorities": ["power_cuts"]` and lists the allowed values from Global Constraints.
  - Question shape: `{"ask": "your question", "options": ["...", "..."]}`.
- [ ] **Step 4: Run** the same command — expect PASS; then `go test ./internal/interview ./internal/httpapp` — expect PASS.
- [ ] **Step 5: Commit** `git commit -m "Let interview questions carry tappable answers and ask up to four"`

### Task 3: Share nudges, pick guidance and tips

**Files:**
- Create: `internal/interview/prefs.go`
- Modify: `internal/interview/suggest.go` (`Suggest`, `Result`, `result`), `internal/interview/pick.go` (`pickSystem`, `pickPayload`)
- Test: `internal/interview/prefs_test.go`, `internal/interview/suggest_test.go`

**Interfaces:**
- Consumes: Task 1 fields and constants.
- Produces:
  - `func nudgeShares(n Needs) Needs` — multiplies shares, then renormalizes to sum 1. Multipliers (compound when several apply): premium power ×1.25, motherboard ×1.15; economy case ×0.8, cooler ×0.8; upgrade power ×1.2, motherboard ×1.15; power_cuts power ×1.2; quiet cooler ×1.3, case ×1.1. Called once in `Suggest` right after `needs.Normalize()`.
  - `func tips(n Needs, total int64) []string` — returns ids in this order: `"ups"` if power_cuts; `"upgrade_psu"` if upgrade; `"left_over"` if tier economy and `total < budget*9/10`. Never nil.
  - `Result.Tips []string \`json:"tips"\``.
  - `pickPayload` adds `"tier"` and `"priorities"`; `pickSystem` appends one line for the tier (economy: best price/performance, no premium extras; premium: trusted brands, quality power supply and motherboard) and one per priority (quiet: larger coolers and quiet cases; upgrade: power supply with headroom for a stronger graphics card; power_cuts: a reputable power supply with protections; small: compact case and matching board size; rgb: RGB parts when the price is close; wifi: a motherboard with Wi-Fi).

- [ ] **Step 1: Write failing tests** in `prefs_test.go`:
  - `TestNudgeSharesPremium`: default shares + premium → power share > default power share, sum within 1e-9 of 1.
  - `TestNudgeSharesBalancedNoop`: balanced, no priorities → shares unchanged (within 1e-9).
  - `TestNudgeSurvivesNormalize`: for `m := nudgeShares(Normalize(n))`, `Normalize(m)` has the same shares as `m` (within 1e-9), so the handler's and `Suggest`'s second `Normalize` neither undoes nor repeats the nudge.
  - `TestTips`: power_cuts+upgrade → `["ups","upgrade_psu"]`; economy, budget 60M, total 50M → `["left_over"]`; economy, total 58M → `[]`.
  - In `suggest_test.go`, `TestSuggestPassesPreferences`: needs with tier premium + priorities [quiet] → pick payload JSON contains `"tier":"premium"` and `"quiet"`, system prompt contains the premium line; `res.Tips` non-nil.
- [ ] **Step 2: Run** `go test ./internal/interview -run 'TestNudge|TestTips|TestSuggestPassesPreferences' -v` — expect FAIL.
- [ ] **Step 3: Implement** as in Interfaces.
- [ ] **Step 4: Run** `go test ./internal/interview -v` — expect PASS (existing tests unchanged: balanced, no priorities is a no-op).
- [ ] **Step 5: Commit** `git commit -m "Steer interview budget shares and picks by tier and priorities"`

### Task 4: Enforce CPU and GPU brand

**Files:**
- Modify: `internal/interview/prefs.go`, `internal/interview/candidates.go`, `internal/interview/suggest.go` (error var), `internal/httpapp/interview.go` (`suggestBuild`)
- Test: `internal/interview/prefs_test.go`, `internal/interview/suggest_test.go`, existing httpapp interview test file (find with `graphify tests suggestBuild`)

**Interfaces:**
- Consumes: Task 1 brand fields.
- Produces:
  - `var ErrBrandUnavailable = errors.New("brand unavailable")` in `suggest.go`.
  - `func brandFor(n Needs, c builder.Category) string` — CPUBrand for cpu, GPUBrand for graphics, else "".
  - `func matchesBrand(brand, text string) bool` — case-insensitive contains of any keyword: intel CPU: `intel`, `core i`, `core ultra`, `اینتل`; amd CPU: `amd`, `ryzen`, `ای ام دی`, `رایزن`; nvidia: `nvidia`, `geforce`, `rtx`, `gtx`, `انویدیا`; amd GPU: `radeon`, `rx `, `amd`, `رادئون`; intel GPU: `arc`, `intel`, `اینتل`. Keyword sets are per category (CPU vs GPU), so signature is `matchesBrand(c builder.Category, brand, text string) bool`.
  - `func brandQuery(query, brand string) string` — appends `" " + persianBrand` (`اینتل`, `ای ام دی`, `انویدیا`) when the query does not already match the brand; result still ≤ 80 runes (skip appending if it would exceed).
  - In `candidates`: for a category with a brand, search with `brandQuery(need.Query, brand)`, and drop any candidate (catalog: `Manufacturer+" "+Model`; Digikala: `Title`) where `!matchesBrand`. Empty list → `fmt.Errorf("%w: %s", ErrBrandUnavailable, category)`.
  - `suggestBuild`: `errors.Is(err, interview.ErrBrandUnavailable)` → `apiError(w, 422, "brand_unavailable")`.
- [ ] **Step 1: Write failing tests**
  - `TestMatchesBrand` table: (cpu, amd, "AMD Ryzen 7 7700 Processor") true; (cpu, intel, same) false; (graphics, nvidia, "کارت گرافیک ایسوس مدل Dual GeForce RTX 4060") true; (graphics, amd, same) false; (graphics, amd, "Sapphire Radeon RX 7600") true.
  - `TestBrandQuery`: ("پردازنده", "intel") → "پردازنده اینتل"; ("کارت گرافیک RTX 4060", "nvidia") unchanged.
  - `TestSuggestFiltersByBrand` (suggest_test): baseParts with an Intel and an AMD CPU; CPUBrand amd → pick payload has no Intel CPU id.
  - `TestSuggestBrandUnavailable`: CPUBrand intel with only AMD CPUs and an empty search → `errors.Is(err, ErrBrandUnavailable)`.
  - httpapp: a fake Suggester returning `ErrBrandUnavailable` → status 422, body error `brand_unavailable`.
- [ ] **Step 2: Run** `go test ./internal/interview ./internal/httpapp -run 'Brand' -v` — expect FAIL.
- [ ] **Step 3: Implement** as in Interfaces.
- [ ] **Step 4: Run** `go test ./internal/interview ./internal/httpapp` — expect PASS.
- [ ] **Step 5: Commit** `git commit -m "Keep interview picks to the visitor's chosen CPU and GPU brand"`

### Task 5: Fake relay speaks the new contract

**Files:**
- Modify: `cmd/fake-digikala/main.go` (`chatReply`, header comment)

**Interfaces:**
- Produces (relied on by Task 6 e2e): the no-digits ask becomes `{"ask": "برای چه بازی‌هایی و با چه بودجه‌ای؟", "options": ["۸۰ میلیون تومان", "۱۵۰ میلیون تومان"]}`. The needs reply adds `"tier": "premium", "cpuBrand": "amd", "gpuBrand": "nvidia", "priorities": ["power_cuts"]` (fixtures are AMD CPUs and an Nvidia card, so brand filtering keeps them).
- [ ] **Step 1: Implement** the two changes and update the comment at the top of the file.
- [ ] **Step 2: Run** `go build ./cmd/fake-digikala && go vet ./cmd/fake-digikala` — expect no output.
- [ ] **Step 3: Commit** `git commit -m "Teach the fake relay interview options and preferences"`

### Task 6: Chips, tips and messages in the UI

**Files:**
- Modify: `web/src/lib/api.ts`, `web/src/pages/builder/Interview.tsx`, `web/src/i18n/locales/fa.json`, `web/src/i18n/locales/en.json`, interview CSS (where `.interview-message` is styled; find with `graphify query "interview-message css"`), `web/e2e/interview.spec.ts`

**Interfaces:**
- Consumes: `ChatReply.options`, `Needs` new fields, `Result.tips`, error `brand_unavailable`.
- Produces (TS):
  - `Needs` adds `tier?: 'economy'|'balanced'|'premium'; cpuBrand?: string; gpuBrand?: string; priorities?: string[]`.
  - `SuggestResult` adds `tips?: string[]`; `interviewChat` result type adds `options?: string[]`.
  - `errorCodes` adds `'brand_unavailable'`.
  - `Message` adds `options?: string[]`.
  - i18n keys (fa + en): `interview.useGaming` ("Gaming"), `interview.useWork` ("Work: editing, rendering, AI"), `interview.useOffice` ("Office & study"), `interview.useMixed` ("A bit of everything"), `interview.brandUnavailable` ("Digikala has no in-stock part from the brand you picked. Try another brand or no preference."), `interview.tips` ("Tips"), `interview.tip.ups` ("Power cuts and voltage swings: add a UPS or a voltage protector."), `interview.tip.upgrade_psu` ("The power supply leaves room for a stronger graphics card later."), `interview.tip.left_over` ("This build leaves part of your budget unspent."), `interview.tier` ("{{tier}} build"), `interview.tiers.economy/balanced/premium`. Add `errors.brand_unavailable` with the same text as `interview.brandUnavailable`.
  - `maxAsks = 4`. Opening message carries `options` = the four use labels (not sent to the server). Each AI ask carries `answer.options`. Only the last message's options render, as `<button data-testid="interview-option">` chips under the log, hidden while `busy`. Clicking a chip calls the same path as `send` with that text. `errorKeys.brand_unavailable = 'interview.brandUnavailable'`.
  - Result: under the title render `<p data-testid="interview-prefs">` with `t('interview.tier', { tier: t('interview.tiers.<tier>') })` plus the chosen brands (Latin names, `<bdi>`), using the `Needs` that produced the result (keep it in a ref next to `pending`). The priced-build e2e asserts it contains `t.interview.tiers.premium`.
  - Result: when `result.tips?.length`, render `<ul data-testid="interview-tips">` with `t('interview.tip.<id>')`; unknown ids skipped.

- [ ] **Step 1: Write failing e2e** in `web/e2e/interview.spec.ts` (no new `/suggest` calls; the file must stay at two suggestions):
  - In "interview shows on the start screen and asks a follow-up": assert 4 `interview-option` chips with `t.interview.useGaming` first; click it → visitor message equals `t.interview.useGaming`; assistant reply shows 2 chips, the first with text `۸۰ میلیون تومان`.
  - In "interview suggests a priced build…": reach the build by tapping the `۱۵۰ میلیون تومان` chip if the test's current budget path allows, otherwise keep typing; assert `interview-tips` contains `t.interview.tip.ups`.
  - New test with `page.route('**/api/interview/suggest', …fulfill 422 {error:'brand_unavailable'})` registered after `beforeEach`: send a message with digits → `interview-error` has `t.interview.brandUnavailable`.
  - New test: after the assistant asks with chips, typing a free-text answer sends it and the old chips are gone (mock `/api/interview/chat` with `page.route` to keep it deterministic).
- [ ] **Step 2: Run** `npm run test:e2e --prefix web -- interview.spec.ts` — expect FAIL on the new assertions.
- [ ] **Step 3: Implement** types, chips, tips, i18n and minimal chip CSS (wrap, gap, fits 390px width — `fitsViewport` must pass).
- [ ] **Step 4: Run** `npm run build --prefix web` then `npm run test:e2e --prefix web -- interview.spec.ts` — expect PASS.
- [ ] **Step 5: Commit** `git commit -m "Show tappable answers and tips in Help me choose"`

### Task 7: Final verification

- [ ] **Step 1:** `graphify update .` — expect a graph rebuilt message.
- [ ] **Step 2:** `go vet ./... && go test ./internal/interview ./internal/httpapp` — expect PASS.
- [ ] **Step 3:** `make docker-test` (or `npm run test:e2e --prefix web` against the running stack) — expect all Playwright tests PASS.
- [ ] **Step 4: Commit** the graph update if it changed: `git commit -m "Update knowledge graph"`.
