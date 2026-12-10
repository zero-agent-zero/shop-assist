# Several Drives and a RAM Count Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A build holds 1–4 storage drives and a RAM count of 1–4, everywhere a build appears.

**Architecture:** `builder.Selection` gains `Quantity`; validation allows storage to repeat and only memory to have a count; totals multiply. The database gets `position` and `quantity` columns and a new primary key. The frontend keys draft parts by *slot* (`storage`, `storage#1`, `storage#2`, `storage#3` for drives 2–4), so the builder's per-part code keeps working unchanged per slot.

**Tech Stack:** Go 1.x, PostgreSQL (pgx), React 19 + TypeScript, Vite, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-10-multi-drive-ram-count-design.md`

## Global Constraints

- Memory quantity 1–4; every other category quantity 1. Zero/missing quantity means 1.
- Storage appears 1–4 times; every other category at most once. Storage order is kept; the first is the main drive.
- Prices are per unit; line total = unit price × quantity; build total and price breakdown use line totals.
- Profile progress counts distinct categories (never above 8). Breakdown and missing-price counts count rows.
- Saves from the new client send `schema: 2`. A save without it gets 409 `reload_needed` when the stored build has more than one drive or a memory quantity above 1.
- Unedited manual price on save: storage matched by identity (catalog ID, else Digikala product ID, else custom name), first unused match; other categories by category.
- Existing builds, shared links and v3/v2 drafts open unchanged (one drive, count 1).
- The interview still produces one drive and count 1. Presets and seed catalog unchanged. No new compatibility checks.
- fa and en i18n keys in parity; no Persian text in source files (`npm run check:i18n`).
- Verify with Playwright (CLAUDE.md); Go unit tests from TDD steps stay.
- Run `graphify update .` after code changes. Never commit `.env`, `CLAUDE.md`, `.claude/`, `web/tsconfig.tsbuildinfo`; stage only your own hunks in files holding the owner's uncommitted edits (`internal/llm/client.go`, `cmd/shop-assist/main.go`, `internal/specread/reader.go`, config, compose files).

## Review Focus

1. Removing drive 1 while drives 2–3 exist: drive 2 becomes drive 1 and no drive or its price is lost (Task 4 test).
2. A shared link to a two-drive build opened in a fresh browser shows both drives and the doubled RAM line (Task 5 e2e).
3. An old v3 draft in localStorage with one storage part opens with that drive and RAM count 1 (Task 5 e2e).
4. A Digikala-priced memory at × 2: the signed quote still verifies and the total doubles (Task 1 and Task 3 tests).
5. Reordering identical drives keeps each unedited manual price (Task 2 test).

---

### Task 1: Selection quantity, validation and totals

**Files:**
- Modify: `internal/builder/parts.go` (`Selection`, `ValidateSelections`, `TotalTomans`)
- Modify: `internal/builder/pricing.go` (`Breakdown`)
- Modify: `internal/builder/build.go` (`BuildInput`)
- Test: `internal/builder/parts_test.go`, `internal/builder/pricing_test.go`

**Interfaces:**
- Produces: `Selection.Quantity int \`json:"quantity,omitempty"\``; `func (s Selection) Units() int64` (1 when Quantity ≤ 0); `func (s Selection) LineTomans() *int64` (unit price × Units, nil when unpriced); `BuildInput.Schema int \`json:"schema,omitempty"\``; `const MaxDrives = 4`, `const MaxMemoryCount = 4`.

- [ ] **Step 1: Write the failing tests**

