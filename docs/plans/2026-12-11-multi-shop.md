# Multi-shop plan (Digikala + Technolife)

Spec: `docs/specs/2026-12-11-multi-shop-design.md`. Read its "Go design", "Storage", "Prices and builds", "Interview" and "Web" sections. Scope now: Digikala + Technolife only.

## Rules for every task

- Use graphify first (`graphify def/callers/outline/importers`, `graphify query`), read only the lines it points to. Run `graphify update .` after changing code.
- Prefix noisy commands with `rtk` (`rtk go test ./...`, `rtk git diff`). Quiet reporters only.
- Old data does not matter: drop and recreate, never write data-preserving SQL or compatibility shims. Remove dead Digikala-only code instead of keeping it.
- No new column, table, CHECK value, env var or TS union member per shop. A shop is a registry code string.
- Never touch `.env` or put keys anywhere. Do not commit, push or switch branches.
- Done means: `go build ./... && go vet ./...` pass, Go unit tests of touched packages that do not need PostgreSQL pass, `npm run build --prefix web` passes when web changed. Do not run the Docker PostgreSQL suite.
- Final report: under 150 words: what changed, anything left undone, anything that deviates from this plan.

## Task A: shop-qualified refs, registry, storage (Digikala only still works)

1. `internal/shop`: `type Ref struct{ Shop, ID string }` with `String()` = `shop:id`, `ParseRef`, JSON as that string. `Listing` (spec fields; replaces `pricing.Product`, with `Ref` instead of `ID int64`). `Client` interface (`Code`, `Search`, `Listing`, `Specs`). `Registry`: holds clients by code; `Search` fans out in parallel, per-shop timeout 8 s, returns listings plus the shop codes that failed; `Listing`/`Specs` route by `Ref.Shop`. Registry implements what `pricing.PriceSource`/`SpecSource` were used for; delete those interfaces or make them take `Ref`.
2. Move `internal/digikala` to `internal/shop/digikala`, implementing `Client` (ID = decimal product id as text). Keep its tests passing.
3. Config: `SHOPS` (default `digikala`), `SHOP_<CODE>_BASE_URL`, `SHOP_<CODE>_PROXY_URL`, read generically for each listed code. Remove `DIGIKALA_*` (config, `.env.example`, `compose*.yaml`, README). `main.go` builds clients from a small `map[string]func(Options)(shop.Client,error)` factory.
4. Replace `productID int64` with `shop.Ref` through `pricing`, `specread`, `interview`, `httpapp`, `postgres`, `specverify`, `cmd/fake-digikala`. Let the compiler drive it.
5. Migration `012_shops.sql`: drop `digikala_parts` and Digikala/legacy-catalog leftovers (including `catalog.digikala_product_id` uses and the legacy/learned catalog paths in `postgres/catalog.go` that depend on them); `TRUNCATE` builds, selections and interview tables; create `parts` and `offers` exactly as the spec's Storage section; change `build_selections` (drop `digikala`, `price_source` and its CHECK; add `part_id`, `offer jsonb`).
6. Store: spec reads are saved on the part; `CachedSpecRead(ref, category)` finds the offer's part. `ObserveProducts` upserts an offer and, for a new listing, creates its own part (`model_key` NULL for now). Keep `gpu_chip_power`.
7. `builder`: `DigikalaQuote` → `Offer{Shop, ListingID, Title, URL, Image, PriceTomans, InStock, FetchedAt, CheckedAt}`; `Selection` gets `PartID int64`, `Offer *Offer`, `OfferToken`; remove `PriceSource`, `Digikala`, `DigikalaToken`, `CatalogID/CatalogName` if only legacy-catalog used them. Manual price = `Offer == nil`. `PriceBreakdown{ManualTomans, ManualCount, Shops map[string]ShopTotal{Tomans, Count, OldestAt}}`. Token signer signs shop + listing id + price + time.
8. HTTP JSON uses the new names (`offer`, `offerToken`, `partId`, `ref`). Rename Digikala-named routes/handlers to shop-neutral ones (e.g. `/api/specs/digikala` → `/api/specs`). Update `web/src/lib/api.ts` types and the minimum web code needed to compile; UI polish is Task C.

## Task B: matching, grouped search, Technolife client

