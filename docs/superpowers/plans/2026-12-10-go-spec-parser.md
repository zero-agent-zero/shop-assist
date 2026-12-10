# Go Spec Parser Implementation Plan (Interview Tool Loop, Phase 1)

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Go reads the common spec fields straight from Digikala's spec table. The AI is called only for the fields Go could not read, and not at all when Go read every field.

**Architecture:** A new pure package, `internal/specparse`, maps Digikala spec rows (`pricing.SpecRow`) to `builder.Specs` by matching row labels and reading values. `specread.Reader` runs it on every uncached read:
- When the parse covers every field the category needs, the read is done with no `allow()` call and no AI call.
- Otherwise the AI prompt asks only for the missing fields, and Go's values win when the two are merged.

`AIFields` keeps its meaning: fields not read by Go. `ParserVersion` goes to 4, so older cached reads are read again.

**Tech Stack:** Go, pgx/PostgreSQL (unchanged schema), Playwright, `cmd/fake-digikala`.

**Spec:** `docs/superpowers/specs/2026-12-10-interview-tool-loop-design.md`, section 1 and phase 1.

## Global Constraints

- A field Go cannot read cleanly is left out, never guessed. When a row holds more than one value for a single-value field (two sockets, DDR4 and DDR5), the field is left for the AI.
- Every value Go keeps passes `builder.NormalizeSpecs` and `builder.ValidateSpecs` for the category.
- When Go and the AI both return a field, Go's value wins.
- The fields a read needs are `builder.CategoryFields(category)`, plus `integratedGraphics` for CPUs, as today.
- A read Go fully covers sets `MatchesCategory: true` and `AIFields: nil`, is cached with `Model: "go"`, and never calls `allow()`.
- Empty spec tables behave as today: AI read, not cached.
- No schema changes. No change to the interview's pick, repair or limits, or to the manual builder UI.
- Persian label strings are allowed in Go sources and test fixtures. The no-Persian rule (`npm run check:i18n`) applies to `web/src` only.
- Verify with Playwright (CLAUDE.md). Go unit tests from the TDD steps stay.
- Run `graphify update .` after code changes. Never commit `.env`, `CLAUDE.md`, `.claude/`, `fake-digikala` (root binary) or `web/tsconfig.tsbuildinfo`. `internal/specread/reader.go`, `internal/llm/client.go`, `cmd/shop-assist/main.go` and the config and compose files hold the owner's uncommitted edits: stage only your own hunks (`git add -p`).

## Review Focus

1. A motherboard row listing both DDR4 and DDR5, or a cooler's socket list read as a CPU socket: Go must leave the field out, not pick one (Task 2 tests).
2. A partly parsed product: the AI prompt lists only the missing fields, and an AI value never overwrites a Go value (Task 3 tests).
3. A fully parsed product never calls `allow()`. A rate-limited visitor still gets specs for it (Task 3 test).
4. Cached reads from `ParserVersion` 3 are read again, and a full Go parse is cached (Task 3 test).
5. The interview e2e passes with fewer relay spec reads, counted by the fake (Task 4).

---

### Task 1: Capture real Digikala spec tables

The only real table in `internal/digikala/testdata` is one CPU (4 rows). Label matching must come from real tables, not guesses.

**Files:**
- Create: `internal/specparse/capture_test.go` (live-only capture test)
- Create: `internal/specparse/testdata/<category>/<productID>.json` (`pricing.ProductSpecs` as JSON: `title`, `rows[]{group,title,value}`)

- [ ] **Step 1: Write the capture test.** Skip it unless `DIGIKALA_LIVE=1` and `CAPTURE=1`. It uses our own `digikala.Client` (base URL from `DIGIKALA_BASE_URL`, default `https://api.digikala.com`, proxy from `DIGIKALA_PROXY_URL`), never another project's code.