```go
func TestValidateAllowsDrivesAndMemoryCount(t *testing.T) {
	ok := []Selection{custom(Storage), custom(Storage), custom(Storage), custom(Storage), withQty(custom(Memory), 4)}
	if err := ValidateSelections(ok); err != nil { t.Fatal(err) }
	for name, bad := range map[string][]Selection{
		"five drives":   {custom(Storage), custom(Storage), custom(Storage), custom(Storage), custom(Storage)},
		"two cpus":      {custom(CPU), custom(CPU)},
		"memory 5":      {withQty(custom(Memory), 5)},
		"memory -1":     {withQty(custom(Memory), -1)},
		"storage qty 2": {withQty(custom(Storage), 2)},
		"cpu qty 2":     {withQty(custom(CPU), 2)},
	} {
		if ValidateSelections(bad) == nil { t.Errorf("%s accepted", name) }
	}
}

func TestTotalsMultiplyByQuantity(t *testing.T) {
	sels := []Selection{priced(withQty(custom(Memory), 2), 8_000_000), priced(custom(Storage), 5_000_000), priced(custom(Storage), 3_000_000), custom(Case)}
	total, missing := TotalTomans(sels)
	if total != 24_000_000 || missing != 1 { t.Fatalf("total %d missing %d", total, missing) }
}

func TestBreakdownUsesLineTotals(t *testing.T) {
	// memory × 2 from Digikala at 8M, one manual drive at 5M
	b := Breakdown([]Selection{digikalaPriced(withQty(custom(Memory), 2), 8_000_000), priced(custom(Storage), 5_000_000)})
	if b.DigikalaTomans != 16_000_000 || b.DigikalaCount != 1 || b.ManualTomans != 5_000_000 || b.ManualCount != 1 { t.Fatalf("%+v", b) }
}
```

Test helpers `custom(cat)` (custom name "x"), `withQty`, `priced`, `digikalaPriced` go in the test file.

- [ ] **Step 2: Run** `go test ./internal/builder -run 'TestValidateAllowsDrivesAndMemoryCount|TestTotalsMultiplyByQuantity|TestBreakdownUsesLineTotals'` — Expected: FAIL (`Quantity` undefined).

- [ ] **Step 3: Implement** the Interfaces above. `ValidateSelections` counts per category: storage ≤ `MaxDrives`, others ≤ 1; quantity must be 0 or 1 except memory 0..`MaxMemoryCount`; negative always invalid. `TotalTomans` and `Breakdown` sum `LineTomans()`.

- [ ] **Step 4: Run** `go test ./internal/builder ./internal/interview ./internal/catalog` — Expected: PASS.

- [ ] **Step 5: Commit** `git commit -m "Let a build hold several drives and a RAM count"` (builder files only).

### Task 2: Database: positions, quantity, save and list

**Files:**
- Create: `internal/postgres/migrations/007_drives_and_count.sql`
- Modify: `internal/postgres/builds.go` (`ListBuilds`, `buildQuery`, `scanBuild`, `SaveBuild`)
- Test: `internal/postgres/builds_test.go`

**Interfaces:**
- Consumes: Task 1 `Selection.Quantity`, `Units()`, `LineTomans()`.
- Produces: stored selections ordered by category then position; `Summary.PartCount` = distinct categories; summary totals use line totals.

- [ ] **Step 1: Write the failing tests** (PostgreSQL, existing test DB helper)

```go
func TestSaveKeepsDrivesInOrderAndMemoryCount(t *testing.T)
// save: memory qty 2 at 8M, storage "SSD A" 5M, storage "HDD B" 3M
// GetBuild: storage names in order [SSD A, HDD B]; memory Quantity 2; TotalTomans 24M; PartCount 2
// ListBuilds: TotalTomans 24M, PartCount 2, MissingPrices 0, Prices.ManualTomans 24M, Prices.ManualCount 3

func TestOldRowsLoadAsOneDriveCountOne(t *testing.T)
// insert a build_selections row the pre-007 way (no position/quantity columns given)
// GetBuild: one storage selection, memory Quantity 0 or 1 (Units()==1)

func TestManualPriceFollowsDriveIdentity(t *testing.T)
// save drives [A 5M, B 3M] (manual), then save [B 3M, A 5M] unedited:
// each drive keeps its own PriceUpdatedAt from the first save
// then save [B] only, with priceEdited false and the same price: B keeps its timestamp

func TestDatabaseRejectsBadPositionAndQuantity(t *testing.T)
// direct INSERT: cpu with position 1 fails; storage with quantity 2 fails; memory quantity 5 fails
```

- [ ] **Step 2: Run** `TEST_DATABASE_URL=... go test ./internal/postgres -run 'Drives|OldRows|DriveIdentity|BadPosition'` — Expected: FAIL.

- [ ] **Step 3: Migration** `007_drives_and_count.sql`: add `position smallint NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 3)`, `quantity smallint NOT NULL DEFAULT 1 CHECK (quantity BETWEEN 1 AND 4)`; drop the `(build_id, category)` primary key and add `PRIMARY KEY (build_id, category, position)`; add `CHECK (position = 0 OR category = 'storage')` and `CHECK (quantity = 1 OR category = 'memory')`.

