# AI Spec Reading Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a user pick any Digikala product as a builder part ("Find on Digikala") and have the server read its specs into our normalized fields with an LLM, marked ✨ "Read by AI, please check" and editable.

**Architecture:** A new stdlib `internal/llm` client calls an OpenAI-compatible `chat/completions` relay (reusable by project 3). The Digikala client gains an optional `pricing.SpecSource` that returns the product's spec table from the same cached `/v2/product/{id}/` fetch. A new `internal/specread` package builds the prompt, parses the reply through our own normalization, caches results in PostgreSQL (`ai_spec_reads`), collapses identical concurrent reads and asks a rate-limit callback before each LLM call. `POST /api/specs/digikala` takes the picked product's signed quote token. Selections gain `aiFields`, stored in `build_selections.ai_fields`. Compatibility stays in the Go rules.

**Tech Stack:** Go 1.26 stdlib (`net/http`, `encoding/json`), PostgreSQL via pgx, React 19 + TypeScript, Playwright, Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-07-ai-spec-reading-design.md`

## Global Constraints

- No new Go module dependencies; stdlib only. Single Go image, no new runtime process. Do not use or copy code from `digikala-mcp` or `iran-mcp`.
- `OPENAI_API_KEY` is server-side only. Never log it, put it in an error message, a response, the frontend, `.env.example`, a fixture or a commit. Tests use the literal `test-only-key`. Never copy the main checkout's `.env`.
- Only Digikala product data (title and spec table) is sent to the relay. No IPs, account data or build data.
- Settings: `OPENAI_BASE_URL` (default `https://api.openai.com/v1`), `OPENAI_API_KEY` (empty = AI off), `OPENAI_MODEL` (default `cx/gpt-5.6-luna`), `OPENAI_PROXY_URL` (optional, same rules as `DIGIKALA_PROXY_URL`), `AI_DAILY_LIMIT` (positive integer, default `500`). AI reading is on only when Digikala is enabled **and** the key is set.
- Limits: 10 uncached reads (attempts that reach the LLM) per IP per hour; `AI_DAILY_LIMIT` uncached reads per server per 24 h, in memory. Cache hits and collapsed waiters never count.
- Time budget inside the server's 20 s write timeout: Digikala product fetch 6 s, LLM call 12 s, sequential; the cache write uses a detached context bounded to 2 s.
- Cache: per `(product_id, category)`; a row counts only when `parser_version == specread.ParserVersion` (start at `1`) and `read_at` is newer than 90 days. Successful reads are stored (including all-empty and `matchesCategory:false`); failures and title-only reads (no spec rows) are not.
- AI field sets per category, matching the custom-part form: cpu `socket, powerWatts`; motherboard `socket, memory, formFactor`; memory `memory`; case `formFactors`; cooler `sockets`; graphics `powerWatts`; power `wattage`; storage none (no AI call).
- Every user-visible string goes in both `web/src/i18n/locales/en.json` and `fa.json`; `npm run check:i18n` must pass. RTL-safe: product titles in `<bdi>`.
- Testing (CLAUDE.md): Go unit tests from TDD steps are fine. PostgreSQL tests run against a throwaway database (see "Test database" below). The final check is **Playwright only**: `docker compose -f compose.test.yaml up -d --build fake-digikala app`, `docker compose -f compose.test.yaml run --rm e2e`, `docker compose -f compose.test.yaml down -v`. Do not run `make docker-test` or the `go-test` service. Never touch other containers such as `shop-assist-db-1`.
- Playwright uses a fake OpenAI-compatible endpoint, never the real relay.

**Test database** (started once by the controller; implementers only use it):
```bash
docker run -d --rm --name shop-assist-ai-test-db -e POSTGRES_DB=shop_assist -e POSTGRES_USER=shop_assist -e POSTGRES_PASSWORD=test-only -p 127.0.0.1:55432:5432 postgres:17-alpine
export TEST_DATABASE_URL='postgres://shop_assist:test-only@127.0.0.1:55432/shop_assist?sslmode=disable'
```

## Review Focus

