# Multi-shop parts and prices

Date: 2026-12-11. Owner decisions in this session:

- One part, many offers (approach B). A part is a real product (one GPU model). Each shop listing of it is an offer with its own price, stock and link. The point is cheapest-shop comparison.
- Generic: adding a shop adds a Go client and a config entry, never a column, table or CHECK value.
- First shops: Digikala (existing), Technolife, Rightech, Exo.
- **Scope now (owner, 2026-12-11): Digikala + Technolife only.** Rightech and Exo come later on the same design; their probe notes stay below for then.
- Existing data does not matter. Migrations drop and recreate; nothing is migrated.

## What each shop gives us (probed 2026-12-11)

| Shop | Site | Search | Product page | IDs | Notes |
|---|---|---|---|---|---|
| Digikala | api.digikala.com | JSON API (existing client) | JSON API, spec table | numeric | unchanged |
| Technolife | technolife.ir → www.technolife.com (Next.js) | `/product/list/search?keywords=…`: `__NEXT_DATA__` query `search_page_results` → `results[]` with `code` (`TLP-43395`), `name`, `normal_price`, `discounted_price`, `available`, `image` | `/product-43395`: `__NEXT_DATA__` `get_product_page` → `product_info`, `seller_items_component` (sellers and prices), `configurations_component` (spec groups: `title`, `info[{item,value}]`) | `TLP-<n>` | prices shown in Tomans; several sellers per product: the offer takes the cheapest in-stock seller |
| Rightech | rightech.ir (Next.js app router) | `/search/?q=…`: server-rendered cards linking `/product/rt<n>/<slug>/` | JSON-LD `Product` with `name`, `alternateName` (English), `brand`, `sku`; HTML spec table (group, label, value) | `rt<n>` | the price is in the page HTML, not in JSON-LD; its selector is fixed while building the client |
| Exo | exo.ir (OpenCart) | `/index.php?route=product/search&search=…`: HTML, links `/product/<slug>` | JSON-LD `Product` (`name`, `brand`, maybe `offers`); `product_id` in the page; "مشخصات فنی" tab HTML | slug, numeric `product_id` | confirm price and stock fields while building the client |

We read the same pages a browser loads, parse embedded JSON first and fall back to HTML. We write our own clients and copy no other project's code. Before launch, check each shop's terms on automated access (Shop Assist is commercial).

## Go design

### Shop interface and registry

```go
package shop

type Listing struct {
    Shop        string // registry code: "digikala", "technolife", ...
    ID          string // the shop's own id, as text
    Title       string // Persian title
    TitleEn     string // English title when the shop has one
    Brand       string
    URL, Image  string
    PriceTomans *int64 // nil: not sellable now
    InStock     bool
}

type Client interface {
    Code() string
    Search(ctx context.Context, query string) ([]Listing, error)
    Listing(ctx context.Context, id string) (Listing, error) // live price/stock
    Specs(ctx context.Context, id string) (pricing.ProductSpecs, error)
}
```

- `internal/shop/digikala`, `internal/shop/technolife`, `internal/shop/rightech`, `internal/shop/exo`, each one `Client`. The Digikala client moves here unchanged inside.
- Shared helpers in `internal/shop/page`: fetch with base URL, proxy, cache, Retry-After back-off and a per-shop rate limit; JSON-LD and `__NEXT_DATA__` extraction; Persian/Arabic digit and price parsing; HTML spec-table reading.
- `shop.Registry` holds the enabled clients. `Search` fans out to all shops at once, each with its own timeout (8 s), and returns what arrived. One shop failing never fails the search; the result says which shops answered.
- Config is generic: `SHOPS=digikala,technolife`, then `SHOP_<CODE>_BASE_URL` and `SHOP_<CODE>_PROXY_URL` (optional). The old `DIGIKALA_*` variables go away. A new shop needs no new config field.

### Matching listings to parts