- [ ] **Step 4: Store code.**
  - `SaveBuild` inserts `position` (storage index in input order, else 0) and `quantity` (`Units()`).
  - Manual-price matching: single categories by category, as today. Storage drives match the previous drive with the same identity key, first unused. The key is catalog ID, else `d:<Digikala productId>`, else the trimmed custom name.
  - `buildQuery` adds `'quantity', nullif(s.quantity,1)` and orders by `s.category, s.position`.
  - `ListBuilds`:
    - sums `price_tomans*quantity` for the total and both tomans columns;
    - `partCount` becomes `count(DISTINCT s.category)`;
    - row counts stay row counts.
  - `scanBuild` sets `PartCount` to the number of distinct categories.

- [ ] **Step 5: Run** `TEST_DATABASE_URL=... go test ./internal/postgres` — Expected: PASS.

- [ ] **Step 6: Commit** `git commit -m "Store several drives and a RAM count with each build"`.

### Task 3: Save guard for old tabs, and MCP input

**Files:**
- Modify: `internal/httpapp/builds.go` (`save`)
- Modify: `internal/mcp/server.go` (`selectionArgs`, `resolve`, tool schema text for selections)
- Test: `internal/httpapp/builds_test.go`, `internal/mcp/server_test.go`

**Interfaces:**
- Consumes: Task 1 `BuildInput.Schema`, `Selection.Quantity`.
- Produces: 409 `{"error":"reload_needed"}`; MCP `selectionArgs.Quantity int \`json:"quantity"\``.

- [ ] **Step 1: Write the failing tests**

```go
func TestSaveFromOldTabCannotDropDrives(t *testing.T)
// stored build has two drives; PUT without "schema" → 409 reload_needed, stored build unchanged
// same PUT with "schema":2 → 200
// stored build with one drive and memory count 1; PUT without schema → 200

func TestSaveDigikalaMemoryTimesTwo(t *testing.T)
// PUT memory {priceSource:"digikala", digikalaToken: signed(8M), quantity:2}, schema 2 → 200, totalTomans 16M

func TestCheckBuildAcceptsDrivesAndCount(t *testing.T) // mcp
// check_build with two storage entries and memory quantity 2 → no error, total doubled memory
```

- [ ] **Step 2: Run** `go test ./internal/httpapp ./internal/mcp -run 'OldTab|TimesTwo|DrivesAndCount'` — Expected: FAIL.

- [ ] **Step 3: Implement.**
  - In `save`, keep the build that `GetBuild` already fetched. When `input.Schema < 2` and that build has more than one storage selection or any `Quantity > 1`, answer `apiError(w, http.StatusConflict, "reload_needed")` before `SaveBuild`.
  - In MCP, copy `Quantity` into the selection and mention `quantity` (memory only, 1–4) and repeated storage (up to 4) in the selections schema description.

- [ ] **Step 4: Run** `go test ./internal/httpapp ./internal/mcp ./internal/builder` — Expected: PASS.

- [ ] **Step 5: Commit** `git commit -m "Refuse saves from old tabs that would drop drives; accept drives in MCP"`.

### Task 4: Frontend draft model by slot

**Files:**
- Modify: `web/src/lib/api.ts` (`Selection.quantity?: number`, build input `schema: 2` in `save`, `'reload_needed'` in `errorCodes`)
- Modify: `web/src/lib/draft.ts`
- Modify: `web/src/i18n/locales/{fa,en}.json` (`errors.reload_needed`)

**Interfaces:**
- Produces, in `draft.ts`:
  - `type Slot = Category | 'storage#1' | 'storage#2' | 'storage#3'`
  - `Draft.parts: Partial<Record<Slot, DraftPart>>`
  - `DraftPart.quantity?: number` (memory only)
  - `categoryOf(slot: Slot): Category`
  - `driveSlots: readonly Slot[]` = `['storage','storage#1','storage#2','storage#3']`
  - `filledSlots(draft: Draft): Slot[]`: canonical category order, drives in order
  - `nextDriveSlot(draft: Draft): Slot | null`: the first empty drive slot, or null at 4
  - `withoutSlot(draft: Draft, slot: Slot): Draft`: removes the slot; for a drive, moves the later drives up one place
  - `toSelections` emits one storage selection per filled drive slot in order and `quantity` on memory when above 1
  - `fromSelections` puts storage selections into `driveSlots` in order and reads `quantity`
  - `resolvedParts` returns `{ slot, category, label, specs, catalogPart, price, quantity, lineTotal }` per filled slot
  - Storage key `shop-assist:draft:v4`; reading falls back to v3 then v2