1. `internal/partkey`: `Key(category, brand, titleEn, title string) string` (empty when no confident maker model): lower case, Latin model text only, drop spaces/punctuation, drop noise words (category words fa/en, "original", "اورجینال", colours). `Conflict(a, b builder.Specs) bool`: true when a shared key field differs (memory size/capacity, wattage, socket, memory type, generation, form factor). Table tests with real titles: the same RTX 4060 Ti card from Digikala and Technolife → same key; 8 GB vs 16 GB → different.
2. Store matching: on observe and after a spec read, compute the key; if a part with `(category, key)` exists and `Conflict` is false, attach the offer to it (delete the now-empty own part); if it conflicts, store the key with the differing value appended. A part read once keeps its specs; a later listing joining it skips the AI read (`CachedSpecRead` already finds the part).
3. AI spec read: add `makerModel` to what the model returns when Go could not build a key; feed it to `partkey.Key`.
4. Search API returns parts: `[{partId, category, title, titleEn, specs?, offers:[{ref, shop, title, url, image, priceTomans, inStock}], cheapestTomans}]`, offers sorted by price, plus `failedShops`.
5. `internal/shop/technolife` client (base URL default `https://www.technolife.com`, Persian titles, prices in Tomans):
   - Search: GET `/product/list/search?keywords=<q>`; parse `<script id="__NEXT_DATA__">`; find in `props.pageProps.dehydratedState.queries` the query whose `queryKey[0]=="search"`; `state.data.pages[0].results[]`: `code` (`TLP-43395` → ID `43395`), `name`, `discounted_price` (fallback `normal_price`), `available` (>0 = in stock), `image` (relative → absolute on base URL). URL: `/product-<id>`.
   - Listing/Specs: GET `/product-<id>`; query with `get_product_page`: `product_info` (title, English title if present), `seller_items_component[].seller_items[]` (cheapest in-stock seller price), `configurations_component[] {title, info[{item,value}]}` → `ProductSpecs` rows (Group=title, Title=item, Value=value trimmed).
   - Same fetch helper behaviour as Digikala (cache, proxy, Retry-After, rate limit). Put shared bits in `internal/shop/page`.
   - Testdata: save trimmed `__NEXT_DATA__` JSON (only the needed queries) from live pages: `curl -sSL -A "Mozilla/5.0" "https://www.technolife.com/product/list/search?keywords=rtx%204060"` and `.../product-43395`. Parser tests on them; a live test behind `SHOP_LIVE=1`.
   - Register `technolife` in the factory; CSP `img-src` gets each enabled client's image host (add `ImageHosts() []string` to `Client`).

## Task C: web and interview on parts and offers

1. Web: `DigikalaPicker.tsx` → `ShopPicker.tsx` listing parts with one offer row per shop (shop name, price, stock, link; cheapest marked). Selection/Review show the shop and a "cheaper at <shop>" hint with a switch button when refresh reports a cheaper in-stock offer of the same part (backend: refresh returns `cheaper:{ref, shop, priceTomans}` from stored offers). `PriceBreakdown` lists a total per shop. Shop names in i18n `shops.<code>` (fa/en). Rename remaining Digikala wording to shop-neutral where it describes any shop. `draft.ts` follows the new types.
2. Interview: candidates are parts (id `p:<partId>`), price = cheapest in-stock offer; the agent `search` tool returns parts with offers; Go chooses the cheapest in-stock offer for each pick; failed shops reported as unavailable. Error texts shop-neutral. Compatibility stays in Go.

## Task D: fake shops and Playwright

1. `cmd/fake-digikala` → `cmd/fake-shops`: also serves Technolife-shaped search and product pages (`__NEXT_DATA__`) under its own base URL/port path, from fixtures. Include one GPU sold by both shops at different prices, and one only at Technolife. Update `compose.test.yaml`, Makefile, launch config.
2. Update `web/e2e` specs for the new UI and add: one part shows offers from both shops and the cheaper is marked; Technolife down → Digikala results still show; build total splits by shop; refresh shows "cheaper at" and switching works; interview still completes.
3. Run `make docker-test` (or `npm run test:e2e --prefix web` against the compose stack) with `--reporter=line`, fix failures until green.
