# Shop Assist

Shop Assist is a shopping assistant organised into verticals. PC assembly is the first one, and laptops, mobile phones and home appliances are announced as coming soon. In the PC vertical, a visitor picks parts in the order they go into the case. Each choice is checked against the rest of the build, and the total stays visible in tomans. Signing in with an Iranian mobile number is needed only to save, and saved builds can be shared as read-only links. The interface is bilingual, Persian (RTL) by default and English (LTR), and the same engine is available to AI assistants through an MCP server.

> شاپ اسیست دستیار خرید برای اسمبل کامپیوتر است. قطعه‌ها به ترتیب نصب انتخاب می‌شوند، سازگاری هر قطعه همان لحظه بررسی می‌شود و جمع هزینه به تومان نمایش داده می‌شود. رابط کاربری فارسی و انگلیسی است و همین موتور از طریق سرور MCP در دسترس دستیارهای هوش مصنوعی قرار دارد.

## What's in the box

- **Home page** (`/`) that introduces Shop Assist as a general shopping assistant, with a grid of verticals (PC assembly live, others marked "coming soon").
- **PC assembly page** (`/pc`) with an animated case, ready builds, an explanation of the checks, and a direct route into the builder.
- **Step-by-step builder**: start empty or from a ready build, then case → motherboard → CPU → cooler → memory → storage → graphics → power supply → review. Options that fit are listed first, and conflicts are grouped last. An animated SVG case fills in as parts are chosen, and conflicting parts pulse red. On phones the summary opens as a bottom sheet from a sticky total bar.
- **Saving as a guest** stays in the builder: after naming the build, the guest verifies their mobile number inline and the build saves straight away.
- **Five compatibility rules**: CPU socket, memory generation, case/motherboard size, cooler mount and power supply headroom. When data is missing, the result says so instead of guessing.
- **Budget and power**: an optional budget with a progress bar, plus a power estimate with a recommended PSU size.
- **Digikala prices**: each part's price can be typed in or picked from a Digikala search. The server signs the quote, so the browser cannot change it. Prices update individually or all at once, and the total is split into Digikala and entered prices with the time of each Digikala price. Digikala's API is unofficial and may need an Iranian exit proxy; see [docs/deployment.md](docs/deployment.md).
- **AI spec reading** (optional): for a custom part, "Find on Digikala" picks a product and the server reads its spec table with an OpenAI-compatible model. Values it read are marked ✨ for the user to check; a failed or doubtful read still adds the part. Off unless `OPENAI_API_KEY` is set; see [docs/deployment.md](docs/deployment.md).
- **Help me choose** (optional): a short chat about use and budget, then the server suggests a whole build from Digikala search results and catalog parts, priced from Digikala and checked by the same rules. The AI only picks from the candidates; Go computes every price, total and check, shows the shortfall when the budget is too small, and offers alternatives per part. Digikala parts it suggests are verified in the background against the manufacturer's page or Wikipedia and, when every compatibility field is confirmed, the stored part is marked verified. Needs a shop in `SHOPS` and `OPENAI_API_KEY`, and a relay that supports tool calls; see [docs/deployment.md](docs/deployment.md).
- **Custom parts** with optional specs, so off-catalog parts still take part in the checks.
- **Accounts**: passwordless OTP sign-in by SMS, private saved builds, duplicate and delete, read-only share links that can be revoked, and a copy-to-clipboard parts list.
- **MCP server** over stdio or HTTP. See [docs/mcp.md](docs/mcp.md).

## Architecture

| Part | Location |
| --- | --- |
| Go HTTP server, embedded frontend, API under `/api` | `cmd/shop-assist`, `internal/httpapp` |
| Compatibility rules, power estimate, part suggestions | `internal/builder`, `internal/catalog` |
| Shops (registry, one client per shop) | `internal/shop`, `internal/shop/digikala` |
| Stored parts and shop offers | `internal/postgres/specreads.go`, `internal/postgres/catalog.go` |
| PostgreSQL storage and migrations | `internal/postgres` |
| MCP server (stdio and Streamable HTTP) | `internal/mcp` |
| React + TypeScript frontend | `web/src` |
| Locale files (all UI text) | `web/src/i18n/locales/{fa,en}.json` |