```go
func TestCaptureSpecTables(t *testing.T) {
	if os.Getenv("DIGIKALA_LIVE") != "1" || os.Getenv("CAPTURE") != "1" {
		t.Skip("set DIGIKALA_LIVE=1 CAPTURE=1 to capture live spec tables")
	}
	queries := map[builder.Category][]string{
		builder.CPU:         {"پردازنده AMD Ryzen", "پردازنده Intel Core"},
		builder.Motherboard: {"مادربرد AM5", "مادربرد LGA1700", "مادربرد DDR4"},
		builder.Memory:      {"رم کامپیوتر DDR5", "رم کامپیوتر DDR4 دو ماژول"},
		builder.Storage:     {"اس اس دی NVMe", "اس اس دی SATA", "هارد دیسک اینترنال"},
		builder.Graphics:    {"کارت گرافیک RTX", "کارت گرافیک Radeon"},
		builder.Power:       {"منبع تغذیه کامپیوتر"},
		builder.Case:        {"کیس کامپیوتر"},
		builder.Cooler:      {"خنک کننده پردازنده"},
	}
	// For each query: Search, take up to 3 sellable results, Specs(id),
	// write testdata/<category>/<id>.json with json.MarshalIndent.
}
```

- [ ] **Step 2: Run it** from a network that reaches Digikala:

```bash
DIGIKALA_LIVE=1 CAPTURE=1 go test ./internal/specparse -run TestCaptureSpecTables -v
```

Expected: at least 3 files per category, each with a non-empty `rows`. If Digikala is unreachable or returns no tables, stop and tell the owner; don't invent fixtures.

- [ ] **Step 3: Write the expected values.** For each captured file, add `testdata/<category>/<id>.want.json` with the fields a person reads from the table, checked against the title and, if unsure, the maker's page. Leave out any field the table does not state plainly. This file is the ground truth for Task 2.

- [ ] **Step 4: List the labels.** Print every distinct `title` per category (a throwaway `go test -run TestCapture… -labels` mode or `jq`). Paste the list into the label table in Task 2.

- [ ] **Step 5: Commit**

```bash
git add internal/specparse/capture_test.go internal/specparse/testdata
git commit -m "Capture real Digikala spec tables for the spec parser"
```

---

### Task 2: `internal/specparse`: rows to specs

**Files:**
- Create: `internal/specparse/parse.go`, `internal/specparse/labels.go`, `internal/specparse/values.go`
- Modify: `internal/specread/parse.go` (move `latinDigits`, `withoutThousands`, `threeDigitsFollow`, `isLatinDigit` and the number part of `readWatts` into `specparse/values.go`; `specread` calls them from there)
- Test: `internal/specparse/parse_test.go`, `internal/specparse/values_test.go`

**Interfaces:**
- Produces: `func Parse(category builder.Category, rows []pricing.SpecRow) (builder.Specs, []string)`. It returns the specs and the canonical names of the fields it read, in `builder.PresentFields` order.
- Produces: `func Needed(category builder.Category) []string`, which is `builder.CategoryFields` plus `"integratedGraphics"` for CPU.
- Produces: `func Digits(s string) string` (Persian/Arabic digits to Latin, thousands separators removed) and `func Watts(s string) (int, bool)`.

- [ ] **Step 1: Write the failing fixture test.** It runs every `testdata/<category>/<id>.json` against its `.want.json`:

```go
func TestParseCapturedTables(t *testing.T) {
	files, _ := filepath.Glob("testdata/*/*.json")
	for _, path := range files {
		if strings.HasSuffix(path, ".want.json") { continue }
		category := builder.Category(filepath.Base(filepath.Dir(path)))
		var table pricing.ProductSpecs
		readJSON(t, path, &table)
		var want builder.Specs
		readJSON(t, strings.TrimSuffix(path, ".json")+".want.json", &want)
		got, fields := Parse(category, table.Rows)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", path, got, want)
		}
		if !reflect.DeepEqual(fields, builder.PresentFields(want)) { // plus integratedGraphics for CPU
			t.Errorf("%s: fields %v", path, fields)
		}
	}
}
```

**Task 1 results (2026-12-10).** 54 real tables were captured: 15 motherboards (2 AM5, the rest Intel), 8 power supplies, 6 each of memory, storage and cooler, 5 cases, and 4 each of CPU and graphics. The labels and value styles they use:

| Category | Field | Label (exact) | Values seen |
|---|---|---|---|
| cpu | `socket` | `سوکت` | `LGA 1700`, `AMD AM5` |
| cpu | `powerWatts` | `حداکثر توان مصرفی` (not `توان مصرفی پایه`, which is TDP) | `148 وات`, `تا 88 وات`; missing on the Ryzen 7600X |
| cpu | `integratedGraphics` | `پردازنده گرافیکی مجتمع` | `فاقد پردازنده گرافیکی مجتمع` → false, `دارای پردازنده گرافیکی مجتمع` → true |
| motherboard | `socket` | `سوکت پردازنده` | `Intel LGA 1700`, `AMD AM5` |
| motherboard | `memory` | `نوع حافظه قابل پشتیبانی` | `DDR4`, `DDR5`; missing on one board |
| motherboard | `formFactor` | `فرم فاکتور` | `ATX`, `mATX`, `microATX` |
| motherboard | `memorySlots` | `تعداد اسلات حافظه` | number words: `دو`, `چهار` |
| motherboard | `m2Slots` | `تعداد اسلات M.2` | `1 عدد` … `5 عدد`; missing on 3 boards (do not count `نوع اسلات M.2`) |
| memory | `memory` | `نوع حافظه` | `DDR4`, `DDR5` |
| memory | `sticks` | `تعداد ماژول` | `یک عدد`, `دو عدد` |
| memory | `stickGB` | `ظرفیت هر ماژول` (not `ظرفیت کلی`) | `16 گیگابایت`, `هشت گیگابایت` |
| case | `formFactors` | `سازگاری با مادربرد` (not `فرم فاکتور کیس`, which is the tower size) | `ATX, microATX, Mini-ITX, SSI CEB`; drop unknown sizes |
| cooler | `sockets` | `سازگار با سوکت‌های` | `Intel LGA1700/1200/1151/1150/1155 / AMD AM5/AM4` (a bare number after an `LGA` token is `LGA<n>`); multi-line lists with Persian headings; `1150-1155-1151` with no `LGA` anywhere → not read |
| power | `wattage` | `توان خروجی` | bare number: `500`, `1200` |
| storage | `capacityGB` | `ظرفیت` | `1 ترابایت`, `240 گیگابایت` |
| storage | `driveType` | `نوع رابط SSD` | `M.2 PCIe (NVMe)` → NVME, `SATA 2.5` → SATA; an HDD has `نوع رابط` = `SATA 3.0` plus `سرعت چرخش` (RPM) → HDD |
| graphics | `powerWatts` | none | no captured table has board power (`حداقل منبع تغذیه مورد نیاز` is the recommended PSU, not board power), so graphics power always goes to the AI or web lookup |

Values can hold HTML entities (`&amp;`) and `\r\n`. Number words that must be read: یک, دو, سه, چهار, پنج, شش, هشت (1–8). The fixture JSON uses lowercase keys (`productId`, `title`, `rows[].group/title/value`), read via the `fixture` type in `capture_test.go`. `TestWantFilesAreValidSpecs` already checks the `.want.json` files.

- [ ] **Step 2: Write the failing edge-case tests** (table-driven, hand-written rows):

| Case | Rows | Want |
|---|---|---|
| socket with space | `سوکت` = `LGA 1700` (cpu) | `socket: LGA1700` |
| two sockets on a CPU row | `سوکت` = `AM4, AM5` (cpu) | no `socket` |
| cooler socket list | `سوکت های پشتیبانی` = `AM4، AM5، LGA1700، LGA1851` (cooler) | `sockets: [AM4 AM5 LGA1700 LGA1851]` |
| board with both DDR types | `نوع حافظه` = `DDR4, DDR5` (motherboard) | no `memory` |
| Persian digits watts | `حداکثر توان مصرفی` = `۸۸ وات` (cpu) | `powerWatts: 88` |
| TDP only | `توان طراحی حرارتی` = `65 وات` (cpu) | no `powerWatts` (TDP is not peak power) |
| PSU wattage | `توان خروجی` = `650 وات` (power) | `wattage: 650` |
| capacity TB | `ظرفیت` = `1 ترابایت` (storage) | `capacityGB: 1000` |
| kit | `ظرفیت هر ماژول` = `8 گیگابایت`, `تعداد ماژول` = `2` (memory) | `stickGB: 8, sticks: 2` |
| iGPU none | `پردازنده گرافیکی` = `ندارد` (cpu) | `integratedGraphics: false` |
| iGPU named | `پردازنده گرافیکی` = `AMD Radeon Graphics` (cpu) | `integratedGraphics: true` |
| unknown label | `رنگ` = `مشکی` | empty |
| invalid value | `سوکت` = `LGA9999` | no `socket` |

Use the exact labels Task 1 found. The labels above are examples to replace.

- [ ] **Step 3: Run the tests to see them fail**

```bash
go test ./internal/specparse/
```

Expected: FAIL (package has no `Parse` yet).

