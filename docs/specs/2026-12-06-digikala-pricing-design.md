# Digikala pricing

## Intent
Prices in Shop Assist are typed by hand today, so totals go stale and take effort.
Users should be able to price each part from a matching Digikala product, refresh that
price with one click, and still type a price by hand when they prefer. The final total
must say which part of it came from Digikala and which was entered manually, and how
fresh each figure is.

This is project 1 of 3 in making the builder smarter. Project 2 uses an OpenAI model to
read specifications of Digikala products that are not in the catalog. Project 3 adds an
AI needs interview that suggests a build from the catalog, with Digikala alternatives
per part. Both build on the Digikala client defined here.

## Goals
- Every selected part has a price source: **manual** or **digikala**.
- Digikala: the user opens a search pre-filled with the part's name (manufacturer and
  model, or the custom name), sees results with title, image, price and stock, and picks
  one. The build stores the Digikala product id, product link, title, price in tomans and
  the fetch time.
- The price taken is the one the product page shows by default (Digikala's default
  seller offer), not the cheapest seller.
- **Update** on a Digikala-priced part re-fetches that product only. The review step has
  **Update all Digikala prices**.
- A product that is out of stock or gone keeps its last price, is marked
  "unavailable on Digikala", and offers picking another product.
- Switching a part from Digikala to manual pre-fills the last Digikala price as an
  editable manual price. Switching from manual to Digikala opens the search.
- Changing the selected part clears its price and source, as today.
- The review step shows the total split into a Digikala subtotal (part count, oldest
  fetch time) and a manual subtotal (part count), each line with its own price and time
  (fetch time for Digikala, last manual edit for manual), plus the number of unpriced parts.
- Shared builds and the profile list show the same sources and times, read-only.
- Bilingual (fa/en), RTL-safe, consistent with the existing builder design.

## Non-goals
- No price history, no automatic or scheduled refresh.
- No shared catalog-to-Digikala mapping: matches live inside each build.
- No other shops (Torob, Emalls); the interface leaves room for them later.
- No AI in this project.
- No MCP tool changes beyond reporting the new price source fields if the existing
  build tools already return selections.

## Anti-goals
- A "Digikala" label on a price the server did not fetch from Digikala.
- The builder becoming unusable when Digikala is slow, blocked or changes its API.
  Manual pricing must always work.

## Constraints
- Shop Assist is commercial. The `digikala-mcp` server (PolyForm Noncommercial) is not
  used, and none of its code is copied. We write our own client.
- Digikala has no official public API. The client calls the public JSON endpoints the
  digikala.com web app uses (`api.digikala.com`). These can change or block us without
  notice.
- Digikala may block foreign server IPs, and OpenAI (projects 2 and 3) blocks Iran. The
  client must take a configurable base URL and an optional outbound HTTP proxy, separate
  from any OpenAI settings.
- The API returns prices in rials. Store and show tomans (rials / 10).
- Keep the single Go image. No new runtime processes.

## Approaches
- **Own Go client behind a `PriceSource` interface (chosen).** Small surface: search,
  product details, re-price. No licence cost, fits the single Go image, and other shops
  can be added behind the same interface.
- `digikala-mcp` as a sidecar. Rejected: noncommercial licence, adds Python and a second
  process to the image, and it calls the same undocumented API anyway.
- The last MIT release of `digikala-mcp` (before 0.6.2). Rejected: frozen, misses fixes
  to an API that changes, and still needs Python.

## Design decisions
- **Server is the source of Digikala prices, and each build keeps its own snapshot.**
  The quote endpoint returns the quote (product id, title, link, image, price in tomans,
  in-stock flag, fetched-at) together with a server-signed token (HMAC with a server
  secret over those fields). The browser stores the quote and token in the draft, and
  sends the token, not a price, for a `digikala` selection on review and save. The server
  verifies the token and takes price, time and product from it; a missing or invalid
  token is rejected. A saved selection stores its own snapshot of the quote, so one
  user's Update never changes another build, and a build's figure changes only when its
  owner picks or updates. Guests use the same tokens in their local draft. No shared
  quotes table. *(Builder-check call: replaces the earlier global quotes table, which
  would have let any refresh change every build using that product.)*
- **Unavailable products.** When a refresh finds the product out of stock or gone, the
  quote keeps the last price and the time that price was fetched, adds "unavailable"
  and the time it was checked, and still counts in the Digikala subtotal. The subtotal's
  "oldest update" uses price fetch times. The line offers picking another product.
- **API:** search (`GET /api/prices/digikala/search?q=`) and quote
  (`POST /api/prices/digikala/quote` with one or more product ids, used by pick, Update
  and Update all). Both work for guests, so guests keep their unsaved draft workflow.
- **Rate limits** on both endpoints, per client IP, in line with existing limits.
  A short in-memory cache in the client avoids repeat calls for the same query or product.
- **Failure:** timeouts, blocks and unexpected responses return a stable error code that
  the UI shows as "Digikala unavailable, try again or enter the price manually". The last
  stored quote stays in place.
- **Data model:** selections gain a price source (`manual` default, `digikala`) and the
  Digikala snapshot fields (product id, title, link, fetched-at, in-stock, checked-at);
  existing rows migrate to `manual`. Review and summary responses gain the subtotal split.
  A versioned migration adds the columns.
- **Configuration:** `DIGIKALA_BASE_URL` (default the public API), `DIGIKALA_PROXY_URL`
  (optional), the quote-signing secret, and a switch to disable Digikala entirely. When
  disabled, new Digikala picks and Update are hidden and their endpoints return a
  "disabled" error; parts already priced from Digikala keep their signed snapshot, still
  labelled Digikala, read-only, and still save. Document the settings with the others.
- **Other builder calls:** Digikala product images need the CSP `img-src` widened to the
  Digikala image host (or proxied); selections sent through MCP are always manual; the
  profile list shows the subtotal split only; "Update all" updates what it can and reports
  the parts that failed.
- **Tests:** the client is tested against recorded responses (no live calls in CI), with
  an opt-in live test. HTTP handler tests cover guest access, rate limits, failures and
  that a client-sent price is ignored for Digikala selections. Playwright covers pick,
  Update, switching sources and the split total, using a stubbed Digikala.

## Left to the builder
- Exact Digikala endpoints and response mapping, including which field is the default
  offer price and how stock is read.
- Search result count, debounce and layout of the search sheet; copy and icons.
- Cache durations and rate-limit numbers.
- Whether quotes older than some age are shown as "stale" (a visual hint only).