- [ ] **Step 1: Implement** the Interfaces. Keep each `Builder.tsx` part function's logic, typed by `Slot` instead of `Category`. Look up spec fields and Digikala reads with `categoryOf(slot)`. `stopAllReads` iterates every slot. `removePart` calls `withoutSlot`.

- [ ] **Step 2: Run** `npm run build --prefix web` — Expected: i18n check, typecheck and build pass.

- [ ] **Step 3: Run** the existing suite `npx playwright test` in Docker (Global Constraints command) — Expected: 24 passed (no behavior change yet).

- [ ] **Step 4: Commit** `git commit -m "Key builder draft parts by slot so storage can hold several drives"`.

### Task 5: Builder UI for drives and RAM count, and every build view

**Files:**
- Create: `web/src/pages/builder/DriveList.tsx`
- Modify: `web/src/pages/builder/PartStep.tsx` (memory count control)
- Modify: `web/src/pages/Builder.tsx` (storage step renders `DriveList` above `PartStep` for the active drive slot; `copyList`; case visual `installed`)
- Modify: `web/src/pages/builder/ReviewStep.tsx`, `web/src/pages/builder/Summary.tsx`, `web/src/pages/Shared.tsx`, `web/src/pages/Profile.tsx` (only if it reads parts beyond `partCount`)
- Modify: `web/src/i18n/locales/{fa,en}.json`, `web/src/styles/pages.css`
- Test: `web/e2e/shop-assist.spec.ts`

**Interfaces:**
- Consumes: Task 4 `Slot`, `driveSlots`, `nextDriveSlot`, `withoutSlot`, `resolvedParts`, `DraftPart.quantity`.
- Produces:
  - test ids: `memory-count`, `memory-count-minus`, `memory-count-plus`, `memory-line-total`, `drive-row` (one per drive, in order), `drive-remove`, `drive-add`.
  - i18n keys: `builder.count`, `builder.lineTotal`, `builder.drive` ("Drive {{n}}"), `builder.addDrive`, `builder.removeDrive`, `summary.times` ("× {{n}}").

- [ ] **Step 1: Write the failing e2e tests** in `shop-assist.spec.ts`:

```ts
test('two drives and RAM × 2 survive save, profile and share', async ({ page, browser }) => {
  // pick a memory part, press memory-count-plus once → memory-count shows 2, memory-line-total = 2 × unit
  // storage step: pick a drive, drive-add, pick a second drive → two drive-row in order
  // summary total = sum of line totals; sign in, save, open from profile → same two drive-row and count 2
  // share link in a fresh context shows both drives and "× 2"
  // copy list contains both drives and "× 2"
})

test('removing drive 1 moves drive 2 up', async ({ page }) => {
  // three drives A, B, C; drive-remove on A → drive-row texts [B, C]; total drops by A only
})

test('an old v3 draft opens with its drive and RAM count 1', async ({ page }) => {
  // localStorage 'shop-assist:draft:v3' with parts {storage, memory}; open /builder
  // storage step shows one drive-row; memory-count shows 1
})
```

- [ ] **Step 2: Run** `npx playwright test e2e/shop-assist.spec.ts` in Docker — Expected: the three new tests FAIL (missing test ids).

- [ ] **Step 3: Implement.**
  - Memory count control in `PartStep` when `category === 'memory'` and a part is selected: 1–4, disabled at the ends, with the line total beside it.
  - `DriveList`: numbered rows with name, price and remove; the active row is highlighted; clicking a row selects it; "add another drive" shows while `nextDriveSlot` is not null and opens an empty slot as active.
  - Summary, review, shared page and copy list show "× n" for memory, and one line per drive.
  - The case visual gets the drive labels joined with " + ".
  - When a save gets `reload_needed`, the UI shows that error text.

- [ ] **Step 4: Run** `npm run build --prefix web` then the full Playwright suite in Docker — Expected: all pass (24 + 3).

- [ ] **Step 5: Commit** `git commit -m "Choose several drives and a RAM count in the builder"`, then `graphify update .`.
