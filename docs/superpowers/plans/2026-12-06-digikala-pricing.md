# Digikala Pricing Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let each selected part be priced manually or from a matching Digikala product, refresh Digikala prices on demand, and show the total split by source with update times.

**Architecture:** A new `internal/digikala` client (our own code, public `api.digikala.com` JSON endpoints) implements a small `pricing.PriceSource` interface. The server signs every quote it fetches (HMAC); the browser stores the quote and token in its draft and sends only the token back. `resolve` turns a valid token into the selection's price, and each saved selection keeps its own snapshot in `build_selections`. Reviews and summaries gain a manual/Digikala breakdown.

**Tech Stack:** Go 1.26 (`net/http`, `crypto/hmac`), PostgreSQL via pgx, React 19 + TypeScript, Playwright, Docker Compose.

**Spec:** `docs/superpowers/specs/2026-12-06-digikala-pricing-design.md`

## Global Constraints

- Do not use or copy code from `digikala-mcp` (PolyForm Noncommercial). Write our own client.
- Prices are stored and shown in whole tomans; Digikala returns rials: `tomans = rials / 10`.
- The browser never sends a Digikala price. A `digikala` selection carries only `digikalaToken`; any client-sent `priceTomans`, `priceUpdatedAt` or `digikala` object is ignored.
- Manual pricing must keep working when Digikala is slow, blocked, disabled or returns something unexpected.
- Keep the single Go image; no new runtime processes. No new Go module dependencies.
- Settings: `DIGIKALA_ENABLED` (bool, default `true`), `DIGIKALA_BASE_URL` (default `https://api.digikala.com`), `DIGIKALA_PROXY_URL` (optional HTTP(S) proxy). The quote-signing key is derived from `OTP_SECRET` (HMAC-SHA256 of `"digikala-quote-v1"`), so no new secret is required. *(Plan call: the spec listed a separate secret; deriving it removes an ops step without weakening it.)*
- Every user-visible string goes in both `web/src/i18n/locales/en.json` and `fa.json`; `npm run check:i18n` must pass. RTL-safe: wrap product titles in `<bdi>`.
- Out of scope: price history, scheduled refresh, cross-build match memory, other shops, AI.
- Existing tests must keep passing: `go test ./...` (with `TEST_DATABASE_URL` for PostgreSQL tests), `npm run build`, `make docker-test`.

## Review Focus