1. **Messy LLM replies** (prose around the JSON, code fences, `"Socket AM5"`, `"88 W"`, Persian digits, out-of-range watts, unknown sockets, fields of another category) must parse into known values or be dropped, never 500 and never stored invalid. → Task 4 `TestParse`.
2. **The part changes while a read is running** (user chooses a catalog part, removes the part or picks another product): the late result must not resurrect or overwrite anything. → Task 7 `withSpecRead` guard; Task 9 e2e step in `a failed or doubtful spec read still adds the part`.
3. **Digikala's spec table missing or malformed** (`specifications` null, a string, values that are numbers or objects): pricing must keep working, the read falls back to the title and is not cached. → Task 3 `TestMalformedSpecificationsStillPrice`, Task 4 `TestReadCachesOnlyWithSpecTable`.
4. **Bursts of identical reads** (several tabs or users picking the same product at once): one LLM call, one rate-limit charge, the same answer for all. → Task 4 `TestReadCollapsesConcurrentReads`.
5. **Forged `aiFields`** in a request (unknown names, fields with no value, on catalog parts): the server keeps only names whose field has a value on a custom part. → Task 1 `TestKeepAIFields`, Task 6 `TestSaveKeepsOnlyPresentAIFields`.

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/builder/specfields.go` (new) | Field sets per category, known-value filtering, `aiFields` filtering |
| `internal/builder/parts.go` | `Selection.AIFields`, validation |
| `internal/llm/client.go` (new) | OpenAI-compatible chat client |
| `internal/pricing/pricing.go` | `SpecRow`, `ProductSpecs`, `SpecSource` |
| `internal/digikala/client.go`, `testdata/product.json` | Spec table parsing, shared product cache |
| `internal/specread/prompt.go`, `parse.go`, `reader.go` (new) | Prompt, reply parsing, cache/collapse/limits orchestration |
| `internal/config/config.go` | OpenAI and AI limit settings |
| `internal/postgres/migrations/005_ai_spec_reading.sql` (new), `internal/postgres/specreads.go` (new), `builds.go` | Cache table, `ai_fields` column |
| `internal/httpapp/specs.go` (new), `features.go` (new), `prices.go`, `builds.go` | Endpoint, features, `aiFields` in `resolve` |
| `cmd/shop-assist/main.go`, `compose.yaml`, `.env.example` | Wiring and settings |
| `web/src/lib/api.ts`, `draft.ts`, locales | Types, calls, draft helpers, copy |
| `web/src/pages/Builder.tsx`, `builder/PartStep.tsx`, `components/Checks.tsx`, `pages/Shared.tsx`, `pages/builder/ReviewStep.tsx`, `styles/pages.css` | UI |
| `cmd/fake-digikala/main.go`, `compose.test.yaml`, `web/e2e/shop-assist.spec.ts`, `docs/deployment.md`, `README.md` | Fake LLM, e2e, docs |

---

### Task 1: Spec field sets and `aiFields` on selections

**Files:**
- Create: `internal/builder/specfields.go`
- Modify: `internal/builder/parts.go` (`Selection`, `ValidateSelections`)
- Test: `internal/builder/builder_test.go`

**Interfaces:**
- Produces:
  ```go
  // Field names are the Specs JSON keys, in this canonical order:
  // socket, memory, formFactor, formFactors, sockets, powerWatts, wattage.
  func CategoryFields(category Category) []string   // storage -> nil
  func PresentFields(specs Specs) []string           // non-empty fields, canonical order
  // KnownSpecs normalizes specs, keeps only the category's fields and drops
  // unknown values: unknown sockets (list entries individually), memory other
  // than DDR1-DDR5, unknown form factors, powerWatts outside 1..2000, wattage
  // outside 1..5000. A leading "SOCKET" is stripped from socket tokens.
  func KnownSpecs(category Category, specs Specs) Specs
  // KeepAIFields returns the names in fields that PresentFields(specs) has,
  // deduplicated, canonical order; nil when none.
  func KeepAIFields(specs Specs, fields []string) []string
  // Selection gains:
  AIFields []string `json:"aiFields,omitempty"`
  ```

- [ ] **Step 1: Write the failing tests**

```go
func TestCategoryFieldsMatchTheForm(t *testing.T) {
    // cpu [socket powerWatts]; motherboard [socket memory formFactor]; memory [memory];
    // case [formFactors]; cooler [sockets]; graphics [powerWatts]; power [wattage]; storage nil
}
func TestKnownSpecsDropsUnknownValues(t *testing.T) {
    got := KnownSpecs(CPU, Specs{Socket: "Socket AM5", PowerWatts: 88, Wattage: 650, Memory: "DDR5"})
    // got == Specs{Socket: "AM5", PowerWatts: 88}
    // KnownSpecs(CPU, Specs{Socket: "AM9", PowerWatts: 9000}) == Specs{}
    // KnownSpecs(Cooler, Specs{Sockets: []string{"am5", "LGA 1700", "XYZ"}}).Sockets == [AM5 LGA1700]
    // KnownSpecs(Motherboard, Specs{FormFactor: "Micro-ATX", Memory: "ddr5"}) == {FormFactor: MATX, Memory: DDR5}
    // KnownSpecs(Power, Specs{Wattage: 0}) and Wattage 6000 -> Specs{}
}
func TestKeepAIFields(t *testing.T) {
    specs := Specs{Socket: "AM5", PowerWatts: 88}
    // KeepAIFields(specs, []string{"powerWatts", "socket", "socket", "wattage", "bogus"}) == [socket powerWatts]
    // KeepAIFields(specs, nil) == nil; KeepAIFields(Specs{}, []string{"socket"}) == nil
}
func TestValidateSelectionsRejectsTooManyAIFields(t *testing.T) // 8 entries -> error; unknown name -> error
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/builder/ -run 'CategoryFields|KnownSpecs|KeepAIFields|AIFields' -v`
Expected: FAIL, `undefined: CategoryFields`.

- [ ] **Step 3: Implement** the four functions in `specfields.go` (reuse `knownSocket`, `knownMemory`, `knownFormFactor`, `NormalizeSpecs`), add `AIFields` to `Selection`, and make `ValidateSelections` reject more than 7 names or a name outside the seven field names.

- [ ] **Step 4: Run the package tests**

Run: `go test ./internal/builder/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/builder
git commit -m "Add spec field sets and AI field marks to selections"
```

---

### Task 2: OpenAI-compatible LLM client

**Files:**
- Create: `internal/llm/client.go`
- Test: `internal/llm/client_test.go`

**Interfaces:**
- Produces:
  ```go
  type Message struct {
      Role    string `json:"role"`    // "system" | "user"
      Content string `json:"content"`
  }
  type Options struct {
      BaseURL  string        // e.g. https://dev.xaviro.ir/v1 (path kept, trailing slash trimmed)
      APIKey   string        // required
      Model    string        // required
      ProxyURL string        // optional http(s) proxy
      Timeout  time.Duration // default 15s; callers bound each call with ctx
  }
  func New(o Options) (*Client, error)
  func (c *Client) Model() string
  // Chat posts {model, messages} to BaseURL+"/chat/completions" and returns
  // choices[0].message.content.
  func (c *Client) Chat(ctx context.Context, messages []Message) (string, error)
  var ErrUnavailable = errors.New("language model unavailable")
  ```

- [ ] **Step 1: Write the failing tests** (against `httptest.Server`)

```go
func TestChatSendsModelMessagesAndKey(t *testing.T) {
    // server asserts: POST /v1/chat/completions, Authorization == "Bearer test-only-key",
    // Content-Type application/json, body {"model":"m","messages":[...]} with no
    // "temperature" or "response_format"; the key appears in neither the URL nor the body.
    // reply {"choices":[{"message":{"role":"assistant","content":"hello"}}]} -> Chat returns "hello"
}
func TestChatFailuresAreUnavailable(t *testing.T) {
    // 500, 401, 429, invalid JSON, {"choices":[]}, empty content, and a server that sleeps
    // past a 50ms ctx deadline -> errors.Is(err, ErrUnavailable)
}
func TestErrorsNeverContainKey(t *testing.T) {
    // for each failure above and for New with a bad proxy: !strings.Contains(err.Error(), "test-only-key")
}
func TestNewValidates(t *testing.T) // empty key, empty model, "ftp://x" base, base with query, proxy "ftp://x" -> error
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/llm/ -v`
Expected: FAIL (package does not exist).

- [ ] **Step 3: Implement.** Same transport and proxy handling as `internal/digikala`. Limit the response body to 1 MiB. Errors wrap `ErrUnavailable` with the status code only, never the response body or the key. Send `Accept: application/json` and a generic `User-Agent`. Package doc: reused by project 3 (needs interview).

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/llm/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/llm
git commit -m "Add an OpenAI-compatible chat client"
```

