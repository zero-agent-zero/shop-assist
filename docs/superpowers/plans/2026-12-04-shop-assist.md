# Shop Assist Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver the first public Shop Assist release with a PC builder and private saved builds.

**Architecture:** Go serves the embedded React app and same-origin API from one container. PostgreSQL stores the catalog, accounts, sessions and builds.

**Tech Stack:** Go, PostgreSQL, React, TypeScript, Vite, Docker Compose.

**Spec:** [Shop Assist first release](../specs/2026-12-04-shop-assist-design.md)

## Global Constraints

- Use Persian RTL text, mobile-first layouts, and reduced-motion support.
- Store optional whole-toman prices, including zero.
- Use Iranian mobile OTP for public registration and sign-in. Staging code display requires an explicit setting. Production requires SMS delivery.
- Keep catalog and custom specifications local to the application. Digikala integration is a later release.
- Build React and Go in the root Dockerfile and ship one non-root executable image.

## Review Focus

- Reused or concurrently verified OTP produces at most one authenticated session. See Task 3.
- A different account cannot read, change or delete a build. See Task 4.
- Unknown or missing specifications give an insufficient-data result. See Task 1.
- An absent price and a zero price remain distinct after reload. See Task 4.
- SPA routing cannot mask missing API or asset responses. See Task 2.

### Task 1 — Catalog and compatibility

**Files:** `go.mod`, `internal/builder/parts.go`, `internal/builder/compatibility.go`, `internal/builder/compatibility_test.go`, `internal/catalog/seed.json`.

**Produces:** `builder.Selection` with category, catalog ID or custom name and optional specifications, plus nullable `PriceTomans`; `builder.CheckCompatibility([]Selection) []Check`; `builder.TotalTomans([]Selection) (int64, int)` returning total and missing count.

- [ ] Add cases for matching sockets, LGA1155 versus AM5, DDR4 versus DDR5, matching custom specs, missing custom specs and nil versus zero price.
- [ ] Run `go test ./internal/builder` and observe failures for the new cases.
- [ ] Define category and supported-field validation, normalize socket and memory input, and emit per-rule match, mismatch or insufficient-data results. Cap each price at 1 trillion tomans and accept at most one entry per supported category.
- [ ] Populate the curated catalog with stable IDs, manufacturers, exact models and verified source URLs. Validate the seed for duplicate IDs, supported categories and valid specification values.
- [ ] Run `go test ./internal/builder ./internal/catalog` and commit.

### Task 2 — Application shell

**Files:** `cmd/shop-assist/main.go`, `internal/httpapp/router.go`, `internal/httpapp/router_test.go`, `web/package.json`, `web/src/main.tsx`, `web/assets.go`, `Dockerfile`.

**Produces:** Same-origin router serving `/api/*`, `/healthz`, `/readyz` and embedded frontend; frontend shell with landing, builder and profile routes.

- [ ] Add router tests for a direct client route, API 404, missing asset 404, and a readiness probe with an unavailable dependency.
- [ ] Run `go test ./internal/httpapp` and observe the failing route tests.
- [ ] Implement the router with separate API, asset and HTML route handling. Scaffold a locked React and TypeScript build with output embedded from the web package.
- [ ] Write the root multi-stage Dockerfile with Node and Go build stages and a non-root runtime. Wire graceful shutdown and HTTP timeouts.
- [ ] Verify `npm ci --prefix web && npm run build --prefix web && go test ./...` and `docker build -t shop-assist:local .`. Commit.

### Task 3 — Persistence and mobile OTP

**Files:** `internal/postgres/migrations/`, `internal/postgres/store.go`, `internal/auth/phone.go`, `internal/auth/service.go`, `internal/auth/service_test.go`, `internal/auth/sms.go`, `internal/httpapp/auth.go`, `internal/config/config.go`.

**Produces:** `POST /api/auth/request-otp`, `POST /api/auth/verify-otp`, `POST /api/auth/logout`, `GET /api/me`; `auth.Sender` with `SendOTP(ctx context.Context, phone, code string) error`; PostgreSQL migration and seed commands.

- [ ] Test normalized Iranian numbers with Persian, Arabic and Latin digits, masked production responses, expiry, attempt exhaustion, resend cooldown, atomic consumption, and production configuration rejection when OTP exposure or missing delivery is detected.
- [ ] Run the auth and migration tests and observe failures for the new cases.
- [ ] Implement versioned PostgreSQL migrations, keyed OTP digests and secure opaque sessions. Use a five-minute challenge, five verification attempts, and a one-minute resend cooldown. Apply per-number and per-client limits and enforce same-origin browser mutations.
- [ ] Implement the isolated staging sender and verify the chosen production provider against its documented transport once identified. Keep production startup fail-closed until delivery is configured.
- [ ] Run auth unit tests and PostgreSQL integration tests on a disposable database. Commit. Track concrete provider verification separately if provider details are unavailable.

### Task 4 — Catalog API and private builds

**Files:** `internal/httpapp/builds.go`, `internal/httpapp/builds_test.go`, `internal/postgres/builds.go`, `internal/postgres/migrations/`.

**Consumes:** Task 1 selection and rule types, Task 3 sessions and migrations.

**Produces:** `GET /api/catalog`; `GET/POST /api/builds`; `GET/PUT/DELETE /api/builds/{id}`; `POST /api/compatibility` for unsaved drafts.

- [ ] Test guest compatibility, invalid category or catalog ID, persistence of custom selections, zero versus absent prices, price reset on selection change, and cross-account GET, PUT and DELETE returning 404.
- [ ] Run the API tests against a disposable PostgreSQL instance and observe the new failures.
- [ ] Implement public catalog and compatibility handlers and owner-scoped build storage. Calculate totals and compatibility on the server. Replace selections in one transaction and preserve price update timestamps where the amount and part are unchanged.
- [ ] Run API and concurrent-update integration checks and commit.

### Task 5 — Responsive user experience

**Files:** `web/src/App.tsx`, `web/src/api.ts`, `web/src/pages/`, `web/src/styles.css`, `web/public/images/`, `web/e2e/shop-assist.spec.ts`.

**Consumes:** Task 3 and Task 4 endpoints.

- [ ] Write a browser flow for browsing the landing page, building as a guest, adding a custom part, signing in using the staging code and reopening a saved build. Assert no horizontal overflow at 390, 768 and 1440 pixels.
- [ ] Run the browser flow against the staging configuration and observe the missing UI failures.
- [ ] Implement the public landing page and original hardware imagery, responsive RTL chooser, price editor and per-rule warnings. Preserve guest selections through the sign-in flow. Implement the mobile OTP screens and private profile, with keyboard access, explicit loading and error feedback, and reduced-motion styles.
- [ ] Run the browser flow, type check and production frontend build. Commit.

### Task 6 — Deployment and release verification

**Files:** `compose.yaml`, `.env.example`, `.gitignore`, `.github/workflows/ci.yml`, `README.md`, `docs/deployment.md`.

- [ ] Define persistent PostgreSQL storage, same-origin configuration and the migration command. Document protected staging, TLS, database credentials, backups and recovery, rollback, and SMS settings. Keep genuine credentials on the deployment server.
- [ ] Configure CI for the Go tests, frontend build, PostgreSQL integration and staging browser flow.
- [ ] Build and start the same image from the documented steps. Verify migrations, HTTP readiness, an OTP session, owner isolation, restart persistence and build reopening. Confirm production response settings with tests.
- [ ] Record release results and any outstanding live SMS check. Commit.