1. **Forged Digikala data in a request body** (`priceSource:"digikala"` with a `digikala` object or `priceTomans` but no or a bad token) must be rejected with `invalid_quote`, never stored or totalled. → Task 5 test `TestResolveRejectsForgedDigikalaPrice`.
2. **A product with no sellable price** (out of stock, no default variant, price 0 or missing) must count as unpriced, not as 0 tomans, and keep the previous price when refreshing. → Task 2 test `TestRefreshKeepsLastPriceWhenUnavailable`, Task 3 test `TestProductWithoutPriceIsUnavailable`.
3. **"Update all" where one product fails** must still update the rest and report the failed ids. → Task 5 test `TestQuoteReportsPartialFailures`.
4. **Search queries with Persian/Arabic digits, extra spaces or empty text** must be normalized; an empty query returns 400 `invalid_query` without calling Digikala. → Task 5 test `TestSearchValidatesQuery`.
5. **Changing the selected part** must drop its Digikala source and snapshot, like it clears manual prices today. → Task 6 test step (typecheck plus Playwright assertion in Task 8).

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/builder/pricing.go` (new) | `PriceSource` values, `DigikalaQuote`, `PriceBreakdown`, `Breakdown()` |
| `internal/builder/parts.go`, `build.go` | `Selection` gains source fields; `Review`/`Summary`/`SharedBuild` gain breakdown |
| `internal/pricing/pricing.go` (new) | `Product`, `PriceSource` interface, `Refresh` |
| `internal/pricing/token.go` (new) | `Signer`: sign and verify quote tokens |
| `internal/digikala/client.go` (new) | HTTP client, response mapping, cache, proxy |
| `internal/digikala/testdata/*.json` (new) | Recorded search and product responses |
| `internal/config/config.go` | Digikala settings |
| `internal/postgres/migrations/004_price_sources.sql` (new) | Source column and snapshot |
| `internal/postgres/builds.go` | Save/read snapshot, list breakdown |
| `internal/httpapp/prices.go` (new) | `/api/features`, search and quote endpoints |
| `internal/httpapp/ratelimit.go` (new) | In-memory per-IP limiter |
| `internal/httpapp/builds.go`, `router.go` | Token-aware `resolve`, tokens in responses, CSP |
| `cmd/shop-assist/main.go` | Wiring |
| `cmd/fake-digikala/main.go` (new) | Fixture server for e2e only (not in the runtime image) |
| `web/src/lib/api.ts`, `web/src/lib/draft.ts` | Types, calls, draft source fields |
| `web/src/pages/builder/DigikalaPicker.tsx` (new) | Search dialog |
| `web/src/pages/builder/PriceBreakdown.tsx` (new) | Split total |
| `web/src/pages/builder/PartStep.tsx`, `ReviewStep.tsx`, `Summary.tsx`, `web/src/pages/Builder.tsx`, `Shared.tsx`, `Profile.tsx` | UI |

---

### Task 1: Price source domain types and breakdown

**Files:**
- Create: `internal/builder/pricing.go`
- Modify: `internal/builder/parts.go` (`Selection`, `ValidateSelections`), `internal/builder/compatibility.go` (`Review`, `ReviewSelections`), `internal/builder/build.go` (`Summary`, `SharedBuild`, `Public`)
- Test: `internal/builder/builder_test.go`

**Interfaces:**
- Produces:
  ```go
  const (PriceManual = "manual"; PriceDigikala = "digikala")
  type DigikalaQuote struct {
      ProductID   int64     `json:"productId"`
      Title       string    `json:"title"`
      URL         string    `json:"url"`
      Image       string    `json:"image,omitempty"`
      PriceTomans *int64    `json:"priceTomans"`   // nil: never had a sellable price
      FetchedAt   time.Time `json:"fetchedAt"`     // when PriceTomans was fetched
      InStock     bool      `json:"inStock"`
      CheckedAt   time.Time `json:"checkedAt"`     // last refresh attempt that reached Digikala
  }
  // Selection gains:
  PriceSource   string         `json:"priceSource,omitempty"`   // "" == manual
  Digikala      *DigikalaQuote `json:"digikala,omitempty"`
  DigikalaToken string         `json:"digikalaToken,omitempty"`
  type PriceBreakdown struct {
      ManualTomans     int64      `json:"manualTomans"`
      ManualCount      int        `json:"manualCount"`
      DigikalaTomans   int64      `json:"digikalaTomans"`
      DigikalaCount    int        `json:"digikalaCount"`
      OldestDigikalaAt *time.Time `json:"oldestDigikalaAt,omitempty"`
  }
  func Breakdown(selections []Selection) PriceBreakdown
  // Review, Summary and SharedBuild gain: Prices PriceBreakdown `json:"prices"`
  ```

- [ ] **Step 1: Write the failing tests**

```go
func TestBreakdownSplitsBySource(t *testing.T) {
    at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
    older := at.Add(-time.Hour)
    p := func(v int64) *int64 { return &v }
    got := Breakdown([]Selection{
        {Category: CPU, PriceTomans: p(9_800_000), PriceSource: PriceDigikala, Digikala: &DigikalaQuote{FetchedAt: at}},
        {Category: Graphics, PriceTomans: p(30_000_000), PriceSource: PriceDigikala, Digikala: &DigikalaQuote{FetchedAt: older}},
        {Category: Case, PriceTomans: p(4_200_000)},                  // "" counts as manual
        {Category: Memory, PriceTomans: p(0), PriceSource: PriceManual}, // zero is a price
        {Category: Power},                                             // unpriced: in neither
    })
    want := PriceBreakdown{ManualTomans: 4_200_000, ManualCount: 2, DigikalaTomans: 39_800_000, DigikalaCount: 2, OldestDigikalaAt: &older}
    // compare fields, OldestDigikalaAt by value
}

func TestValidateSelectionsRejectsUnknownPriceSource(t *testing.T) {
    err := ValidateSelections([]Selection{{Category: Case, CustomName: "x", PriceSource: "torob"}})
    // err != nil
}
```
Also extend an existing `ReviewSelections` test to assert `review.Prices.ManualCount`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/builder/ -run 'Breakdown|PriceSource' -v`
Expected: FAIL, `undefined: Breakdown`.

- [ ] **Step 3: Implement**

Put the types and `Breakdown` in `pricing.go`. A Digikala selection with `PriceTomans == nil` counts in neither bucket (it is unpriced, as `TotalTomans` already counts it). `ValidateSelections` accepts `""`, `manual`, `digikala`, and rejects `digikala` without a non-nil `Digikala` snapshot (resolve fills the snapshot before validation; see Task 5). `ReviewSelections` sets `Prices`. `Public()` copies `Prices`.

- [ ] **Step 4: Run the package tests**

Run: `go test ./internal/builder/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/builder
git commit -m "Add price sources and a manual/Digikala breakdown to reviews"
```

---

### Task 2: Pricing interface, refresh rule and quote tokens

**Files:**
- Create: `internal/pricing/pricing.go`, `internal/pricing/token.go`
- Test: `internal/pricing/pricing_test.go`

**Interfaces:**
- Consumes: `builder.DigikalaQuote` (Task 1).
- Produces:
  ```go
  type Product struct {
      ID int64; Title, URL, Image string
      PriceTomans *int64 // nil when not sellable
      InStock bool
  }
  type PriceSource interface {
      Search(ctx context.Context, query string) ([]Product, error)
      Product(ctx context.Context, id int64) (Product, error)
  }
  var ErrUnavailable = errors.New("price source unavailable") // network, block, bad response
  var ErrNotFound    = errors.New("product not found")
  // Refresh builds a new quote from a fetched product, keeping the previous
  // price and its time when the product has no sellable price now.
  func Refresh(previous *builder.DigikalaQuote, product Product, now time.Time) builder.DigikalaQuote
  // Gone marks a previously quoted product that Digikala no longer has.
  func Gone(previous builder.DigikalaQuote, now time.Time) builder.DigikalaQuote
  type Signer struct{ /* key []byte */ }
  func NewSigner(otpSecret string) Signer   // key = HMAC-SHA256(otpSecret, "digikala-quote-v1")
  func (s Signer) Sign(q builder.DigikalaQuote) string
  func (s Signer) Verify(token string) (builder.DigikalaQuote, error) // ErrInvalidQuote on any failure
  var ErrInvalidQuote = errors.New("invalid quote")
  ```

- [ ] **Step 1: Write the failing tests**

```go
func TestRefreshUsesNewPrice(t *testing.T) {
    now := time.Date(2026, 12, 6, 14, 5, 0, 0, time.UTC)
    q := Refresh(nil, Product{ID: 7, Title: "Ryzen 5 7600", URL: "https://www.digikala.com/product/dkp-7/", PriceTomans: ptr(9_800_000), InStock: true}, now)
    // q.ProductID == 7, *q.PriceTomans == 9_800_000, q.FetchedAt == now, q.CheckedAt == now, q.InStock
}