This is the hard part. The rule is: a wrong merge (showing one product's price for another) is worse than a missed merge (the same product shown twice).

1. Every listing gets a **model key**: category + brand + normalized maker model name. For example `gpu|msi|geforcertx4060tigamingxslim16g`.
   - The Go spec parser extracts it from the English title when it can (`TitleEn`, JSON-LD `alternateName`, Latin text in the Persian title).
   - Otherwise the AI spec read, which already runs on new listings, returns `makerModel` as one more field.
   - Normalization is Go: lower case, drop spaces and punctuation, drop shop noise words ("graphics card", "کارت گرافیک", "اورجینال", colour words).
2. Same category + brand + model key → same part, **unless** a key spec they both have differs (memory size, capacity, wattage, socket, generation). Then they stay separate parts, and the key gets the differing value appended.
3. No model key → the listing is a part of its own until a later read finds one.
4. Specs belong to the part. A part's specs are read once, from its first listing with a usable table; later listings of the same part skip the AI read. This lowers AI cost as shops are added.

Matching is deterministic Go code, with unit tests built from real titles of the four shops.

### Storage (migration 012)

Drop `digikala_parts`, the old price columns on `build_selections` and the retired catalog leftovers; truncate builds and interview state. Keep `gpu_chip_power` (keyed by chip, shop-free).

```sql
CREATE TABLE parts (
    id            bigserial PRIMARY KEY,
    category      text NOT NULL,
    brand         text NOT NULL DEFAULT '',
    model_key     text,                      -- NULL: not matched yet
    title         text NOT NULL,
    title_en      text NOT NULL DEFAULT '',
    specs         jsonb NOT NULL DEFAULT '{}',
    field_sources jsonb NOT NULL DEFAULT '{}',
    source_url    text NOT NULL DEFAULT '',
    -- the existing read bookkeeping, unchanged in meaning:
    model text NOT NULL DEFAULT '', parser_version int NOT NULL DEFAULT 0,
    read_at timestamptz, table_read_at timestamptz,
    web_miss_at timestamptz, web_miss_key text NOT NULL DEFAULT '',
    verified_at timestamptz,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    seen_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (category, model_key)
);

CREATE TABLE offers (
    shop         text NOT NULL CHECK (shop ~ '^[a-z0-9-]{2,32}$'),
    listing_id   text NOT NULL,
    part_id      bigint NOT NULL REFERENCES parts ON DELETE CASCADE,
    title        text NOT NULL,
    url          text NOT NULL,
    image        text NOT NULL DEFAULT '',
    price_tomans bigint,                     -- NULL: not sellable
    in_stock     boolean NOT NULL,
    fetched_at   timestamptz,                -- when price_tomans was read
    checked_at   timestamptz NOT NULL,
    PRIMARY KEY (shop, listing_id)
);
CREATE INDEX offers_part ON offers (part_id, price_tomans);

ALTER TABLE build_selections
    DROP COLUMN digikala,
    DROP COLUMN price_source,  -- and its CHECK
    ADD COLUMN part_id bigint REFERENCES parts ON DELETE SET NULL,
    ADD COLUMN offer jsonb;     -- snapshot {shop, listingId, title, url, image, priceTomans, inStock, fetchedAt, checkedAt}; NULL = manual price
```

`shop` is plain text checked against the Go registry, so a new shop changes no schema.

### Prices and builds

- `builder.DigikalaQuote` becomes `builder.Offer` (with `Shop`). `PriceBreakdown` becomes `Manual` plus `ByShop map[string]ShopTotal`.
- A selection pins one offer (the one the user or the interview chose). Refresh updates that offer live. If another stored offer for the same part is now cheaper and in stock, the response carries `cheaper: {shop, priceTomans}` and the UI offers a switch. It never switches silently.
- Signed quote tokens (`pricing/token.go`) sign `shop + listingId + price + time`.

### Interview

- The `search` tool searches all shops through the registry and returns **parts**, each with its offers (shop, price, stock) and the cheapest in-stock price. The model picks parts; Go picks the cheapest in-stock offer for each picked part. Compatibility stays in Go.
- Search fan-out is parallel, so the 90 s deadline is unaffected. A shop that times out is reported to the model as unavailable, not as "no results".
- Stored specs are reused per part, as now.

## Web

- The part picker (`DigikalaPicker.tsx` → `ShopPicker.tsx`) lists parts, each with an offer row per shop: shop name, price, stock, link. Cheapest marked.
- Selections and Review show the chosen shop and the "cheaper at …" hint.
- `PriceBreakdown` lists a total per shop.
- Shop names come from one map in i18n (fa/en), keyed by shop code.
- CSP `img-src` gets each enabled shop's image hosts, from the registry.

## Testing

Per CLAUDE.md, the final check is Playwright. Go unit tests cover parsers and matching.

- `cmd/fake-digikala` becomes `cmd/fake-shops`: one server that serves Digikala-, Technolife-, Rightech- and Exo-shaped pages from fixtures saved from the real sites, each shop under its own base URL.
- Parser tests per shop on saved pages in `internal/shop/<code>/testdata`, plus a live test per shop behind `SHOP_LIVE=1`.
- Matching tests on real titles: same GPU from 3 shops → one part; 8 GB vs 16 GB of the same card → two parts.
- Playwright: a search shows one part with offers from several shops and picks the cheapest; one shop down still gives results; the build total splits by shop; refresh shows "cheaper at".

## Phases

1. Schema 012, `shop` package and registry, Digikala moved behind it; the app works as today with one shop.
2. Model key extraction and matching; part and offer store; picker and breakdown for many shops.
3. Technolife client.
4. Interview on parts and offers.
5. fake-shops and Playwright tests.
6. Later: Rightech and Exo clients.

## Open points

- Each shop's terms on automated access.
- Rightech price location and Exo price/stock fields: settled while writing those clients, from saved pages.
- Technolife multi-seller: the offer uses the cheapest in-stock seller. A seller choice can come later if wanted.
