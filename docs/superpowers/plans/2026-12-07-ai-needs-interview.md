# AI Needs Interview Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A short AI chat on the builder's start screen that turns a visitor's use and budget into one compatible, Digikala-priced build, and grows the catalog with Digikala parts whose specs an outside source confirms.

**Architecture:** A new `internal/interview` package runs fixed steps: chat → validated shopping list (`Needs`) → candidates (catalog parts matched to Digikala, then Digikala search where the catalog is thin) → one AI pick → Go compatibility and budget check with one retry. Picked Digikala parts go to a background queue in `internal/specverify`, which lets the AI call tools (`internal/specsource`: allow-listed manufacturer pages, Wikipedia) and lets Go decide whether to insert the part into `catalog_parts` as `origin='learned'`. `internal/llm` gains tool calls; a small `internal/aiquota` shares `AI_DAILY_LIMIT` between spec reads, the interview and learning.

**Tech Stack:** Go 1.26 stdlib (`net/http`, `encoding/json`, `html`), PostgreSQL via pgx, React 19 + TypeScript, Playwright, Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-07-ai-needs-interview-design.md`

## Global Constraints

- No new Go module dependencies; stdlib only. Single Go image. No code from `digikala-mcp` / `iran-mcp`.
- `OPENAI_API_KEY` is server-side only: never in logs, errors, responses, the frontend, `.env.example`, fixtures or commits. Tests use the literal `test-only-key`. Never copy the main checkout's `.env`.
- Sent to the relay: the visitor's chat text, Digikala product data, catalog part names, and fetched manufacturer/Wikipedia page text. Never IPs or account data. Chat transcripts are never stored.
- Only fetch allow-listed manufacturer hosts and Wikipedia. Never fetch search-engine result pages.
- The interview is on only when Digikala is enabled **and** `OPENAI_API_KEY` is set; `/api/features` reports `"interview"`.
- New settings: `SPEC_SOURCES_PROXY_URL` (optional, same rules as `DIGIKALA_PROXY_URL`), `WIKIPEDIA_BASE_URL` (default `https://en.wikipedia.org`), `SPEC_SOURCE_HOSTS` (comma list replacing the manufacturer allowlist; only accepted with `APP_ENV=staging`; plain `http` pages and Wikipedia are allowed only in staging).
- Limits per IP (existing `limiter`): chat turns 20/hour, suggest 3/hour, plus the general 60/min. At most 12 AI calls per suggest. Every AI call, including spec reads and learning, is charged to the shared `AI_DAILY_LIMIT`; learning additionally to its own cap of `max(1, AI_DAILY_LIMIT/4)` per 24 h.
- Transcript: at most 4 visitor messages of at most 600 runes, at most 3 assistant questions.
- Every system prompt the interview or verifier sends starts with a line `Step: chat`, `Step: match`, `Step: pick` or `Step: verify`; the fake LLM routes on it (spec reads keep their `Category: <id>` line).
- Suggest time budget: 45 s context; the handler extends its write deadline to 50 s (the server's default is 20 s).
- A build **fails** on any `mismatch` check, on a total above the budget, or (interview only) on no graphics card with a CPU that isn't `integratedGraphics: true` from the catalog. `warning` and `insufficient` don't fail.
- Learning needs confirmed identity plus every field in `builder.CategoryFields(category)` (and `integratedGraphics` for CPUs) confirmed or corrected by a page fetched in that same conversation; storage needs identity only. Learned id: `dk-<productId>`.
- Every user-visible string in both `web/src/i18n/locales/en.json` and `fa.json`; `npm run check:i18n` must pass. Product titles in `<bdi>`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Testing (`CLAUDE.md`): Go unit tests from TDD steps are fine; PostgreSQL tests use the throwaway DB below. Final check is **Playwright only**: `docker compose -f compose.test.yaml up -d --build fake-digikala app`, then `docker compose -f compose.test.yaml run --rm e2e`, then `docker compose -f compose.test.yaml down -v`. Do not run `make docker-test` or the `go-test` service. Never touch other containers such as `shop-assist-db-1`. Playwright uses fakes, never the real relay or real sites.

**Test database** (started once by the controller; implementers only use it):
```bash
docker run -d --rm --name shop-assist-ai-test-db -e POSTGRES_DB=shop_assist -e POSTGRES_USER=shop_assist -e POSTGRES_PASSWORD=test-only -p 127.0.0.1:55432:5432 postgres:17-alpine
export TEST_DATABASE_URL='postgres://shop_assist:test-only@127.0.0.1:55432/shop_assist?sslmode=disable'
```

## Review Focus

1. **Messy or hostile AI replies** (prose around JSON, unknown candidate ids, a pick in a category that wasn't offered, negative or huge shares, budgets as strings): parse or fail cleanly, never 500, never a selection the browser didn't get a signed quote for. → Task 6 `TestParseChat`, Task 7 `TestPickRejectsUnknownIDs`.
2. **Forged requests** (a `needs` body with budget 0 or 10^15, 9 visitor messages, roles out of order, a `sourceUrl` the AI never fetched): rejected or normalized server-side. → Task 6 `TestValidateTranscript`, `TestNormalizeNeeds`; Task 5 `TestDecideRequiresFetchedSource`.
3. **Budget nobody can meet** (10 million tomans for a gaming PC): an honest "needs about X more" with the closest build, never a silent over-budget build and never an empty error. → Task 7 `TestOverBudgetReportsShortfall`; Task 12 e2e.
4. **Page fetch abuse via the AI** (`http://169.254.169.254`, `https://msi.com.evil.example`, redirects to another host, 50 MB pages): refused or truncated. → Task 4 `TestFetchPageRefuses`.
5. **Digikala or the relay down mid-suggest**: the visitor gets `unavailable` and can retry; nothing half-learned; the rest of the site works. → Task 7 `TestSuggestMapsFailures`; Task 9 `TestSuggestEndpointErrors`.

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/builder/parts.go`, `specfields.go` | `Specs.IntegratedGraphics` (cpu), validation, `KnownSpecs` keeps it |
| `internal/catalog/catalog.go`, `seed.json` | `Part.Origin`, `DigikalaProductID`, `LearnedAt`; CPU flags |
| `internal/llm/client.go` | Tool calls (`Converse`) |
| `internal/postgres/migrations/006_ai_needs_interview.sql`, `internal/postgres/catalog.go` (new) | Catalog columns, match/learn/remove |
| `internal/specsource/` (new) | Allow-listed page fetch, Wikipedia search/read, HTML → text |
| `internal/specverify/` (new) | Tool conversation, `Decide`, background queue |
| `internal/aiquota/` (new) | Shared daily AI budget |
| `internal/interview/chat.go`, `needs.go` (new) | Transcript rules, chat prompt/parse, `Needs` |
| `internal/interview/suggest.go`, `pick.go` (new) | Candidates, matching, pick, check, retry, alternatives |
| `internal/httpapp/interview.go` (new), `specs.go`, `features.go` | Endpoints, quota, features |
| `internal/config/config.go`, `cmd/shop-assist/main.go`, `compose.yaml`, `.env.example` | Settings, wiring, `catalog` CLI |
| `web/src/lib/api.ts`, `draft.ts`, locales | Types, calls, `fromSuggestion`, copy |
| `web/src/pages/builder/StartScreen.tsx`, `Interview.tsx` (new), `pages/Builder.tsx`, `styles/pages.css` | UI |
| `cmd/fake-digikala/main.go`, `internal/digikala/testdata/`, `web/e2e/interview.spec.ts` (new), `docs/deployment.md`, `README.md` | Fakes, e2e, docs |

---

### Task 1: Built-in graphics flag and catalog part fields

**Files:**
- Modify: `internal/builder/parts.go`, `internal/builder/specfields.go`, `internal/catalog/catalog.go`, `internal/catalog/seed.json`, `web/src/lib/api.ts` (`Specs`, `Part`)
- Test: `internal/builder/builder_test.go`, `internal/catalog/catalog_test.go`

**Interfaces:**
- Produces: `builder.Specs.IntegratedGraphics *bool` (`json:"integratedGraphics,omitempty"`, cpu only); `catalog.Part.Origin string` (`json:"origin,omitempty"`, `"seed"` or `"learned"`), `catalog.Part.DigikalaProductID int64` (`json:"digikalaProductId,omitempty"`), `catalog.Part.LearnedAt *time.Time` (`json:"learnedAt,omitempty"`); `catalog.OriginSeed = "seed"`, `catalog.OriginLearned = "learned"`.

- [ ] **Step 1: Write the failing tests**
  - `TestIntegratedGraphicsOnlyForCPU`: `ValidateSpecs(builder.CPU, Specs{IntegratedGraphics: ptr(true)})` is nil; same on `builder.Graphics` returns an error containing `unexpected integratedGraphics`.
  - `TestKnownSpecsKeepsIntegratedGraphics`: `KnownSpecs(builder.CPU, Specs{Socket: "AM5", IntegratedGraphics: ptr(false)}).IntegratedGraphics` is non-nil false; for `builder.Motherboard` it is nil.
  - `TestIntegratedGraphicsIsNotAnAIField`: `slices.Contains(CategoryFields(builder.CPU), "integratedGraphics")` is false.
  - `TestSeedCPUsHaveGraphicsFlag` (catalog): every seed CPU has a non-nil flag; `amd-ryzen-5-7600` true, `amd-ryzen-7-7800x3d` true, `amd-ryzen-5-5600` false, `intel-core-i5-14400f` false; every loaded part has `Origin == "seed"`.
- [ ] **Step 2: Run** `go test ./internal/builder ./internal/catalog` — expect FAIL (unknown field).
- [ ] **Step 3: Implement.** Add the field; add `allowed("integratedGraphics", specs.IntegratedGraphics != nil, CPU)` to `validateSpecFields`; `KnownSpecs` copies it for cpu only; `NormalizeSpecs` leaves it. Add the four flags to `seed.json`. `catalog.Load` sets `Origin = OriginSeed`. Add `integratedGraphics?: boolean` to the TS `Specs` and `origin?: 'seed' | 'learned'` to TS `Part`.
- [ ] **Step 4: Run** `go test ./internal/builder ./internal/catalog ./internal/mcp` and `npm run build --prefix web` — expect PASS.
- [ ] **Step 5: Commit** "Record built-in graphics for CPUs and where catalog parts come from".

---

### Task 2: Tool calls in the LLM client

**Files:**
- Modify: `internal/llm/client.go`
- Test: `internal/llm/client_test.go`

**Interfaces:**
- Produces:
  ```go
  type Message struct {
      Role       string     // "system" | "user" | "assistant" | "tool"
      Content    string
      ToolCalls  []ToolCall // assistant messages only
      ToolCallID string     // tool messages only
  }
  type ToolCall struct{ ID, Name, Arguments string } // Arguments is the raw JSON string
  type Tool struct {
      Name, Description string
      Parameters        json.RawMessage // JSON Schema object
  }
  type Reply struct {
      Content   string
      ToolCalls []ToolCall
  }
  func (c *Client) Converse(ctx context.Context, messages []Message, tools []Tool) (Reply, error)
  ```
  `Chat` keeps its signature and behaviour (it calls `Converse` with no tools and requires non-empty content).
- Wire format (OpenAI chat completions): request `tools: [{"type":"function","function":{name,description,parameters}}]` only when `len(tools) > 0`; assistant messages carry `tool_calls: [{"id","type":"function","function":{"name","arguments"}}]` and `"content": null` when empty; tool messages carry `tool_call_id`. Reply: `choices[0].message.content` (may be null) and `.tool_calls`.

- [ ] **Step 1: Write the failing tests** (with `httptest.Server`)
  - `TestConverseSendsToolsAndParsesToolCalls`: server asserts the request has one tool named `fetch_spec_page` with type `function`, replies with `tool_calls: [{id:"call_1", function:{name:"fetch_spec_page", arguments:"{\"url\":\"https://msi.com/x\"}"}}]` and `content: null`; `Reply.ToolCalls[0]` equals `{ID:"call_1", Name:"fetch_spec_page", Arguments:"{\"url\":\"https://msi.com/x\"}"}`, `Content == ""`, no error.
  - `TestConverseSendsToolResults`: messages `[user, assistant{ToolCalls:[call_1]}, tool{ToolCallID:"call_1", Content:"page"}]` serialize with `"content":null` on the assistant and `"tool_call_id":"call_1"` on the tool message.
  - `TestConverseEmptyReplyIsUnavailable`: no content and no tool calls → `errors.Is(err, ErrUnavailable)`.
  - `TestChatOmitsTools`: `Chat` sends no `tools` key.
  - `TestLiveTools` (skipped unless `OPENAI_LIVE=1`, reads `OPENAI_BASE_URL`/`OPENAI_API_KEY`/`OPENAI_MODEL` from env, never prints them): asks the model to call a `ping` tool with `{"word":"hello"}`, expects one tool call named `ping`.
- [ ] **Step 2: Run** `go test ./internal/llm` — expect FAIL.
- [ ] **Step 3: Implement** with private wire structs; keep the existing error hygiene (no body, no key, status code only).
- [ ] **Step 4: Run** `go test ./internal/llm ./internal/specread` — expect PASS.
- [ ] **Step 5: Commit** "Let the LLM client offer tools and read tool calls".

---

### Task 3: Catalog storage for matches and learned parts

**Files:**
- Create: `internal/postgres/migrations/006_ai_needs_interview.sql`, `internal/postgres/catalog.go`
- Modify: `internal/postgres/builds.go` (`Catalog` moves to `catalog.go` and reads the new columns)
- Test: `internal/postgres/catalog_test.go` (uses `TEST_DATABASE_URL`, skips when unset, like `store_test.go`)

**Interfaces:**
- Migration:
  ```sql
  ALTER TABLE catalog_parts
      ADD COLUMN origin text NOT NULL DEFAULT 'seed' CHECK (origin IN ('seed','learned')),
      ADD COLUMN digikala_product_id bigint UNIQUE,
      ADD COLUMN learned_at timestamptz;
  ```
- Produces (on `*postgres.Store`):
  ```go
  func (s *Store) Catalog(ctx context.Context) ([]catalog.Part, error) // now fills Origin, DigikalaProductID, LearnedAt
  func (s *Store) MatchCatalogPart(ctx context.Context, partID string, productID int64) (bool, error) // false: part already matched or product taken
  func (s *Store) ClearCatalogMatch(ctx context.Context, partID string) (bool, error)
  func (s *Store) LearnPart(ctx context.Context, part catalog.Part, at time.Time) (bool, error) // false: id or product already present
  func (s *Store) LearnedParts(ctx context.Context) ([]catalog.Part, error)
  func (s *Store) RemoveLearnedPart(ctx context.Context, id string) error
  var ErrNotLearned = errors.New("not a learned catalog part")
  var ErrPartInUse  = errors.New("catalog part is used by saved builds")
  ```
  `LearnPart` requires `part.ID == fmt.Sprintf("dk-%d", part.DigikalaProductID)`, `part.Origin == catalog.OriginLearned`, an HTTPS `SourceURL`, and `builder.ValidateSpecs` passing; it inserts with `ON CONFLICT DO NOTHING`.

- [ ] **Step 1: Write the failing tests**
  - `TestMatchCatalogPart`: matching seed part A to 501 returns true; matching A again to 502 returns false and A keeps 501; matching seed part B to 501 returns false; `ClearCatalogMatch(A)` returns true and a fresh `Catalog` shows A with `DigikalaProductID == 0`.
  - `TestLearnPartAndList`: learning `dk-777` (cpu, AM5, `IntegratedGraphics` true, source `https://www.amd.com/x`) returns true; learning it again returns false; `Catalog` contains it with `Origin == "learned"` and non-nil `LearnedAt`; `LearnedParts` returns only it; re-running `Seed` keeps it.
  - `TestLearnPartRejectsInvalid`: wrong id format, `http://` source, or `Specs{Wattage: 500}` on a cpu → error, nothing inserted.
  - `TestRemoveLearnedPart`: removing a seed id → `ErrNotLearned`; removing a learned part used by a saved build → `ErrPartInUse`; an unused learned part → nil and gone.
- [ ] **Step 2: Run** `go test ./internal/postgres -run 'Catalog|Learn'` with `TEST_DATABASE_URL` — expect FAIL.
- [ ] **Step 3: Implement.** Map the `ON DELETE RESTRICT` violation (SQLSTATE `23503`) to `ErrPartInUse`; the unique violation on `digikala_product_id` in `MatchCatalogPart` to `false, nil`.
- [ ] **Step 4: Run** `go test ./internal/postgres` — expect PASS.
- [ ] **Step 5: Commit** "Store Digikala matches and learned parts in the catalog".

---

### Task 4: Manufacturer pages and Wikipedia as spec sources

**Files:**
- Create: `internal/specsource/source.go`, `internal/specsource/text.go`
- Test: `internal/specsource/source_test.go`

**Interfaces:**
- Produces:
  ```go
  type Options struct {
      Hosts            []string      // nil → DefaultHosts
      WikipediaBaseURL string        // e.g. https://en.wikipedia.org
      ProxyURL         string
      AllowHTTP        bool          // staging/tests only
      UserAgent        string        // "shop-assist/1.0 (+<PUBLIC_ORIGIN>)"
      Timeout          time.Duration // default 8s per request
  }
  type Page struct{ URL, Title, Text string }
  var DefaultHosts = []string{"amd.com", "intel.com", "nvidia.com", "asus.com", "msi.com", "gigabyte.com", "asrock.com",
      "corsair.com", "kingston.com", "gskill.com", "crucial.com", "westerndigital.com", "samsung.com", "seasonic.com",
      "coolermaster.com", "nzxt.com", "fractal-design.com", "deepcool.com", "noctua.at", "bequiet.com", "lian-li.com",
      "thermaltake.com", "seagate.com", "adata.com", "sapphiretech.com", "zotac.com", "xfx.com", "pny.com"}
  var ErrNotAllowed = errors.New("source not allowed")
  var ErrUnavailable = errors.New("source unavailable")
  func New(o Options) (*Sources, error)
  func (s *Sources) FetchPage(ctx context.Context, rawURL string) (Page, error)
  func (s *Sources) SearchWikipedia(ctx context.Context, query string) ([]string, error) // ≤5 titles
  func (s *Sources) ReadWikipedia(ctx context.Context, title string) (Page, error)
  ```
- Rules: a host is allowed if it equals an allowed host or ends with `"." + host`. Scheme `https` (or `http` when `AllowHTTP`). No user info, no explicit port unless `AllowHTTP`. Redirects: at most 3, each target re-checked. Body capped at 2 MiB; `Text` capped at 20 000 runes. HTML → text: drop `<script>`, `<style>`, `<noscript>`, turn tags into spaces, `html.UnescapeString`, collapse whitespace; `Title` from `<title>`. Wikipedia: `GET {base}/w/api.php?action=query&list=search&srsearch=<q>&srlimit=5&format=json` and `action=parse&page=<title>&prop=text&format=json&formatversion=2`; the page URL is `{base}/wiki/<title with _>`.

- [ ] **Step 1: Write the failing tests** (`httptest.Server` plus `AllowHTTP` and `Hosts: []string{"127.0.0.1"}` where needed)
  - `TestFetchPageRefuses`: each of `http://169.254.169.254/`, `https://msi.com.evil.example/x`, `ftp://msi.com/x`, `https://user@msi.com/x` → `ErrNotAllowed` with no request made (use `Hosts: DefaultHosts`, `AllowHTTP: false`); a test-server page redirecting to a host not on the list → `ErrNotAllowed`.
  - `TestFetchPageText`: a page with `<title>B650 TOMAHAWK</title><script>x()</script><p>Socket&nbsp;AM5</p>` gives `Title == "B650 TOMAHAWK"` and `Text` containing `Socket AM5` and not `x()`.
  - `TestFetchPageTruncates`: a 3 MiB page yields no error and `utf8.RuneCountInString(Text) <= 20000`.
  - `TestWikipediaSearchAndRead`: a fake MediaWiki returns two titles and a parse with an infobox table; `ReadWikipedia` returns `URL` ending `/wiki/Ryzen_5_7600` and text containing `AM5`.
  - `TestServerErrorIsUnavailable`: a 500 → `errors.Is(err, ErrUnavailable)`.
- [ ] **Step 2: Run** `go test ./internal/specsource` — expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** — expect PASS.
- [ ] **Step 5: Commit** "Fetch spec pages from manufacturers and Wikipedia".

---

### Task 5: Spec verification conversation and the learning queue

**Files:**
- Create: `internal/specverify/verify.go`, `internal/specverify/decide.go`, `internal/specverify/queue.go`
- Test: `internal/specverify/specverify_test.go`

**Interfaces:**
- Consumes: `llm.Message`, `llm.Tool`, `llm.Reply` (Task 2); `specsource.Page`, `ErrNotAllowed` (Task 4); `catalog.Part`, `OriginLearned` (Task 1).
- Produces:
  ```go
  type Conversant interface {
      Converse(ctx context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error)
  }
  type PageSource interface {
      FetchPage(ctx context.Context, url string) (specsource.Page, error)
      SearchWikipedia(ctx context.Context, query string) ([]string, error)
      ReadWikipedia(ctx context.Context, title string) (specsource.Page, error)
  }
  type Candidate struct {
      ProductID int64
      Category  builder.Category
      Title     string        // Digikala title
      Specs     builder.Specs // AI-read from Digikala
  }
  type Report struct { // the AI's final JSON
      Identity     string                 `json:"identity"` // "confirmed" | "different" | "not_found"
      Manufacturer string                 `json:"manufacturer"`
      Model        string                 `json:"model"`
      SourceURL    string                 `json:"sourceUrl"`
      Fields       map[string]FieldReport `json:"fields"`
  }
  type FieldReport struct {
      Status string          `json:"status"` // "confirmed" | "different" | "not_found"
      Value  json.RawMessage `json:"value,omitempty"`
  }
  func RequiredFields(category builder.Category) []string // CategoryFields + "integratedGraphics" for cpu
  func Decide(c Candidate, r Report, fetched map[string]bool) (catalog.Part, bool)
  type Verifier struct{ /* ... */ }
  func NewVerifier(chat Conversant, pages PageSource) *Verifier
  func (v *Verifier) Verify(ctx context.Context, c Candidate, allow func() bool) (catalog.Part, bool, error)
  type LearnStore interface {
      LearnPart(ctx context.Context, part catalog.Part, at time.Time) (bool, error)
  }
  type Queue struct{ /* ... */ }
  func NewQueue(v *Verifier, store LearnStore, allow func() bool, now func() time.Time) *Queue
  func (q *Queue) Learn(c Candidate) // never blocks; drops when full (capacity 32) or seen in the last 24 h
  func (q *Queue) Run(ctx context.Context) // one worker; returns when ctx ends
  ```
- Tools offered: `fetch_spec_page {url}` always; `search_wikipedia {query}` and `read_wikipedia {title}` only for `cpu` and `graphics`. Tool results are the page text prefixed with `URL: <url>` and `Title: <title>`, or a short error (`not allowed`, `unavailable`). At most 4 tool calls and 5 AI turns per candidate; each turn calls `allow()` first and stops (not learned) on false. Overall bound 60 s.
- `Decide`: requires `Identity == "confirmed"`; trimmed `Manufacturer`/`Model` of 1–80 runes; `SourceURL` in `fetched` (pages actually returned to the AI); for each required field, `confirmed` keeps the candidate's value (must be non-empty), `different` uses `Value` normalized by `builder.KnownSpecs` (must survive normalization), `not_found` → reject. Result: `ID "dk-<id>"`, `Origin OriginLearned`, `DigikalaProductID`, `SourceURL`, `Specs` (only required fields), validated with `builder.ValidateSpecs`.

- [ ] **Step 1: Write the failing tests**
  - `TestDecide` (table): confirmed motherboard (socket/memory/formFactor) → learned with candidate's specs; `different` socket `"LGA 1700"` → learned with `LGA1700`; one `not_found` → rejected; identity `different` → rejected; storage with identity confirmed and no fields → learned with empty specs; cpu missing `integratedGraphics` → rejected; cpu `integratedGraphics` `different` with value `false` → learned with flag false.
  - `TestDecideRequiresFetchedSource`: a report naming `https://www.msi.com/other` not in `fetched` → rejected.
  - `TestVerifyRunsTools`: a scripted fake `Conversant` first returns a `fetch_spec_page` call, then the final JSON; the fake `PageSource` records the URL; result learned, `SourceURL` equals the fetched URL; the second request contains a `tool` message with the page text.
  - `TestVerifyOffersWikipediaOnlyForCPUAndGraphics`: the tool names sent for `cooler` are just `fetch_spec_page`; for `graphics` all three.
  - `TestVerifyStopsAtToolLimit`: a fake that always asks for a tool → not learned after 4 fetches, no error.
  - `TestVerifyStopsWhenNotAllowed`: `allow` returns false on the first call → no AI call, not learned.
  - `TestQueueLearnsOnceAndDrops`: same candidate queued twice → one `LearnPart`; 40 quick `Learn` calls with a blocked worker don't block the caller.
- [ ] **Step 2: Run** `go test ./internal/specverify` — expect FAIL.
- [ ] **Step 3: Implement.** The system prompt states the task, the required fields with their meaning (reuse `specread`'s field guide wording), the JSON shape of `Report`, and "only use what the pages say". Parse the final reply with the first-JSON-object approach used in `specread`.
- [ ] **Step 4: Run** — expect PASS.
- [ ] **Step 5: Commit** "Verify Digikala parts against outside sources before learning them".

---

### Task 6: Interview chat and the shopping list

**Files:**
- Create: `internal/interview/chat.go`, `internal/interview/needs.go`
- Test: `internal/interview/chat_test.go`

**Interfaces:**
- Produces:
  ```go
  type Turn struct {
      Role string `json:"role"` // "visitor" | "assistant"
      Text string `json:"text"`
  }
  type PartNeed struct {
      Want  string  `json:"want"`  // ≤160 runes
      Query string  `json:"query"` // Digikala search text, 1–80 runes
      Share float64 `json:"share"` // of the budget, normalized so all shares sum to 1
  }
  type Needs struct {
      BudgetTomans  int64                         `json:"budgetTomans"`
      Summary       string                        `json:"summary"` // ≤200 runes
      NeedsGraphics bool                          `json:"needsGraphics"`
      Parts         map[builder.Category]PartNeed `json:"parts"`
  }
  type ChatReply struct {
      Ask   string `json:"ask,omitempty"`
      Needs *Needs `json:"needs,omitempty"`
  }
  var ErrInvalidTranscript = errors.New("invalid transcript")
  var ErrBudgetNeeded = errors.New("budget needed")
  func ValidateTranscript(turns []Turn) error
  func Final(turns []Turn, suggestNow bool) bool // suggestNow or 3 assistant turns
  func ChatPrompt(turns []Turn, locale string, final bool) []llm.Message // locale "fa" | "en"
  func ParseChat(reply string, final bool) (ChatReply, error)
  func (n Needs) Normalize() (Needs, error)
  ```
- Transcript rules: 1–7 turns, starts with `visitor`, alternates, ends with `visitor`; ≤4 visitor turns of 1–600 runes after trimming; assistant turns ≤300 runes.
- `Normalize`: budget must be `1_000_000..builder.MaxPriceTomans` tomans else `ErrBudgetNeeded` when 0, error otherwise; every category except `graphics` is present (missing ones get `defaultQueries[c]` and `defaultShares[c]`); `graphics` present iff `NeedsGraphics`; shares outside `(0,1]` replaced by the default then all scaled to sum 1. `defaultShares`: cpu .20, graphics .30, motherboard .12, memory .07, storage .07, power .08, case .06, cooler .04 (graphics' share is spread over the others when absent). `defaultQueries` are Persian product-type words (e.g. graphics `"کارت گرافیک"`, power `"پاور کامپیوتر"`).
- `ParseChat`: first JSON object in the reply; `final` true ignores `ask` and requires `needs`; `final` false accepts either; an `ask` of 1–300 runes; `needs` goes through `Normalize`.

- [ ] **Step 1: Write the failing tests**
  - `TestValidateTranscript` (table): ok single visitor turn; 5 visitor turns → error; starts with assistant → error; two visitor turns in a row → error; 601-rune message → error; empty text → error.
  - `TestFinal`: 2 assistant turns + `suggestNow=false` → false; 3 assistant turns → true; `suggestNow=true` → true.
  - `TestChatPromptCarriesLocaleAndFinal`: system message contains `Reply in Persian` for `fa`, and `Do not ask; return needs now` when final; visitor turns become `user` messages, assistant turns `assistant` messages.
  - `TestParseChat` (table): `Sure!\n{"ask":"Which games?"}` → Ask; ```` ```json {"needs":{...}} ``` ```` → Needs normalized; final with only an ask → error; no JSON → error; `"budgetTomans":"60000000"` (string) → error.
  - `TestNormalizeNeeds`: budget 0 → `ErrBudgetNeeded`; budget `10^15` → error; missing cooler gets the default query; shares `{cpu: 5, graphics: -1}` end up all in `(0,1]` and summing to 1 within 1e-9; `NeedsGraphics=false` drops a graphics entry.
- [ ] **Step 2: Run** `go test ./internal/interview -run 'Transcript|Final|Chat|Normalize'` — expect FAIL.
- [ ] **Step 3: Implement.** The prompt explains: ask at most one short question per turn about use, budget, resolution/apps, Wi-Fi, size; budget must be asked if missing; when ready, return `needs` (show the JSON shape with category ids `case, motherboard, cpu, cooler, memory, storage, graphics, power`); never name prices.
- [ ] **Step 4: Run** — expect PASS.
- [ ] **Step 5: Commit** "Turn a short chat into a validated shopping list".

---

### Task 7: Suggesting a build

**Files:**
- Create: `internal/interview/suggest.go`, `internal/interview/pick.go`
- Test: `internal/interview/suggest_test.go`

**Interfaces:**
- Consumes: `Needs` (Task 6); `catalog.Part` (Task 1); `pricing.PriceSource`, `pricing.SpecSource`, `pricing.Signer`, `pricing.Refresh`; `specread.Result`; `specverify.Candidate` (Task 5); `builder.ReviewSelections`.
- Produces:
  ```go
  type CatalogStore interface {
      Catalog(ctx context.Context) ([]catalog.Part, error)
      MatchCatalogPart(ctx context.Context, partID string, productID int64) (bool, error)
  }
  type SpecReader interface {
      Read(ctx context.Context, productID int64, category builder.Category,
          load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (specread.Result, error)
  }
  type Learner interface{ Learn(c specverify.Candidate) }
  type Options struct {
      Chat     specread.Chatter
      Catalog  CatalogStore
      Prices   pricing.PriceSource
      Tables   pricing.SpecSource
      Reader   SpecReader
      Signer   pricing.Signer
      Learner  Learner // may be nil
      Now      func() time.Time
  }
  type Alternative struct {
      Selection   builder.Selection `json:"selection"`
      DeltaTomans int64             `json:"deltaTomans"`
  }
  type Result struct {
      Selections   []builder.Selection                    `json:"selections"` // signed quotes, DigikalaToken set
      Why          map[builder.Category]string            `json:"why"`
      Alternatives map[builder.Category][]Alternative     `json:"alternatives"`
      Review       builder.Review                         `json:"review"`
      TotalTomans  int64                                  `json:"totalTomans"`
      BudgetTomans int64                                  `json:"budgetTomans"`
      ShortTomans  int64                                  `json:"shortTomans"` // >0 when over budget
      Passing      bool                                   `json:"passing"`
      Failures     []string                               `json:"failures,omitempty"` // rule ids, "budget", "display_output"
  }
  var ErrUnavailable = errors.New("suggestion unavailable") // Digikala or the AI failed
  var ErrRateLimited = errors.New("suggestion rate limited") // allow() said no
  const MaxAICalls = 12
  func NewSuggester(o Options) *Suggester
  func (s *Suggester) Suggest(ctx context.Context, needs Needs, locale string, allow func() bool) (Result, error)
  ```
- Steps inside `Suggest` (each AI call goes through an `allow` wrapper that also enforces `MaxAICalls`):
  1. **Match** catalog parts with `DigikalaProductID == 0` in the needed categories: Digikala `Search("<Manufacturer> <Model>")` each (top 5), then **one** AI call listing every unmatched part with its results, reply `{"matches":{"<partId>": <productId>|null}}`; ids not in that part's results are ignored; store with `MatchCatalogPart`.
  2. **Price** matched catalog parts with `Prices.Product`; keep in-stock parts with a price.
  3. **Search** Digikala with `PartNeed.Query` when fewer than 2 catalog candidates cost ≤ `2 × share × budget`; keep up to 5 in-stock priced results not already a catalog match.
  4. **Pick**: one AI call with needs + candidates (`id` `"c:<partId>"` or `"d:<productId>"`, title, price, known specs); reply `{"picks":{cat:id},"why":{cat:text},"alternatives":{cat:[id,id]}}`. Unknown ids or missing required categories fail the attempt.
  5. **Specs** for picked Digikala parts: `Reader.Read(id, cat, Tables.Specs, allow)`; `MatchesCategory == false` fails the attempt for that category.
  6. **Check**: selections (catalog → `CatalogID` + catalog specs; Digikala → `CustomName` = title ≤160 runes, specs, `AIFields`), quotes via `pricing.Refresh(nil, product, now)` and `Signer.Sign`, `PriceSource = builder.PriceDigikala`; run `ReviewSelections`; failures as in Global Constraints.
  7. **Retry** once with the failures and totals in a follow-up message. Final choice: a passing attempt without warnings, else passing, else the attempt with fewest failures then lowest total; `ShortTomans = total − budget` when over.
  8. **Alternatives**: from the chosen attempt's AI alternatives, keep those whose specs are known (catalog, or read in step 5, or a category with no fields), that keep the build free of mismatches when swapped in; at most 2 per category.
  9. **Learn**: for each Digikala selection in the result, `Learner.Learn(Candidate{...})`.

- [ ] **Step 1: Write the failing tests** (fakes for every interface; a scripted `Chatter` keyed by a marker line in the system prompt: `Step: match`, `Step: pick`)
  - `TestSuggestUsesCatalogFirst`: all categories have ≥2 priced catalog candidates under the share → no Digikala search call; result `Passing`, every selection has `CatalogID` and a verifiable `DigikalaToken`; total ≤ budget.
  - `TestSuggestSearchesWhenCatalogIsThin`: graphics has no catalog candidate → one search with the needs' query; the picked `"d:9001"` becomes a custom selection with `AIFields` from the reader; `Learner` got `Candidate{ProductID: 9001, Category: graphics}`.
  - `TestMatchStoresOnlyOfferedIDs`: the AI maps part A to a product not among A's results → `MatchCatalogPart` not called for A.
  - `TestPickRejectsUnknownIDs`: first pick names `"d:1"` (not a candidate) → retry; second pick valid → passing result; exactly 2 pick calls.
  - `TestRetryFixesMismatch`: first pick AM4 CPU with AM5 board → retry message contains `cpu_socket`; second passes.
  - `TestOverBudgetReportsShortfall`: cheapest possible build is 70M on a 60M budget → `Passing == false`, `ShortTomans == 10_000_000`, `Failures` contains `budget`.
  - `TestNoGraphicsNeedsIntegratedGraphics`: `NeedsGraphics=false` and pick of a CPU with flag false → failure `display_output`; with a flag-true catalog CPU → passing and no graphics selection.
  - `TestWarningsDoNotFail`: a PSU under headroom yields `Passing == true`.
  - `TestAICallCap`: a chat that always returns an invalid pick stops at 2 pick calls and never exceeds 12 `allow` calls in total.
  - `TestSuggestMapsFailures`: Digikala search error → `ErrUnavailable`; `allow` false → `ErrRateLimited`; chat error on pick → `ErrUnavailable`.
- [ ] **Step 2: Run** `go test ./internal/interview` — expect FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** — expect PASS.
- [ ] **Step 5: Commit** "Suggest a compatible Digikala-priced build from the shopping list".

---

### Task 8: Shared daily AI budget

**Files:**
- Create: `internal/aiquota/quota.go`
- Modify: `internal/httpapp/specs.go` (takes `*aiquota.Daily` instead of `dailyLimit int`), `internal/httpapp/specs_test.go`
- Test: `internal/aiquota/quota_test.go`

**Interfaces:**
- Produces:
  ```go
  type Daily struct{ /* mutex, limit, count, window start */ }
  func NewDaily(limit int, now func() time.Time) *Daily // 24 h fixed window
  func (d *Daily) Allow() bool
  func (d *Daily) Refund()
  func Both(first, second *Daily) func() bool // allows only if both allow; refunds first when second denies
  ```
  `RegisterSpecs(mux, source, reader, signer, origin string, daily *aiquota.Daily)`.

- [ ] **Step 1: Write the failing tests**: `TestDailyWindow` (limit 2: allow, allow, deny; after 24 h allow again); `TestRefund`; `TestBothRefundsFirst` (second at limit → false and first's count unchanged); existing spec-endpoint tests updated to build a `Daily` and still pass the daily-denial refund case.
- [ ] **Step 2: Run** `go test ./internal/aiquota ./internal/httpapp` — expect FAIL.
- [ ] **Step 3: Implement**, replacing the `daily *limiter` field in `specs`.
- [ ] **Step 4: Run** — expect PASS.
- [ ] **Step 5: Commit** "Share one daily AI budget across features".

---

### Task 9: Interview endpoints, settings, wiring and owner CLI

**Files:**
- Create: `internal/httpapp/interview.go`, `internal/httpapp/interview_test.go`
- Modify: `internal/httpapp/features.go`, `internal/config/config.go` (+ test), `cmd/shop-assist/main.go`, `compose.yaml`, `.env.example`

**Interfaces:**
- Consumes: `interview.*` (Tasks 6–7), `specverify.Queue` (Task 5), `specsource.New` (Task 4), `aiquota` (Task 8), store methods (Task 3).
- Produces:
  ```go
  type Suggester interface {
      Suggest(ctx context.Context, needs interview.Needs, locale string, allow func() bool) (interview.Result, error)
  }
  func RegisterInterview(mux *http.ServeMux, chat specread.Chatter, suggester Suggester, origin string, daily *aiquota.Daily)
  ```
  `Features` gains `Interview bool \`json:"interview"\``. `config.Config` gains `SpecSourcesProxyURL`, `WikipediaBaseURL`, `SpecSourceHosts []string`, and `InterviewEnabled() bool` (same as `AISpecsEnabled`).
- Endpoints (both behind `mutation` origin check; nil chat/suggester → 503 `ai_disabled`):
  - `POST /api/interview/chat` `{turns: Turn[], locale: "fa"|"en", suggestNow: bool}` → `200 {ask}` or `200 {needs}`; `400 invalid_request`; `422 budget_needed`; `429 rate_limited` (general 60/min or 20 turns/h per IP) or `429 ai_busy` (daily); `502 unavailable`. One AI call per request; chat timeout 15 s.
  - `POST /api/interview/suggest` `{needs: Needs, locale}` → `200 Result`; needs re-normalized server-side; limits 3/h per IP + daily; 45 s context; `http.NewResponseController(w).SetWriteDeadline(now+50s)`; `429 ai_busy` when `ErrRateLimited` came from the daily quota.
- Wiring in `main.go`: when `InterviewEnabled`, build `specsource.New` (hosts, Wikipedia base, proxy, `AllowHTTP` when staging overrides are set, UA with `PUBLIC_ORIGIN`), `specverify.NewVerifier`, `specverify.NewQueue(verifier, db, aiquota.Both(learnQuota, daily), time.Now)` started with `go queue.Run(ctx)` on the server's lifetime context; `interview.NewSuggester(...)`. One `daily := aiquota.NewDaily(cfg.AIDailyLimit, time.Now)` passed to specs, interview and learning; `learnQuota := aiquota.NewDaily(max(1, cfg.AIDailyLimit/4), time.Now)`.
- CLI: `shop-assist catalog learned` (tab-separated id, manufacturer, model, source, learned_at), `shop-assist catalog remove <id>`, `shop-assist catalog unmatch <id>`; they need `DATABASE_URL`; usage line becomes `usage: shop-assist [migrate|seed|mcp|catalog learned|catalog remove <id>|catalog unmatch <id>]`; `ErrNotLearned`/`ErrPartInUse` print plain messages and exit 1.
- Settings: `SPEC_SOURCE_HOSTS` with `APP_ENV=production` → config error `SPEC_SOURCE_HOSTS is only allowed in staging`; `WIKIPEDIA_BASE_URL` must be an HTTP(S) origin, `http` only in staging; `SPEC_SOURCES_PROXY_URL` validated like `DIGIKALA_PROXY_URL`. `compose.yaml` passes the three through; `.env.example` gets empty placeholders with one-line comments.

- [ ] **Step 1: Write the failing tests**
  - `TestChatEndpoint`: fake chat returns `{"ask":"Which games?"}` → 200 `{"ask":"Which games?"}`; a 5-visitor-turn body → 400; missing Origin → 403; with nil chat → 503 `ai_disabled`.
  - `TestChatBudgetNeeded`: final turn, AI returns needs with budget 0 → 422 `budget_needed`.
  - `TestChatRateLimits`: the 21st turn in an hour from one IP → 429 `rate_limited`; daily quota at 0 → 429 `ai_busy`.
  - `TestSuggestEndpointErrors`: suggester `ErrUnavailable` → 502 `unavailable`; budget `10^15` in body → 400; 4th suggest in an hour → 429.
  - `TestSuggestEndpointReturnsResult`: fake suggester result round-trips including `digikalaToken`.
  - `TestFeaturesReportInterview`.
  - Config: `TestSpecSourceHostsOnlyInStaging`, `TestWikipediaBaseURLRules`.
- [ ] **Step 2: Run** `go test ./internal/httpapp ./internal/config` — expect FAIL.
- [ ] **Step 3: Implement** the endpoints, config, wiring and CLI.
- [ ] **Step 4: Run** `go build ./... && go test ./internal/...` (with `TEST_DATABASE_URL`) — expect PASS.
- [ ] **Step 5: Commit** "Serve the interview and wire learning, settings and catalog commands".

---

### Task 10: Frontend data layer and copy

**Files:**
- Modify: `web/src/lib/api.ts`, `web/src/lib/draft.ts`, `web/src/i18n/locales/en.json`, `fa.json`

**Interfaces:**
- Produces (TS):
  ```ts
  export type Features = { digikala: boolean; aiSpecs: boolean; interview: boolean }
  export type Turn = { role: 'visitor' | 'assistant'; text: string }
  export type PartNeed = { want: string; query: string; share: number }
  export type Needs = { budgetTomans: number; summary: string; needsGraphics: boolean; parts: Partial<Record<Category, PartNeed>> }
  export type Alternative = { selection: Selection; deltaTomans: number }
  export type SuggestResult = {
    selections: Selection[]; why: Partial<Record<Category, string>>; alternatives: Partial<Record<Category, Alternative[]>>
    review: Review; totalTomans: number; budgetTomans: number; shortTomans: number; passing: boolean; failures?: string[]
  }
  api.interviewChat(turns: Turn[], locale: 'fa' | 'en', suggestNow: boolean, signal?: AbortSignal): Promise<{ ask?: string; needs?: Needs }>
  api.interviewSuggest(needs: Needs, locale: 'fa' | 'en', signal?: AbortSignal): Promise<SuggestResult>
  export function fromSuggestion(result: SuggestResult, current: Draft): Draft // keeps current.name, budget = result.budgetTomans
  export function withAlternative(result: SuggestResult, category: Category, alt: Alternative): SuggestResult // swaps selection, recomputes totalTomans from selections' quotes
  ```
  `fromSuggestion` reuses `fromSelections`. Errors surface as the existing `ApiError` with `code` (`budget_needed`, `ai_busy`, `rate_limited`, `unavailable`, `ai_disabled`).
- Copy keys under `interview.*`: `startTitle` ("Help me choose" / "کمکم کن انتخاب کنم"), `startBody`, `opening` (first assistant line: "What will you use the PC for, and what's your budget?"), `placeholder`, `send`, `suggestNow`, `progressNeeds`, `progressPrices`, `progressPick`, `progressCheck`, `resultTitle` (with `{{total}}` and `{{budget}}`), `why`, `alternatives`, `delta`, `short` ("This needs about {{amount}} more tomans"), `failed` (compatibility could not be fully met), `use` ("Use this build"), `restart`, and error texts `budgetNeeded`, `busy`, `rateLimited`, `unavailable`. Persian copy written natively, not word-for-word.

- [ ] **Step 1:** Add types, calls and helpers; a small `draft` unit check is optional (no frontend unit-test runner exists).
- [ ] **Step 2: Run** `npm run check:i18n --prefix web && npm run build --prefix web` — expect PASS.
- [ ] **Step 3: Commit** "Add interview types, calls and copy".

---

### Task 11: Interview UI

**Files:**
- Create: `web/src/pages/builder/Interview.tsx`
- Modify: `web/src/pages/builder/StartScreen.tsx`, `web/src/pages/Builder.tsx`, `web/src/styles/pages.css`

**Interfaces:**
- Consumes: Task 10 API.
- Produces: `StartScreen` gains `interview: boolean` and `onInterview: () => void`; when `interview` is true it shows a card (`data-testid="interview-start"`) between "Start empty" and the presets. `Interview` props: `{ catalog: Part[]; onUse: (result: SuggestResult) => void; onCancel: () => void }`. `Builder.tsx` keeps `features.interview`, shows `Interview` in place of `StartScreen` when chosen, and `onUse` does `setDraft(current => fromSuggestion(result, current))` plus `setStarted(true)` like `applyPreset`. If a result's `catalogId` is missing from the loaded catalog (a part learned since the page loaded), `onUse` reloads `api.catalog()` first.
- Test ids: `interview-message` (each bubble, with `data-role`), `interview-input`, `interview-send`, `interview-suggest-now` (enabled after the first visitor message), `interview-progress` (the 4-step list while suggesting; steps advance on a timer since the server answers once), `interview-result`, `interview-part-<category>` (name in `<bdi>`, price, stock, ✨ when `aiFields` present), `interview-why`, `interview-alternative` (button; swapping uses `withAlternative`), `interview-short`, `interview-use`, `interview-restart`, `interview-error`.
- Behaviour: the chat starts with the fixed `opening` line (not an AI call). Sending appends the visitor turn and calls `interviewChat`; an `ask` is appended as an assistant turn; `needs` triggers `interviewSuggest`. Inputs disabled while a request runs; a request aborted on unmount. `budget_needed` appends the `budgetNeeded` line as an assistant turn without counting it towards the 3. Layout fits 390 px; RTL-safe.

- [ ] **Step 1:** Build the components and styles.
- [ ] **Step 2: Run** `npm run build --prefix web` — expect PASS.
- [ ] **Step 3: Commit** "Add the Help me choose interview to the builder start".

---

### Task 12: Fakes, end-to-end tests and docs

**Files:**
- Modify: `cmd/fake-digikala/main.go`, `compose.test.yaml`, `docs/deployment.md`, `README.md`
- Create: `internal/digikala/testdata/search_*.json` (as needed), `cmd/fake-digikala/pages/` (fake manufacturer and Wikipedia pages), `web/e2e/interview.spec.ts`

**Interfaces:**
- Fake Digikala search: when the query contains a known word (e.g. `RTX`, `کارت گرافیک`), return the matching `search_<name>.json`; otherwise `search.json` as today (existing tests unchanged). Fixtures include an in-stock graphics card product with a spec table and a product page fixture for it.
- Fake LLM: keep the `Category: <id>` behaviour for spec reads. New branches keyed by marker lines in the system prompt:
  - `Step: chat`: if the last visitor text contains `۱۰ میلیون` or `10m`, return needs with that budget; if it contains no digits, return `{"ask":"…which games…"}`; otherwise return needs (gaming, graphics needed, the visitor's budget).
  - `Step: match`: map each catalog part to null (so pricing in e2e comes from searched products) or to fixture ids where provided.
  - `Step: pick`: pick the first candidate id per category and two alternatives where available.
  - `Step: verify`: first reply a `fetch_spec_page` tool call to `http://fake-digikala:8081/pages/rtx4060.html`, then a confirming report.
- Fake pages: `GET /pages/{name}` serves files from `cmd/fake-digikala/pages`; `GET /w/api.php` fakes Wikipedia search/parse.
- `compose.test.yaml` app env: `SPEC_SOURCE_HOSTS: fake-digikala`, `WIKIPEDIA_BASE_URL: http://fake-digikala:8081`.
- e2e (`web/e2e/interview.spec.ts`), in Persian and at 390 px for the layout check:
  - `interview shows on the start screen and asks a follow-up`: start card visible; send "یک کامپیوتر برای بازی" → an assistant question appears.
  - `interview suggests a priced build and opens it in the builder`: answer with a budget → progress then `interview-result`; every required category present with a price; `interview-use` → builder shows the parts with Digikala prices, the graphics part carries ✨.
  - `interview reports a budget it cannot meet`: a 10-million budget → `interview-short` visible with an amount; `interview-use` still works.
  - `alternatives swap a part`: click an `interview-alternative` → that part's name and the total change.
  - `learned part appears in the catalog`: after a suggestion, poll `GET /api/catalog` (≤20 s) until a part with `origin: "learned"` and id `dk-<graphics product id>` appears.
  - `interview is hidden when AI is off`: route `/api/features` to return `interview:false` → no start card.
- Docs: `docs/deployment.md` gains the three settings (Persian rows like project 2's), the `catalog` commands, the relay tool-call requirement, and live checks `OPENAI_LIVE=1 go test ./internal/llm -run TestLiveTools -v`. `README.md` one paragraph on "Help me choose" and learned parts.

- [ ] **Step 1:** Extend the fake and fixtures; run `go run ./cmd/fake-digikala` and `curl` one chat, one pick and one tool-call request to see the expected JSON.
- [ ] **Step 2:** Write `interview.spec.ts`.
- [ ] **Step 3: Run** the Playwright check:
  ```bash
  docker compose -f compose.test.yaml up -d --build fake-digikala app
  docker compose -f compose.test.yaml run --rm e2e
  docker compose -f compose.test.yaml down -v
  ```
  Expected: all tests pass, the existing 13 included.
- [ ] **Step 4: Commit** "Test the interview end to end against fakes and document it".