func TestRefreshKeepsLastPriceWhenUnavailable(t *testing.T) {
    then := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
    now := then.Add(120 * time.Hour)
    prev := &builder.DigikalaQuote{ProductID: 7, PriceTomans: ptr(9_500_000), FetchedAt: then, InStock: true, CheckedAt: then}
    q := Refresh(prev, Product{ID: 7, InStock: false}, now)
    // *q.PriceTomans == 9_500_000, q.FetchedAt == then, !q.InStock, q.CheckedAt == now
    g := Gone(*prev, now)
    // same assertions for g
}

func TestRefreshIgnoresPreviousForOtherProduct(t *testing.T) {
    // prev.ProductID 7, product ID 8 without price -> q.PriceTomans == nil
}

func TestSignerRoundTripAndTamper(t *testing.T) {
    s := NewSigner(strings.Repeat("x", 32))
    q := builder.DigikalaQuote{ProductID: 7, Title: "Ryzen", PriceTomans: ptr(1), FetchedAt: time.Unix(1, 0).UTC(), CheckedAt: time.Unix(1, 0).UTC()}
    got, err := s.Verify(s.Sign(q))  // err == nil, got equals q
    // flipping one byte of the payload part, or of the signature part -> ErrInvalidQuote
    // NewSigner(strings.Repeat("y", 32)).Verify(token) -> ErrInvalidQuote
    // Verify("") and Verify("a.b.c") -> ErrInvalidQuote
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/pricing/ -v`
Expected: FAIL (package does not exist).

- [ ] **Step 3: Implement**

Token format: `base64url(json(quote)) + "." + base64url(hmacSHA256(key, payload))`, compared with `hmac.Equal`. Cap token length at 4096 bytes before decoding.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/pricing/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/pricing
git commit -m "Add the price source interface, refresh rule and signed quotes"
```

---

### Task 3: Digikala client

**Files:**
- Create: `internal/digikala/client.go`, `internal/digikala/testdata/search.json`, `internal/digikala/testdata/product.json`, `internal/digikala/testdata/product_out_of_stock.json`
- Test: `internal/digikala/client_test.go`

**Interfaces:**
- Consumes: `pricing.Product`, `pricing.ErrUnavailable`, `pricing.ErrNotFound` (Task 2).
- Produces:
  ```go
  type Options struct {
      BaseURL  string        // e.g. https://api.digikala.com
      ProxyURL string        // optional
      Timeout  time.Duration // default 8s (under the server's 20s write timeout)
      CacheTTL time.Duration // default 2m
  }
  func New(o Options) (*Client, error)  // implements pricing.PriceSource
  func (c *Client) Search(ctx context.Context, query string) ([]pricing.Product, error) // at most 12 results
  func (c *Client) Product(ctx context.Context, id int64) (pricing.Product, error)
  ```

- [ ] **Step 1: Record fixtures**

From a machine that can reach Digikala (use an Iranian proxy if you get 403):
```bash
curl -s 'https://api.digikala.com/v1/search/?q=ryzen%205%207600&page=1' > internal/digikala/testdata/search.json
curl -s 'https://api.digikala.com/v2/product/<id-from-search>/' > internal/digikala/testdata/product.json
```
and one out-of-stock product as `product_out_of_stock.json`. Trim each file to the fields the mapping reads plus a little surrounding structure. Expected mapping, which you must confirm against the recordings: search `data.products[]`; product `data.product`; `id`; `title_fa` (fall back to `title_en`); `url.uri` (a path, prefix `https://www.digikala.com`); `images.main.url[0]`; price `default_variant.price.selling_price` in rials; sellable when `status == "marketable"` and the price is > 0. If you cannot reach Digikala, build the fixtures from this mapping and say so in the commit message.

- [ ] **Step 2: Write the failing tests** (against an `httptest.Server` serving the fixtures)

```go
func TestSearchMapsProductsAndConvertsRials(t *testing.T)   // first result: ID, Title, absolute URL, Image, PriceTomans == rials/10, InStock
func TestSearchSendsQueryAndCaches(t *testing.T)            // server sees q=..., second identical call within TTL makes no request
func TestProductWithoutPriceIsUnavailable(t *testing.T)     // out-of-stock fixture -> PriceTomans == nil, !InStock
func TestProductNotFound(t *testing.T)                      // 404 -> errors.Is(err, pricing.ErrNotFound)
func TestFailuresAreUnavailable(t *testing.T)               // 403, 500, invalid JSON, timeout (server sleeps > Timeout) -> errors.Is(err, pricing.ErrUnavailable)
func TestNewRejectsBadProxy(t *testing.T)                   // ProxyURL "ftp://x" -> error
func TestLive(t *testing.T)                                 // t.Skip unless DIGIKALA_LIVE=1; real search for "ryzen" returns ≥1 product with a price
```

- [ ] **Step 3: Run them to see them fail**

Run: `go test ./internal/digikala/ -v`
Expected: FAIL (package does not exist).

- [ ] **Step 4: Implement**

Use `http.Transport{Proxy: http.ProxyURL(...)}` when a proxy is set. Send `Accept: application/json` and a generic `User-Agent` (no user or project details). Limit response bodies with `io.LimitReader` (2 MiB). The cache is a mutex-guarded map keyed by `"s:"+query` or `"p:"+id`, storing results only (not errors), and pruned when it reaches 500 entries. Never log query strings together with client IPs.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/digikala/ -v`
Expected: PASS (TestLive skipped).

- [ ] **Step 6: Commit**

```bash
git add internal/digikala
git commit -m "Add a Digikala client for search and product prices"
```

---

### Task 4: Settings, migration and storage

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`
- Create: `internal/postgres/migrations/004_price_sources.sql`
- Modify: `internal/postgres/builds.go`, `internal/postgres/store_test.go`

**Interfaces:**
- Consumes: Task 1 types.
- Produces: `Config.DigikalaEnabled bool`, `Config.DigikalaBaseURL string`, `Config.DigikalaProxyURL string`. `SaveBuild`, `GetBuild`, `SharedBuild` round-trip `PriceSource` and `Digikala`; `ListBuilds` fills `Summary.Prices`.

- [ ] **Step 1: Write the failing tests**

```go
// config_test.go
func TestDigikalaSettings(t *testing.T) {
    // defaults: DigikalaEnabled true, DigikalaBaseURL "https://api.digikala.com", DigikalaProxyURL ""
    // DIGIKALA_ENABLED=false -> false; DIGIKALA_ENABLED=maybe -> error
    // DIGIKALA_BASE_URL=not-a-url or with a path/query -> error; trailing slash trimmed
    // DIGIKALA_PROXY_URL=http://10.0.0.1:3128 accepted; ftp://x -> error
}

// store_test.go (PostgreSQL)
func TestSaveBuildKeepsDigikalaSnapshot(t *testing.T) {
    // save one manual (case, 4_200_000) and one digikala selection
    //   (cpu, PriceTomans 9_800_000, PriceUpdatedAt = FetchedAt, Digikala{ProductID 7, ...})
    // GetBuild: cpu.PriceSource == "digikala", cpu.Digikala.ProductID == 7, *cpu.PriceTomans == 9_800_000,
    //   *cpu.PriceUpdatedAt == FetchedAt (not now); case.PriceSource == "manual"
    // ListBuilds()[0].Prices == {ManualTomans 4_200_000, ManualCount 1, DigikalaTomans 9_800_000, DigikalaCount 1, OldestDigikalaAt FetchedAt}
    // re-save with the cpu switched to a different catalog part and PriceSource "" -> source manual, Digikala nil, price nil
}
func TestExistingSelectionsMigrateToManual(t *testing.T) // a build saved without source reads back PriceSource "manual"
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/config/ && TEST_DATABASE_URL=... go test ./internal/postgres/ -run 'Digikala|Migrate' -v`
Expected: FAIL.

- [ ] **Step 3: Write the migration**

```sql
ALTER TABLE build_selections
    ADD COLUMN price_source text NOT NULL DEFAULT 'manual' CHECK (price_source IN ('manual','digikala')),
    ADD COLUMN digikala jsonb,
    ADD CONSTRAINT build_selections_digikala_snapshot CHECK ((price_source = 'digikala') = (digikala IS NOT NULL));
```

- [ ] **Step 4: Implement config and store changes**

- `config.Read` parses the three settings with the same validation style as `PUBLIC_ORIGIN`.
- `SaveBuild`: for `PriceSource == digikala`, insert `price_tomans = Digikala.PriceTomans`, `price_updated_at = FetchedAt` (or NULL when the price is nil), `price_source`, and `digikala`. Skip the manual carry-over branch for these rows. Manual rows behave as today, with `price_source = 'manual'` and `digikala = NULL`.
- `buildQuery` adds `'priceSource', s.price_source, 'digikala', s.digikala` to the object.
- `ListBuilds` adds `FILTER (WHERE price_source=...)` sums, counts and `min(price_updated_at) FILTER (WHERE price_source='digikala' AND price_tomans IS NOT NULL)`.
- `scanBuild` sets `build.Prices` from the review.

- [ ] **Step 5: Run the tests**

Run: `go test ./internal/config/ && TEST_DATABASE_URL=... go test ./internal/postgres/ -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/config internal/postgres
git commit -m "Store price sources and Digikala snapshots per build selection"
```

---

### Task 5: HTTP endpoints, token-aware resolve, wiring

**Files:**
- Create: `internal/httpapp/prices.go`, `internal/httpapp/ratelimit.go`, `internal/httpapp/prices_test.go`
- Modify: `internal/httpapp/builds.go`, `internal/httpapp/builds_test.go`, `internal/httpapp/router.go`, `internal/httpapp/router_test.go`, `cmd/shop-assist/main.go`, and the MCP compatibility tool if it decodes `builder.Selection` (clear `PriceSource`, `Digikala`, `DigikalaToken`)

**Interfaces:**
- Consumes: `pricing.PriceSource`, `pricing.Signer`, `pricing.Refresh`, `pricing.Gone` (Task 2); `digikala.New` (Task 3); config fields (Task 4).
- Produces:
  ```go
  // source == nil means Digikala is disabled.
  func RegisterPrices(mux *http.ServeMux, source pricing.PriceSource, signer pricing.Signer, origin string)
  func RegisterBuilds(mux *http.ServeMux, db *postgres.Store, service *auth.Service, signer pricing.Signer, origin string, secure bool)
  ```
  HTTP:
  - `GET  /api/features` → `{"digikala": bool}`
  - `GET  /api/prices/digikala/search?q=` → `{"products":[{quote, token}]}`. Each result is `pricing.Refresh(nil, product, now)` plus its signed token, so the picker can use a result directly.
  - `POST /api/prices/digikala/quote` (same-origin `mutation`), body `{"items":[{"productId":7,"previous":"<token>"}]}` (1 to 10 items) → `{"quotes":[{quote, token}], "failed":[productIds]}`
  - Errors: `invalid_query` 400, `invalid_quote` 400, `digikala_unavailable` 502, `digikala_disabled` 503, `rate_limited` 429.

- [ ] **Step 1: Write the failing tests** (use a fake `pricing.PriceSource` in the test file)

```go
func TestSearchValidatesQuery(t *testing.T)            // q="" or only spaces -> 400 invalid_query, fake not called; q="  رایزن ۵  ۷۶۰۰ " reaches fake as "رایزن 5 7600"; q longer than 100 runes -> 400
func TestSearchReturnsSignedQuotes(t *testing.T)      // token verifies to the returned quote
func TestQuoteRefreshesWithPrevious(t *testing.T)     // fake returns no price for 7 + previous token with 9_500_000 -> quote keeps 9_500_000, inStock false
func TestQuoteReportsPartialFailures(t *testing.T)    // ids 7 (ok), 8 (ErrUnavailable), 9 (ErrNotFound with previous) -> quotes for 7 and Gone(9), failed [8]
func TestQuoteRejectsMismatchedPrevious(t *testing.T) // previous token for product 8 sent with productId 7 -> 400 invalid_quote
func TestPricesDisabled(t *testing.T)                 // source nil: /api/features {"digikala":false}; search and quote -> 503 digikala_disabled
func TestPricesRateLimited(t *testing.T)              // 31st search within a minute from one IP -> 429; another IP still 200
func TestPricesUnavailable(t *testing.T)              // fake search ErrUnavailable -> 502 digikala_unavailable
// builds_test.go
func TestResolveRejectsForgedDigikalaPrice(t *testing.T) // POST /api/compatibility with priceSource digikala + digikala object + priceTomans, no token -> 400 invalid_quote; same with tampered token -> 400
func TestDigikalaPriceSavesFromToken(t *testing.T)       // save with a valid token and a client priceTomans of 1 -> stored price is the quote's, priceUpdatedAt == quote.FetchedAt; GET returns a digikalaToken that verifies; review.prices.digikalaCount == 1
func TestDigikalaSnapshotSavesWhenDisabled(t *testing.T) // RegisterPrices with nil source; saving a valid token still works
// router_test.go: CSP img-src contains https://dkstatics-public.digikala.com
```

- [ ] **Step 2: Run them to see them fail**

Run: `TEST_DATABASE_URL=... go test ./internal/httpapp/ -v`
Expected: FAIL (undefined `RegisterPrices`; `RegisterBuilds` arity).

- [ ] **Step 3: Implement**

- `ratelimit.go`: `type limiter` with `newLimiter(limit int, window time.Duration)` and `allow(key string) bool`, using a fixed window per key, mutex-guarded, pruning stale keys on access. Search allows 30 per minute per IP; quote allows 20 per minute per IP. The key is the host part of `r.RemoteAddr`, which `WithTrustedProxies` has already set.
- Query normalization uses Persian/Arabic → Latin digits (port `latinDigits` from `draft.ts` to Go in `prices.go`) and collapses whitespace.
- `resolve(...)` gains the signer. For each input, always clear `Digikala`. If `PriceSource == digikala`, verify `DigikalaToken` and set `Digikala`, `PriceTomans = quote.PriceTomans`, and `PriceUpdatedAt = &quote.FetchedAt` (nil when the price is nil). On failure return 400 `invalid_quote`. Otherwise set `PriceSource = manual` and clear `DigikalaToken`. This runs before `ValidateSelections`.
- `get`, `save` and `shared` responses sign each Digikala selection's snapshot into `DigikalaToken`, so drafts and copies can be saved again. `ListBuilds` stays unchanged.
- In `router.go`, add `https://dkstatics-public.digikala.com` to `img-src`.
- `main.go`: `signer := pricing.NewSigner(cfg.OTPSecret)`. If `cfg.DigikalaEnabled`, build `digikala.New(...)`; otherwise pass a nil source. Pass the signer to `RegisterBuilds` and `RegisterPrices`.
- Update existing `RegisterBuilds` calls in tests.

- [ ] **Step 4: Run all Go tests**

Run: `TEST_DATABASE_URL=... go test -race ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal cmd/shop-assist
git commit -m "Serve Digikala search and quotes and price selections from signed quotes"
```

---

### Task 6: Frontend data layer and copy

**Files:**
- Modify: `web/src/lib/api.ts`, `web/src/lib/draft.ts`, `web/src/i18n/locales/en.json`, `web/src/i18n/locales/fa.json`

**Interfaces:**
- Consumes: the HTTP contract in Task 5.
- Produces:
  ```ts
  export type PriceSource = 'manual' | 'digikala'
  export type DigikalaQuote = { productId: number; title: string; url: string; image?: string; priceTomans: number | null; fetchedAt: string; inStock: boolean; checkedAt: string }
  export type SignedQuote = { quote: DigikalaQuote; token: string }
  export type PriceBreakdown = { manualTomans: number; manualCount: number; digikalaTomans: number; digikalaCount: number; oldestDigikalaAt?: string }
  // Selection gains: priceSource?: PriceSource; digikala?: DigikalaQuote; digikalaToken?: string
  // Review and BuildSummary gain: prices: PriceBreakdown
  // errorCodes gains: 'invalid_query', 'invalid_quote', 'digikala_unavailable', 'digikala_disabled'
  api.features(signal?) => Promise<{ digikala: boolean }>
  api.digikalaSearch(query: string, signal?) => Promise<{ products: SignedQuote[] }>
  api.digikalaQuote(items: { productId: number; previous?: string }[]) => Promise<{ quotes: SignedQuote[]; failed: number[] }>
  // DraftPart gains: priceSource?: PriceSource; digikala?: SignedQuote
  export function withDigikalaPrice(part: DraftPart, signed: SignedQuote): DraftPart  // source digikala, price '' (server owns it)
  export function withManualPrice(part: DraftPart): DraftPart // source manual; price = last Digikala price if any, priceEdited true
  ```

- [ ] **Step 1: Implement types, calls and draft helpers**

- `toSelections` sends `priceSource: 'digikala', digikalaToken, priceTomans: null` for Digikala parts.
- `fromSelections` maps `digikala` + `digikalaToken` back into `DraftPart.digikala`.
- `resolvedParts` returns `price` from `digikala.quote.priceTomans` for Digikala parts.
- Bump the draft storage key to `shop-assist:draft:v3`, reading v2 as a fallback.
- Choosing a different part already builds a fresh `DraftPart` in `Builder.tsx`. Confirm that `setPart` never carries `priceSource` or `digikala` over (Review Focus 5).

- [ ] **Step 2: Add copy** in both locales: `builder.price.source`, `.manual`, `.digikala`, `.searchDigikala`, `.searchPlaceholder`, `.noResults`, `.pick`, `.update`, `.updateAll`, `.updating`, `.changeProduct`, `.fetchedAt`, `.enteredAt`, `.unavailable`, `.checkedAt`, `.outOfStock`, `.viewOnDigikala`, `.updateFailed` (with a count); `summary.digikalaSubtotal`, `.manualSubtotal`, `.oldestUpdate`; `errors.invalid_query`, `errors.invalid_quote`, `errors.digikala_unavailable` ("Digikala is unavailable. Try again or enter the price manually."), and `errors.digikala_disabled`.

- [ ] **Step 3: Verify**

Run: `npm run build --prefix web`
Expected: the i18n check, typecheck and Vite build pass. Fix every call site the type changes break.

- [ ] **Step 4: Commit**

```bash
git add web/src/lib web/src/i18n
git commit -m "Add Digikala quotes and price sources to the frontend data layer"
```

---

### Task 7: Builder, review, shared and profile UI

**Files:**
- Create: `web/src/pages/builder/DigikalaPicker.tsx`, `web/src/pages/builder/PriceBreakdown.tsx`
- Modify: `web/src/pages/builder/PartStep.tsx` (`PricePanel`), `web/src/pages/builder/ReviewStep.tsx`, `web/src/pages/builder/Summary.tsx`, `web/src/pages/Builder.tsx`, `web/src/pages/Shared.tsx`, `web/src/pages/Profile.tsx`, `web/src/styles/pages.css`

**Interfaces:**
- Consumes: Task 6 exports.
- Produces:
  ```tsx
  <DigikalaPicker open initialQuery={label} onPick={(q: SignedQuote) => void} onClose={() => void} />
  <PriceBreakdown prices={PriceBreakdown} missing={number} />   // shared by ReviewStep, Shared
  ```

- [ ] **Step 1: Implement**

- `Builder.tsx` loads `api.features()` with the catalog. When `digikala` is false, hide the source switch, the picker and Update, but keep showing existing Digikala lines.
- **PricePanel:** a two-option segmented control (Manual / Digikala). Manual keeps today's `AmountField`. Digikala shows "Search Digikala" before a pick. After a pick it shows a card with image, `<bdi>` title linked to `url` (`target="_blank" rel="noopener noreferrer"`), the price, "updated {time}", an unavailable badge with "checked {time}" when `!inStock`, and **Update** and **Change product** buttons.
- **DigikalaPicker** is a native `<dialog>` like the summary sheet. The search input is pre-filled with the part label, debounced 300 ms, and aborts the previous request. Results show image, title, price and stock. A result without a price is shown but cannot be picked. It covers loading, empty, error (with the server's message key) and rate-limited states.
- **Update** calls `api.digikalaQuote([{productId, previous: token}])` and replaces the part's `SignedQuote`. Any id in `failed` shows `updateFailed`.
- **ReviewStep:** Digikala rows show a read-only price, a source tag and Update. Add an **Update all Digikala prices** button (batches of 10). Show `<PriceBreakdown>` above the list using `review.prices`.
- **Summary** shows a "Digikala / manual" split line under the total when both counts are > 0.
- **Shared** shows the source tag and time per line, plus `<PriceBreakdown>`. When copying a shared build into a draft, keep the Digikala parts with their tokens; only strip manual `priceUpdatedAt`.
- **Profile** shows "Digikala: X · Manual: Y" from `build.prices`.

- [ ] **Step 2: Verify**

Run: `npm run build --prefix web`, then start the stack with `make docker-dev` and walk through the flow in the browser preview at 390 px and 1440 px, in fa and en. Do this once against real Digikala (`DIGIKALA_ENABLED=true`), and once with `DIGIKALA_BASE_URL` pointed at an unreachable host to see the unavailable message while manual pricing still works.
Expected: no console errors and no horizontal scroll.

- [ ] **Step 3: Commit**

```bash
git add web/src
git commit -m "Price parts from Digikala with update buttons and a split total"
```

---

### Task 8: Fake Digikala, end-to-end tests, docs

**Files:**
- Create: `cmd/fake-digikala/main.go`
- Modify: `compose.test.yaml`, `web/e2e/shop-assist.spec.ts`, `.env.example`, `docs/deployment.md`, `README.md`, `docs/mcp.md`

**Interfaces:**
- Consumes: the fixtures from Task 3 (`internal/digikala/testdata`).
- Produces: a `fake-digikala` Compose service on port 8081 serving `/v1/search/` and `/v2/product/{id}/` from the fixtures. Product id `999` returns 500, so the e2e suite can test failures.

- [ ] **Step 1: Implement the fake server and Compose wiring**

`go run ./cmd/fake-digikala -addr :8081 -data internal/digikala/testdata`. In `compose.test.yaml`, add a `fake-digikala` service (golang image, source mounted read-only), and give the app `DIGIKALA_BASE_URL: http://fake-digikala:8081`. The runtime Dockerfile does not build this command.

- [ ] **Step 2: Write the e2e test**

```ts
test('price a part from Digikala, update it and see the split total', async ({ page }) => {
  // start an empty build, pick a CPU, switch its price source to Digikala
  // the search dialog opens pre-filled with the CPU name; pick the first result
  // the price card shows the fixture's tomans and an "updated" time
  // give the case a manual price, go to review:
  //   Digikala subtotal and Manual subtotal are visible with the expected amounts; total = sum
  // click "Update all Digikala prices" -> still the same amounts, no error
  // switch the CPU to Manual -> the amount field holds the Digikala price
  // change the CPU to another catalog part -> no price, no Digikala card (Review Focus 5)
  // sign in, save; reload the build from the profile -> Digikala line and its time survive
})
```

- [ ] **Step 3: Run it**

Run: `make docker-test`
Expected: Go, frontend and Playwright suites all pass.

- [ ] **Step 4: Document**

- `.env.example` and the `docs/deployment.md` settings table (Persian, matching the existing table): add the three `DIGIKALA_*` settings. Note that the quote key is derived from `OTP_SECRET`, so rotating `OTP_SECRET` invalidates unsaved Digikala drafts (saved builds keep their prices).
- Warn that Digikala's API is unofficial and may need an Iranian exit proxy.
- `README.md`: a short feature line.
- `docs/mcp.md`: update the Digikala paragraph. Prices can now come from Digikala in the web app; MCP is unchanged.

- [ ] **Step 5: Commit**

```bash
git add cmd/fake-digikala compose.test.yaml web/e2e .env.example docs README.md
git commit -m "Test Digikala pricing end to end and document its settings"
```