- [ ] **Step 4: Implement.** `labels.go` holds one table per category: field → label list (Persian and English, compared after trimming, lowercasing and collapsing spaces; a label matches when the row title equals it or contains it as a whole word sequence). `values.go` holds the value readers:
  - `oneSocket` — Latin tokens matching a known socket after `cleanToken`; exactly one, else not found.
  - `socketList` — split on `,` `،` `/` `|` newlines; keep the known sockets.
  - `oneMemory` — `DDR[1-5]`; exactly one distinct, else not found.
  - `formFactor`, `formFactorList` — via `builder.NormalizeSpecs` aliases.
  - `watts` — number followed by `وات` / `W` / `watt`.
  - `count` — a lone integer.
  - `capacityGB` — number with `ترابایت` / `TB` (×1000) or `گیگابایت` / `GB`.
  - `driveType` — NVMe → `NVME`; SATA SSD → `SATA`; hard disk (`هارد` / `HDD`) → `HDD`.
  - `iGPU` — `ندارد` / `None` / `No` → false; a GPU name → true.

  `Parse` goes through the category's fields. For each field it reads the first row that matches a label and gives a value. It drops any field whose one-field `Specs` fails `builder.ValidateSpecs(category, …)` after `builder.NormalizeSpecs`.

```go
func Parse(category builder.Category, rows []pricing.SpecRow) (builder.Specs, []string) {
	var out builder.Specs
	for _, field := range Needed(category) {
		for _, row := range rows {
			if !labelMatches(category, field, row.Title) { continue }
			one, ok := readField(field, row.Value)
			if !ok { continue }
			one = builder.NormalizeSpecs(one)
			if builder.ValidateSpecs(category, one) != nil { continue }
			merge(&out, one, field)
			break
		}
	}
	return out, presentFields(out, category) // PresentFields + integratedGraphics when set
}
```

- [ ] **Step 5: Run the tests**

```bash
go test ./internal/specparse/ ./internal/specread/
```

Expected: PASS, and `specread` is still green after the helper move.

- [ ] **Step 6: Commit**

```bash
git add internal/specparse internal/specread/parse.go
git commit -m "Read common spec fields from Digikala tables in Go"
```

---

### Task 3: The reader parses first and asks the AI only for the gaps

**Files:**
- Modify: `internal/specread/reader.go` (`read`, `ParserVersion`)
- Modify: `internal/specread/prompt.go` (`Prompt` takes the fields to ask for)
- Modify: every `Prompt(category, specs)` call site (see `graphify callers Prompt`) to pass `nil`, meaning all fields
- Test: `internal/specread/specread_test.go`

**Interfaces:**
- Changes: `func Prompt(category builder.Category, specs pricing.ProductSpecs, fields []string) []llm.Message`. `nil` means every needed field, which is today's behavior.
- `const ParserVersion = 4 // 4: Go parses the spec table first`.

- [ ] **Step 1: Write the failing tests** with the package's fake `Chatter` (count calls and keep the last messages) and fake `Store`:

```go
func TestReadSkipsAIWhenTableIsParsed(t *testing.T) {
	// cooler table whose rows give every needed field
	chat := &countingChat{}
	allowed := 0
	r := NewReader(Options{Chat: chat, Store: newMemStore(), Model: "m"})
	res, err := r.Read(ctx, 1, builder.Cooler, loadRows(coolerRows), func() bool { allowed++; return true })
	// want: err nil, res.Specs.Sockets set, res.AIFields empty, MatchesCategory true,
	// chat.calls == 0, allowed == 0, and the store holds a row with Model "go", ParserVersion 4.
}

func TestReadAsksAIOnlyForMissingFields(t *testing.T) {
	// motherboard rows give socket and memory only; the AI reply returns
	// socket "LGA1700" (wrong) plus formFactor, memorySlots, m2Slots
	// want: socket stays Go's "AM5"; formFactor etc. from the AI;
	// AIFields == [formFactor memorySlots m2Slots];
	// the system prompt names formFactor, memorySlots and m2Slots and not socket or memory.
}

func TestReadParsedProductIgnoresRateLimit(t *testing.T) {
	// fully parsed table, allow returns false: specs come back, no ErrRateLimited.
}

func TestReadRereadsVersion3Cache(t *testing.T) {
	// a stored row with ParserVersion 3 is a miss.
}
```

