# Home appliances

Date: 2026-12-25. The second live vertical, at `/appliances`.

## What a visitor gets

1. Pick one of 8 appliances, then the size that suits the home (a vacuum cleaner is picked by sort). Household sizes and room areas are rules of thumb and are worded so.
2. See each model **once**, with every shop's price, the cheapest first. A shop that was searched and does not have the model is named.
3. Filter by price, brand and stock. Everything is in the address, so a list can be shared.
4. Keep up to 4 models (in this browser) and compare them side by side: live prices, the shops' specs, and whether each fits the space at home. The comparison's address opens it for anyone.

## Decisions

- **Nothing is stored and no AI is asked.** `internal/appliance` reads the shops live. Rows in `parts` would mix with the PC catalog and its background sweep.
- **Same model = same maker and same model code** (`Kind.Same`). Codes shorter than 4 characters also need the same size; television series need the same inches. A colour letter at the end of a white-goods code is ignored. When unsure, two cards are shown: a missed pair is only untidy, a wrong one compares prices of different products.
- **A title must start with the appliance's name** (`Kind.Is`), which leaves out filters, hoses and stands.
- **An unknown size is said, never guessed.** Such products stay in the list with a label, and the space check answers "size not known". Lengths over 250 cm in a shop's table count as unknown.
- **The list does not wait for the whole comparison.** Models are looked up in the other shops for 2.5 s; then the reply says `comparing` and the page asks again (3 times at most), joining offers in place. The PC part search uses the same flag and merging (`web/src/lib/results.ts`).

## API

- `GET /api/appliances/search?kind=&choice=&q=&page=` → `{products, failedShops, hasMore?, comparing?}`
- `GET /api/appliances/compare?kind=&ref=&ref=` (1–4 refs) → `{items, failed}`

Both allow 40 requests a minute per address. A new appliance is an entry in `internal/appliance/kinds.go`, one in `web/src/pages/appliances/kinds.ts` and its copy in both locale files. A new shop needs nothing here.

## Left out

Saving comparisons to an account, price history and alerts, and buying advice from the AI.