---

### Task 3: Digikala spec table as an optional `SpecSource`

**Files:**
- Modify: `internal/pricing/pricing.go`, `internal/digikala/client.go`, `internal/digikala/testdata/product.json`
- Test: `internal/digikala/client_test.go`

**Interfaces:**
- Consumes: existing `pricing.Product`, `ErrUnavailable`, `ErrNotFound`.
- Produces:
  ```go
  // pricing
  type SpecRow struct{ Group, Title, Value string }
  type ProductSpecs struct {
      Title string    // title_fa, plus " / "+title_en when both exist and differ
      Rows  []SpecRow // empty when the table is missing or unreadable
  }
  // SpecSource is optional: handlers type-assert a PriceSource for it.
  type SpecSource interface {
      Specs(ctx context.Context, id int64) (ProductSpecs, error)
  }
  // digikala
  func (c *Client) Specs(ctx context.Context, id int64) (pricing.ProductSpecs, error)
  ```

- [ ] **Step 1: Extend the fixture.** Add to `product.json` (product 12345678) `"specifications":[{"title":"مشخصات فنی","attributes":[{"title":"سوکت","values":["AM5"]},{"title":"توان طراحی حرارتی","values":["65 وات"]},{"title":"حداکثر توان مصرفی","values":["88 وات"]},{"title":"تعداد هسته","values":["6"]}]}]`. Leave `product_out_of_stock.json` without a table. The fake Digikala server serves fixtures as they are, so it picks this up.

- [ ] **Step 2: Write the failing tests**

```go
func TestSpecsReadsSpecificationTable(t *testing.T) {
    // Specs(12345678): Title starts with "پردازنده" and contains "AMD Ryzen 5 7600 Processor";
    // Rows[0] == {Group: "مشخصات فنی", Title: "سوکت", Value: "AM5"}; len(Rows) == 4
}
func TestSpecsSharesProductFetch(t *testing.T)    // Product(id) then Specs(id) -> the server sees one request
func TestMalformedSpecificationsStillPrice(t *testing.T) {
    // for specifications = null, "oops", {"a":1}, and [{"title":"g","attributes":[{"title":"x","values":[1, {"y":2}, "ok"]}]}]:
    // Product still returns the price; Specs returns no error; the last case gives one row with Value "1, ok"
}
func TestSpecsWithoutTableIsTitleOnly(t *testing.T) // out-of-stock fixture -> Rows empty, Title set
func TestSpecsNotFound(t *testing.T)               // 404 -> errors.Is(err, pricing.ErrNotFound)
// TestLive (DIGIKALA_LIVE=1 only): also call Specs on the first search result and log len(Rows)
```

- [ ] **Step 3: Run them to see them fail**

Run: `go test ./internal/digikala/ -v`
Expected: FAIL, `c.Specs undefined`.