Update `TestPromptListsOnlyCategoryFields` and `TestCPUReadsIntegratedGraphics` for the new `Prompt` signature, and add one case where `fields` limits the list.

- [ ] **Step 2: Run the tests to see them fail**

```bash
go test ./internal/specread/
```

- [ ] **Step 3: Implement in `read`.** After the load, before `allow()`:

```go
parsed, have := specparse.Parse(category, specs.Rows)
missing := without(specparse.Needed(category), have)
if len(missing) == 0 {
	res := Result{Specs: parsed, MatchesCategory: true}
	return res, r.row(productID, category, res, "go", specs), nil
}
if !allow() {
	return Result{}, nil, ErrRateLimited
}
reply, err := r.o.Chat.Chat(chatCtx, Prompt(category, specs, missing))
// ... Parse(category, reply) as today, then:
if res.MatchesCategory {
	res.Specs = overlay(res.Specs, parsed, have) // Go's fields win
	res.AIFields = builder.PresentFields(onlyFields(res.Specs, without(builder.PresentFields(res.Specs), have)))
}
```

`row(...)` builds the `Cached` value that `read` already builds today: `nil` when `len(specs.Rows) == 0 || r.o.Store == nil`. When the AI says the product is not of the category, keep `MatchesCategory: false` and drop Go's fields, as today.

In `prompt.go`, the field guide loop uses `fields` when it is non-nil, and the `integratedGraphics` line is included only when the list contains it.

- [ ] **Step 4: Run the tests**

```bash
go test ./internal/specread/ ./internal/interview/ ./internal/httpapp/
```

Expected: PASS. Interview tests that count AI calls may now count fewer calls where fixtures have full tables; update the expected counts only when that is the reason.

- [ ] **Step 5: Commit** (`reader.go` holds owner edits: stage hunks)

```bash
git add -p internal/specread/reader.go
git add internal/specread/prompt.go internal/specread/specread_test.go
git commit -m "Read specs from the table in Go first; ask the AI only for missing fields"
```

---

### Task 4: Fake relay counts spec reads; e2e proves fewer AI calls

**Files:**
- Modify: `cmd/fake-digikala/main.go` (count chat requests per step/category; `GET /openai/_stats` returns `{"specReads": {"<category>": n}, "picks": n}`; `POST /openai/_stats/reset`)
- Create: `internal/digikala/testdata/product_<id>.json` for the interview fixture CPU and motherboard. Use the ids from `search_cpu.json` and `search_motherboard.json`, with spec tables in the captured label style, giving every needed field, and specs that fit together (same socket and memory type as `interviewSpecs`).
- Modify: `web/e2e/interview.spec.ts`

- [ ] **Step 1: Write the failing e2e test**

```ts
test('parsed spec tables need no AI spec read', async ({ page, request }) => {
  await request.post(`${FAKE}/openai/_stats/reset`);
  await runInterview(page /* gaming, default answers */);
  await expect(page.getByTestId('interview-result')).toBeVisible();
  const stats = await (await request.get(`${FAKE}/openai/_stats`)).json();
  expect(stats.specReads.cpu ?? 0).toBe(0);
  expect(stats.specReads.motherboard ?? 0).toBe(0);
  expect(stats.picks).toBe(1);
});
```

Reuse the file's existing helpers and fake URL constant; don't add new ones if equivalents exist.

- [ ] **Step 2: Run it to see it fail**, then add the counter and the product fixtures.

```bash
npm run test:e2e --prefix web -- interview.spec.ts
```

- [ ] **Step 3: Run the full e2e suite**

```bash
make docker-test
```

Expected: all Playwright tests pass, including the existing interview and manual builder spec-read tests.

- [ ] **Step 4: Commit**

```bash
git add cmd/fake-digikala/main.go internal/digikala/testdata/product_*.json web/e2e/interview.spec.ts
git commit -m "Count fake relay spec reads; e2e for Go-parsed spec tables"
```

---

### Task 5: Finish

- [ ] **Step 1:** `graphify update .`
- [ ] **Step 2:** From a network that reaches Digikala and the relay:

```bash
DIGIKALA_LIVE=1 go test ./internal/specread -run TestLive -v
```

Expected: the live read still returns valid specs. Note in the PR how many of the captured tables Go parsed fully, per category.

- [ ] **Step 3:** Add a line under "Roadmap decisions" in CLAUDE.md only if the owner asks. Otherwise, report the per-category parse coverage in the final message.