The frontend contains no hard-coded UI text. `npm run check:i18n` fails the build if a key is missing in either locale, if code uses an unknown key, or if Persian text appears in source files. Translation keys are typed, so `tsc` rejects a misspelled key.

## Run locally

Requirements: Go 1.26, Node.js 24, Docker.

### Everything in Docker

```sh
cp .env.example .env          # then set POSTGRES_PASSWORD (in both places) and OTP_SECRET
make up                       # build, migrate, start
open http://127.0.0.1:3000
```

In this staging mode the verification code appears on the sign-in screen, so no SMS provider is needed.

### Hot-reload development

With only Docker installed:

```sh
make docker-dev               # PostgreSQL, Go API and Vite in containers → http://127.0.0.1:5173
make docker-dev-down          # stop them (the database volume is kept)
```

Frontend edits hot-reload; after Go changes run `docker compose -f compose.yaml -f compose.dev.yaml restart api` (or Ctrl-C and `make docker-dev` again).

Or with Go and Node on the host:

```sh
make install                  # npm ci
make dev                      # all in one: PostgreSQL in Docker, Go API on :3000, Vite on http://127.0.0.1:5173
# or in two terminals:
make dev-api                  # PostgreSQL in Docker + Go API on :3000
make dev-web                  # Vite on http://127.0.0.1:5173 (proxies /api and /mcp)
```

### MCP server

```sh
make mcp                      # stdio, uses the migrated local database
```

Set `MCP_HTTP=true` to also serve `http://127.0.0.1:3000/mcp`. Client setup for Claude Desktop and Claude Code is in [docs/mcp.md](docs/mcp.md).

## Tests

Everything in Docker, the same pipeline CI runs:

```sh
make docker-test              # Go + PostgreSQL tests (-race), frontend build, Playwright e2e
```

It uses its own Compose project (`compose.test.yaml`) with a throwaway database and no published ports, so it can run alongside the dev stack. Playwright runs in Microsoft's `mcr.microsoft.com/playwright` image, whose tag must match `@playwright/test` in `web/package.json`.

On the host:

```sh
make test                     # Go unit tests, i18n check, TypeScript
TEST_DATABASE_URL=postgres://… go test ./...   # adds PostgreSQL integration tests
go run ./cmd/fake-shops -addr 127.0.0.1:8081 -technolife-addr 127.0.0.1:8082 -data internal/shop/digikala/testdata &   # fake shops for the e2e suite
SHOPS=digikala,technolife SHOP_DIGIKALA_BASE_URL=http://127.0.0.1:8081 SHOP_TECHNOLIFE_BASE_URL=http://127.0.0.1:8082 make dev-api DEV_PUBLIC_ORIGIN=http://127.0.0.1:3000   # API on :3000 accepting its own origin
make test-e2e                 # Playwright against it (npx playwright install chromium first)
```

The browser tests cover both locales at 390, 768 and 1440 px, conflict highlighting, the guest → sign-in → save → share flow, editing a saved build after its session expires, pricing a part from Digikala, AI spec reading and the Help me choose interview (suggestion, alternatives, over-budget result and learning a part). In `compose.test.yaml` the app talks to `cmd/fake-shops`, a small stdlib server that answers from the client's fixtures in `internal/shop/digikala/testdata` (product `999` returns 500), serves fake manufacturer and Wikipedia pages, and fakes the AI relay. It is not part of the runtime image.

## Deploy

See [docs/deployment.md](docs/deployment.md) for production settings, TLS, backups and rollback. Production refuses to start without an SMS adapter and refuses `EXPOSE_OTP=true`.

[Design system](docs/design-system.md) · [Design document](docs/specs/2026-12-04-shop-assist-design.md) · [First-release plan](docs/plans/2026-12-04-shop-assist.md)