- [ ] **Step 4: Implement.** Decode `specifications` as `json.RawMessage` and parse it separately, ignoring any error, so a bad table never breaks pricing. Accept string and number values; join several with `", "`; skip empty ones. Cap at 80 rows and 300 runes per value. The product cache entry stores both the `Product` and the `ProductSpecs` under the existing `"p:"+id` key; `Product` and `Specs` share one fetch.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/digikala/ ./internal/pricing/ -v`
Expected: PASS (TestLive skipped).

- [ ] **Step 6: Commit**

```bash
git add internal/pricing internal/digikala
git commit -m "Read Digikala spec tables through an optional spec source"
```

---

### Task 4: Spec reader (prompt, parser, cache, collapse, limits)

**Files:**
- Create: `internal/specread/prompt.go`, `internal/specread/parse.go`, `internal/specread/reader.go`
- Test: `internal/specread/specread_test.go`

**Interfaces:**
- Consumes: `builder.CategoryFields`, `builder.KnownSpecs`, `builder.PresentFields` (Task 1); `llm.Message` (Task 2); `pricing.ProductSpecs` (Task 3).
- Produces:
  ```go
  const ParserVersion = 1
  const MaxAge = 90 * 24 * time.Hour
  var (
      ErrRateLimited       = errors.New("spec read rate limited")
      ErrSourceUnavailable = errors.New("product specs unavailable") // the load func failed
      ErrUnavailable       = errors.New("spec read unavailable")     // LLM failed or replied unusably
  )
  type Chatter interface {
      Chat(ctx context.Context, messages []llm.Message) (string, error)
  }
  type Result struct {
      Specs           builder.Specs
      AIFields        []string // PresentFields(Specs); empty when !MatchesCategory
      MatchesCategory bool
      Cached          bool
  }
  type Cached struct {
      ProductID       int64
      Category        builder.Category
      Specs           builder.Specs
      AIFields        []string
      MatchesCategory bool
      Model           string
      ParserVersion   int
      ReadAt          time.Time
  }
  type Store interface {
      CachedSpecRead(ctx context.Context, productID int64, category builder.Category) (Cached, bool, error)
      SaveSpecRead(ctx context.Context, read Cached) error
  }
  type Options struct {
      Chat        Chatter
      Store       Store
      Model       string
      LoadTimeout time.Duration // default 6s
      ChatTimeout time.Duration // default 12s
      SaveTimeout time.Duration // default 2s
      Now         func() time.Time
  }
  func NewReader(o Options) *Reader
  // Read returns the category's specs for a product. load fetches the spec
  // table on a miss; allow is asked once, after load and right before the LLM
  // call, and false gives ErrRateLimited.
  func (r *Reader) Read(ctx context.Context, productID int64, category builder.Category,
      load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (Result, error)
  func Prompt(category builder.Category, specs pricing.ProductSpecs) []llm.Message
  func Parse(category builder.Category, reply string) (Result, error) // ErrUnavailable when no JSON object
  ```

- [ ] **Step 1: Write the failing tests** (fake `Chatter`, in-memory `Store`, fixed `Now`)

```go
func TestPromptListsOnlyCategoryFields(t *testing.T) {
    // Prompt(CPU, specs): 2 messages, system then user.
    // system contains the line "Category: cpu", "socket", "powerWatts", "matchesCategory", "null",
    //   and peak-power guidance ("PPT" and "Max Turbo Power"); it does not contain "wattage" or "formFactors".
    // Prompt(Motherboard, ...) system contains "EATX", "ATX", "MATX", "ITX".
    // user contains the title and the line "سوکت: AM5"; with no rows it contains the title only.
}
func TestParse(t *testing.T) { // table-driven, category CPU unless noted
    // "```json\n{\"matchesCategory\":true,\"socket\":\"AM5\",\"powerWatts\":88}\n```" -> {AM5 88}, AIFields [socket powerWatts]
    // "Sure! {\"socket\":\"Socket AM5\",\"powerWatts\":\"88 W\"} Hope it helps {x}" -> {AM5 88} (missing matchesCategory means true)
    // {"socket":"AM5","powerWatts":"۸۸ وات"} -> PowerWatts 88
    // {"socket":"AM9","powerWatts":9999,"wattage":650} -> Specs{}, AIFields nil, no error
    // {"socket":null,"powerWatts":null} -> Specs{}, no error
    // {"matchesCategory":false,"socket":"AM5"} -> MatchesCategory false, Specs{}, AIFields nil
    // Case: {"formFactors":["ATX","mini-itx"]} -> [ATX ITX]; Motherboard {"formFactor":"Micro-ATX","memory":"ddr5","socket":"LGA 1700"} -> MATX DDR5 LGA1700
    // "no json here" and "{broken" -> errors.Is(err, ErrUnavailable)
}
func TestReadUsesFreshCache(t *testing.T)        // fresh row: load, allow, chat never called; Result.Cached true
func TestReadRereadsStaleCache(t *testing.T)     // ParserVersion 0, or ReadAt = now-91d -> chat called once, row replaced
func TestReadCachesOnlyWithSpecTable(t *testing.T) {
    // rows present -> saved Cached{Model "m", ParserVersion 1, ReadAt now, MatchesCategory, Specs, AIFields}
    // title only (no rows) -> result returned, nothing saved
    // matchesCategory false with rows -> saved with MatchesCategory false
}
func TestReadCollapsesConcurrentReads(t *testing.T) {
    // chat blocks until released; 5 goroutines Read the same (id, category);
    // release -> chat called 1 time, allow called 1 time, all 5 results equal
}
func TestReadMapsFailures(t *testing.T) {
    // load error -> ErrSourceUnavailable, allow and chat not called
    // allow false -> ErrRateLimited, chat not called
    // chat error -> ErrUnavailable; unparsable reply -> ErrUnavailable; nothing saved in any case
}
func TestReadKeepsResultWhenCallerLeaves(t *testing.T) // cancel the caller ctx while chat runs -> Read returns ctx error, the row is still saved
func TestStorageNeedsNoCall(t *testing.T)               // Storage -> MatchesCategory true, empty specs, nothing called
func TestLive(t *testing.T) // t.Skip unless OPENAI_LIVE=1; reads OPENAI_BASE_URL, OPENAI_API_KEY, OPENAI_MODEL from env
                            // (never logs them); a Ryzen 5 7600 table -> Socket AM5 and PowerWatts 88
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/specread/ -v`
Expected: FAIL (package does not exist).

- [ ] **Step 3: Implement**

- **Prompt:** English system message, one line per category field with format and examples (sockets like `AM5`, `LGA1700`; memory `DDR4`/`DDR5`; form factors `EATX`, `ATX`, `MATX`, `ITX`; watts as integers; CPU power is peak package power, PPT / Max Turbo Power, not TDP, e.g. 88 for a Ryzen 5 7600; GPU power is total board power). It says: reply with one JSON object only, `null` for anything the page does not state, never guess, and `"matchesCategory": false` when the product is not a `<category name>`. It contains the exact line `Category: <category id>` (the e2e fake keys off it). User message: `Product: <title>` then one `Title: Value` line per row; cap the user message at 6000 runes.
- **Parse:** try each `{` in order and decode one value with `json.Decoder` from there, so trailing prose is ignored; take the first that decodes into a JSON object. Read fields leniently: a string or a list for list fields; for watts, a JSON number or a string whose first digit run (after Persian/Arabic → Latin digits) is the value. Keep only `CategoryFields`, then `builder.KnownSpecs`; `AIFields = builder.PresentFields(specs)`.
- **Read:** storage (no fields) returns at once. Check the store (a store error counts as a miss). Collapse by `productID/category` with a mutex-guarded map of in-flight calls; the leader runs on `context.WithoutCancel(ctx)` with `LoadTimeout`, then `allow()`, then `ChatTimeout`, and saves with `SaveTimeout` when rows were present. Waiters select on their own `ctx` and the flight. If the leader's error is `ErrRateLimited`, a waiter runs its own read once (its IP may still have budget). Log failures without the key, title or IP.

- [ ] **Step 4: Run the tests**

Run: `go test -race ./internal/specread/ -v`
Expected: PASS (TestLive skipped).

- [ ] **Step 5: Commit**

```bash
git add internal/specread
git commit -m "Read product specs with an LLM through our own normalization and cache"
```

---

### Task 5: Settings, migration and storage

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `internal/postgres/builds.go`, `internal/postgres/store_test.go`
- Create: `internal/postgres/migrations/005_ai_spec_reading.sql`, `internal/postgres/specreads.go`

**Interfaces:**
- Consumes: `specread.Cached`, `specread.Store` (Task 4); `Selection.AIFields` (Task 1).
- Produces: `Config.OpenAIBaseURL`, `OpenAIAPIKey`, `OpenAIModel`, `OpenAIProxyURL string`, `Config.AIDailyLimit int`, `func (c Config) AISpecsEnabled() bool` (`DigikalaEnabled && OpenAIAPIKey != ""`). `*postgres.Store` implements `specread.Store`. `SaveBuild`/`GetBuild`/`SharedBuild` round-trip `AIFields`.

- [ ] **Step 1: Write the failing tests**

```go
// config_test.go
func TestAISettings(t *testing.T) {
    // defaults: OpenAIBaseURL "https://api.openai.com/v1", OpenAIModel "cx/gpt-5.6-luna", AIDailyLimit 500, AISpecsEnabled false
    // OPENAI_API_KEY=test-only-key -> AISpecsEnabled true; plus DIGIKALA_ENABLED=false -> false
    // OPENAI_BASE_URL=https://dev.xaviro.ir/v1/ -> "https://dev.xaviro.ir/v1"; "not-a-url", "ftp://x", "https://x/v1?a=1" -> error
    // OPENAI_PROXY_URL=http://10.0.0.1:3128 ok; ftp://x -> error
    // AI_DAILY_LIMIT=0, -1, abc -> error; 20 -> 20
    // no error message contains "test-only-key"
}
// store_test.go (PostgreSQL)
func TestSpecReadCacheRoundTrip(t *testing.T) {
    // CachedSpecRead on empty -> ok false
    // SaveSpecRead(Cached{12345678, cpu, {AM5 88}, [socket powerWatts], true, "m", 1, at}) then read -> equal (ReadAt compared with Equal)
    // saving again with other specs replaces the row; another category is a separate row
}
func TestSaveBuildKeepsAIFields(t *testing.T) {
    // custom cpu with Specs{AM5, 88}, AIFields [socket] -> GetBuild cpu.AIFields == [socket]
    // a catalog selection reads back with AIFields nil
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/config/ && go test ./internal/postgres/ -run 'SpecRead|AIFields' -v` (with `TEST_DATABASE_URL`)
Expected: FAIL.

- [ ] **Step 3: Write the migration**

```sql
ALTER TABLE build_selections ADD COLUMN ai_fields text[];

CREATE TABLE ai_spec_reads (
    product_id       bigint      NOT NULL,
    category         text        NOT NULL,
    specs            jsonb       NOT NULL,
    ai_fields        text[]      NOT NULL DEFAULT '{}',
    matches_category boolean     NOT NULL,
    model            text        NOT NULL,
    parser_version   integer     NOT NULL,
    read_at          timestamptz NOT NULL,
    PRIMARY KEY (product_id, category)
);
```

- [ ] **Step 4: Implement**

- `config.Read` parses the five settings in the style of `DIGIKALA_*`; errors name the setting, never its value.
- `specreads.go`: `CachedSpecRead` and `SaveSpecRead` (`INSERT ... ON CONFLICT (product_id, category) DO UPDATE`).
- `SaveBuild` inserts `ai_fields` (NULL for catalog selections or when empty); `buildQuery` adds `'aiFields', s.ai_fields`.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/config/ && go test ./internal/postgres/ -v` (with `TEST_DATABASE_URL`)
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/config internal/postgres
git commit -m "Store AI spec reads and AI field marks"
```

---

### Task 6: Spec endpoint, features, `aiFields` in resolve, wiring

**Files:**
- Create: `internal/httpapp/specs.go`, `internal/httpapp/features.go`, `internal/httpapp/specs_test.go`
- Modify: `internal/httpapp/prices.go`, `prices_test.go`, `builds.go`, `builds_test.go`, `cmd/shop-assist/main.go`, `compose.yaml`, `.env.example`

**Interfaces:**
- Consumes: `specread.Reader` and errors (Task 4), `pricing.SpecSource` (Task 3), `builder.KeepAIFields` (Task 1), config (Task 5), `llm.New` (Task 2).
- Produces:
  ```go
  type Features struct {
      Digikala bool `json:"digikala"`
      AISpecs  bool `json:"aiSpecs"`
  }
  func RegisterFeatures(mux *http.ServeMux, f Features) // GET /api/features; removed from RegisterPrices
  // source or reader nil means AI reading is off: the endpoint answers 503 ai_disabled.
  func RegisterSpecs(mux *http.ServeMux, source pricing.SpecSource, reader *specread.Reader, signer pricing.Signer, origin string, dailyLimit int)
  ```
  HTTP: `POST /api/specs/digikala` (same-origin `mutation`), body `{"digikalaToken":"...","category":"cpu"}` → `{"specs":{...},"aiFields":[...],"matchesCategory":bool,"cached":bool}` (`aiFields` is `[]`, never `null`). Errors: `invalid_request` 400 (bad body or category), `invalid_quote` 400, `rate_limited` 429 with `Retry-After: 3600`, `digikala_unavailable` 502, `ai_unavailable` 502, `ai_disabled` 503.

- [ ] **Step 1: Write the failing tests** (fake `SpecSource`, fake `Chatter`, in-memory `specread.Store` in the test file)

```go
func TestSpecsEndpointReadsVerifiedProduct(t *testing.T) {
    // token for product 7, category cpu, chat replies {"socket":"AM5","powerWatts":88}
    // -> 200 {"specs":{"socket":"AM5","powerWatts":88},"aiFields":["socket","powerWatts"],"matchesCategory":true,"cached":false}
    // the source was asked for id 7; a second identical call -> "cached":true and chat still called once
}
func TestSpecsRejectsBadInput(t *testing.T) {
    // no token or a tampered token -> 400 invalid_quote; category "gpu" -> 400 invalid_request;
    // wrong Origin -> 403 invalid_origin; none of these call the source or chat
}
func TestSpecsDisabled(t *testing.T) {
    // RegisterSpecs with nil reader -> 503 ai_disabled
    // RegisterFeatures(Features{Digikala: true}) -> GET /api/features body {"digikala":true,"aiSpecs":false}
}
func TestSpecsRateLimits(t *testing.T) {
    // 10 uncached reads (products 1..10) from 10.0.0.1 -> 200; the 11th -> 429 rate_limited, chat called 10 times
    // a cached product from 10.0.0.1 -> 200; an uncached read from 10.0.0.2 -> 200
    // dailyLimit 3: the 4th uncached read across different IPs -> 429
}
func TestSpecsMapsFailures(t *testing.T) // source error -> 502 digikala_unavailable; chat error -> 502 ai_unavailable
func TestStorageSpecsNeedNoAI(t *testing.T) // category storage -> 200 {"specs":{},"aiFields":[],"matchesCategory":true,"cached":false}, nothing called
// builds_test.go (PostgreSQL)
func TestSaveKeepsOnlyPresentAIFields(t *testing.T) {
    // custom cpu {socket AM5} with aiFields [socket, powerWatts, bogus] -> saved aiFields [socket]
    // catalog cpu with aiFields [socket] -> saved without aiFields
}
```
Update `TestPricesDisabled` for the features move.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/httpapp/ -v` (with `TEST_DATABASE_URL`)
Expected: FAIL, `undefined: RegisterSpecs`.

- [ ] **Step 3: Implement**

- `specs.go`: a general limiter of 60 calls per minute per IP on the endpoint (protects the DB; answers `rate_limited`), plus `hourly := newLimiter(10, time.Hour)` and `daily := newLimiter(dailyLimit, 24*time.Hour)` under one key. `allow` is `hourly.allow(ip) && daily.allow("all")`. Verify the token, check `builder.ValidCategory`, then call `reader.Read` with `load = func(ctx) { return source.Specs(ctx, quote.ProductID) }`. Map `specread.ErrRateLimited`, `ErrSourceUnavailable`, and anything else to `ai_unavailable`.
- `builds.go` `resolve`: after catalog specs are set, `AIFields = nil` for catalog selections and `builder.KeepAIFields(selection.Specs, selection.AIFields)` for custom ones. Write the result back to `inputs[i]` as today.
- `main.go`: `RegisterFeatures(api, Features{Digikala: source != nil, AISpecs: reader != nil})`. When `cfg.AISpecsEnabled()`, build `llm.New(llm.Options{BaseURL, APIKey, Model, ProxyURL})` and `specread.NewReader(specread.Options{Chat: client, Store: db, Model: cfg.OpenAIModel})`. The spec source is the Digikala client (assert `pricing.SpecSource`).
- `compose.yaml`: pass `OPENAI_BASE_URL`, `OPENAI_API_KEY`, `OPENAI_MODEL`, `OPENAI_PROXY_URL`, `AI_DAILY_LIMIT` with `${VAR:-}` defaults.
- `.env.example`: a commented block with **empty** placeholders for the five settings, saying the key stays server-side and AI reading is off without it.

- [ ] **Step 4: Run all Go tests**

Run: `go test -race ./...` (with `TEST_DATABASE_URL`)
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal cmd/shop-assist compose.yaml .env.example
git commit -m "Serve AI spec reads for picked Digikala products"
```

---

### Task 7: Frontend data layer and copy

**Files:**
- Modify: `web/src/lib/api.ts`, `web/src/lib/draft.ts`, `web/src/i18n/locales/en.json`, `web/src/i18n/locales/fa.json`

**Interfaces:**
- Consumes: the HTTP contract in Task 6.
- Produces:
  ```ts
  export type SpecField = keyof Specs
  export type SpecRead = { specs: Specs; aiFields: SpecField[]; matchesCategory: boolean; cached: boolean }
  // Selection gains: aiFields?: SpecField[]
  // errorCodes gains: 'ai_disabled', 'ai_unavailable'
  api.features(signal?) => Promise<{ digikala: boolean; aiSpecs: boolean }>
  api.readSpecs(digikalaToken: string, category: Category, signal?: AbortSignal) => Promise<SpecRead>
  /** Fields each category's custom form has; the AI reads the same ones. Mirrors builder.CategoryFields. */
  export const categoryFields: Record<Category, SpecField[]>
  // draft.ts
  export type SpecNote = 'failed' | 'limited' | 'mismatch' | 'manual'
  // DraftPart gains: aiFields?: SpecField[]; specNote?: SpecNote  (specNote is draft-only, never sent)
  export function fromDigikalaProduct(signed: SignedQuote, note?: SpecNote): DraftPart // custom part named quote.title.trim().slice(0, 160), specs {}, priced with withDigikalaPrice
  /** Applies a finished read only if the part is still this custom Digikala product. */
  export function withSpecRead(part: DraftPart, productId: number, read: SpecRead): DraftPart
  export function withSpecNote(part: DraftPart, productId: number, note: SpecNote): DraftPart // same guard
  /** Keeps a field's AI mark only while its value is unchanged; drops specNote 'mismatch'/'manual' when specs are entered. */
  export function withEditedSpecs(part: DraftPart, specs: Specs): DraftPart
  ```

- [ ] **Step 1: Implement types, calls and draft helpers**

- `withSpecRead`: if `part.source !== 'custom' || part.digikala?.quote.productId !== productId` return `part` unchanged. `matchesCategory: false` → `specs: {}`, `aiFields: undefined`, `specNote: 'mismatch'`; otherwise `specs = read.specs`, `aiFields = read.aiFields` (undefined when empty), `specNote` cleared.
- `toSelections` sends `aiFields` for custom parts only (when non-empty). `fromSelections` reads `aiFields` for custom parts.
- Move `customFields` out of `PartStep.tsx` into `categoryFields` in `api.ts` and import it there.
- Keep the draft storage key `shop-assist:draft:v3`: the new fields are optional.

- [ ] **Step 2: Add copy** in both locales: `builder.ai.find` ("Find on Digikala"), `builder.ai.reading` ("Reading specs…"), `builder.ai.mark` ("Read by AI, please check"), `builder.ai.legend` ("✨ Read by AI, please check"), `builder.ai.failed` ("Couldn't read the specs. Enter them below so we can check this part."), `builder.ai.limited` ("Too many spec reads right now. Enter the specs below or try again later."), `builder.ai.mismatch` ("This doesn't look like {{category}} — check the product."), `builder.ai.manual` ("Enter the specs below so we can check this part."), `builder.ai.waitToSave` ("Reading specs…"), `errors.ai_disabled`, `errors.ai_unavailable`.

- [ ] **Step 3: Verify**

Run: `npm run build --prefix web`
Expected: the i18n check, typecheck and Vite build pass. Fix every call site the type changes break.

- [ ] **Step 4: Commit**

```bash
git add web/src/lib web/src/i18n web/src/pages/builder/PartStep.tsx
git commit -m "Add AI spec reads and field marks to the frontend data layer"
```

---

### Task 8: Builder, part card, form and shared UI

**Files:**
- Modify: `web/src/pages/Builder.tsx`, `web/src/pages/builder/PartStep.tsx`, `web/src/pages/builder/ReviewStep.tsx`, `web/src/components/Checks.tsx`, `web/src/pages/Shared.tsx`, `web/src/styles/pages.css`

**Interfaces:**
- Consumes: Task 7 exports; existing `DigikalaPicker`.
- Produces:
  ```tsx
  <SpecChips category specs aiFields?={SpecField[]} />   // each AI chip carries <span data-testid="ai-mark" title={t('builder.ai.mark')}>✨</span>
  // PartStep gains prop: ai: { enabled: boolean; reading: boolean; onFind: (quote: SignedQuote) => void }
  ```
  Test ids: `find-on-digikala` (button), `part-specs` (the selected custom part's spec block), `spec-reading`, `spec-note`, `ai-field-mark` (✨ beside a form label).

- [ ] **Step 1: Implement**

- **Builder.tsx:** keep `features.aiSpecs`. `findOnDigikala(category, signed)` aborts that category's running read, sets `fromDigikalaProduct(signed, aiSpecs ? undefined : 'manual')`, and, when `aiSpecs` and `categoryFields[category].length > 0`, calls `api.readSpecs` with an `AbortController` kept per category. It applies the outcome with a **functional** `setDraft` and `withSpecRead`/`withSpecNote` (never a stale closure): `rate_limited` → `'limited'`, any other error → `'failed'`, abort → nothing. `reading` is the set of categories with a live controller. `choose`, remove and `addCustom` with a new name abort that category's read. `addCustom` with the same name uses `withEditedSpecs(current, specs)`, and with a new name keeps the specs and their marks through `withEditedSpecs` (the price resets as today). While any read runs, `save()` returns early and every save button is disabled with `builder.ai.waitToSave`.
- **PartStep:** when Digikala is enabled, a `find-on-digikala` button sits beside "Add custom part" in the custom box and opens `DigikalaPicker` with `initialQuery = t('categories.<category>.name')`. For a selected custom part, a `part-specs` block above the price panel shows `spec-reading` (role status) while reading, otherwise `SpecChips` with `aiFields` plus the `builder.ai.legend` line when any mark shows, and the `spec-note` text for the note (`mismatch` interpolates the category name). The custom form shows `ai-field-mark` beside each label whose field is still in `aiFields` with an unchanged value, disables its inputs while reading, and remounts when the part's specs change from outside (key includes `JSON.stringify(selected.specs)`).
- **ReviewStep:** its save button follows the same disabled state (pass `reading` in).
- **Shared:** pass `selection.aiFields` to `SpecChips` for custom parts (read-only marks).
- **CSS:** an `.is-ai` chip style and the legend, RTL-safe, no horizontal scroll at 390 px.

- [ ] **Step 2: Verify**

Run: `npm run build --prefix web`
Expected: PASS with no type errors.

- [ ] **Step 3: Commit**

```bash
git add web/src
git commit -m "Find parts on Digikala and show AI-read specs for checking"
```

---

### Task 9: Fake LLM, end-to-end tests, docs

**Files:**
- Modify: `cmd/fake-digikala/main.go`, `compose.test.yaml`, `web/e2e/shop-assist.spec.ts`, `docs/deployment.md`, `README.md`

**Interfaces:**
- Consumes: the prompt's `Category: <id>` line (Task 4); test ids (Task 8).
- Produces: `POST /openai/v1/chat/completions` on the fake server (port 8081). It answers 401 unless `Authorization: Bearer test-only-key` (flag `-llm-key`). By the `Category:` line in the system message: `cpu` waits 1 s, then answers prose plus a fenced `{"matchesCategory": true, "socket": "AM5", "powerWatts": 88}`; `motherboard` waits 1.5 s, then `{"matchesCategory": true, "socket": "AM5", "memory": "DDR5", "formFactor": "ATX"}`; `memory` → `{"matchesCategory": false, "memory": null}`; `graphics` → HTTP 500; anything else → `{"matchesCategory": true}`. Reply shape: `{"choices":[{"message":{"role":"assistant","content":"..."}}]}`.

- [ ] **Step 1: Implement the fake and Compose wiring.** App env in `compose.test.yaml`: `OPENAI_BASE_URL: http://fake-digikala:8081/openai/v1`, `OPENAI_API_KEY: test-only-key`, `OPENAI_MODEL: fake-model`. Update the fake's doc comment and the Compose comment.

- [ ] **Step 2: Write the e2e tests**

```ts
test('find a CPU on Digikala and check the specs AI read', async ({ page, baseURL }) => {
  // /builder?start=1, go to the CPU step; click find-on-digikala
  // the dialog's search box holds t.categories.cpu.name; pick the first result
  // part-specs shows AM5 and 88 W with 2 ai-mark; the Digikala price card shows the fixture price
  // the form's power field holds 88 with an ai-field-mark; change it to 95 and click update
  //   -> 1 ai-mark (socket), chip 95 W
  // go to review, sign in, save; reload via /builder?id=... -> CPU step shows 1 ai-mark and 95 W
  // share; the shared page shows 1 ai-mark
})

test('a failed or doubtful spec read still adds the part', async ({ page }) => {
  // graphics step: find and pick -> title and price show, spec-note = t.builder.ai.failed, no ai-mark,
  //   the form's power field is empty and editable
  // memory step: find and pick -> spec-note shows the mismatch text with the memory category name, no ai-mark
  // motherboard step: find and pick, then at once choose the first catalog motherboard;
  //   wait 2.5 s -> the catalog motherboard is still pressed and no part-specs block exists (Review Focus 2)
})
```

- [ ] **Step 3: Run Playwright** (the final check; never `make docker-test`)

```bash
docker compose -f compose.test.yaml up -d --build fake-digikala app
docker compose -f compose.test.yaml run --rm e2e
docker compose -f compose.test.yaml down -v
```
Expected: every Playwright test passes.

- [ ] **Step 4: Document**

- `docs/deployment.md` settings table (Persian, matching the existing rows): the five settings, that the key stays server-side, that AI reading is off without it, the limits, and that the relay must be reachable from the server (use `OPENAI_PROXY_URL` otherwise). Note the live checks: `DIGIKALA_LIVE=1 go test ./internal/digikala -run TestLive` must confirm the spec table before release, and `OPENAI_LIVE=1 go test ./internal/specread -run TestLive` checks the relay.
- `README.md`: a short feature line.

- [ ] **Step 5: Commit**

```bash
git add cmd/fake-digikala compose.test.yaml web/e2e docs README.md
git commit -m "Test AI spec reading end to end with a fake LLM and document its settings"
```
