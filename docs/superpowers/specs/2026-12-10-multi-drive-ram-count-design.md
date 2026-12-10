# Several drives and a RAM count in the builder

Date: 2026-12-10. Status: design approved in conversation; first of three
projects (see "Where this fits").

## Intent

Visitors want to build PCs the way they are actually bought: an SSD for the
system plus an HDD for bulk files, and RAM as several sticks (2 × 8 GB for
16 GB). Today a build holds exactly one part per category, so neither can be
expressed. This project makes the builder hold several drives and a count of
RAM sticks, everywhere a build appears.

## Where this fits

The owner asked for a richer guided interview (storage layout SSD+HDD or all
SSD, capacities and brands chosen from live Digikala listings, RAM layout with
a recommended default, and removing the "quiet" and "power cuts" priorities).
That splits into three projects, in this order:

1. **This one:** the builder holds several drives and a RAM count.
2. Spec reading learns drive type and capacity, stick size and sticks per
   pack, and motherboard RAM slots and M.2 slots.
3. The interview uses 1 and 2.

## Goals

- RAM is one part with a count of 1 to 4. A Digikala listing that is already
  a kit (2 × 8 GB in one box) is count 1.
- Storage is a list of 1 to 4 drives, each its own part with its own price,
  Digikala link, AI spec marks and source (catalog, custom, Digikala). The
  first drive is the main drive; order is kept.
- Every other category stays at most one part with no count.
- Prices stay per unit (what Digikala quotes); a part's line total and the
  build total multiply by the count.
- Everywhere a build shows, it shows the count and every drive: builder
  steps, summary panel, review step, copied part list, saved builds
  (profile), shared links, the case visual.
- The MCP tools accept and return the same shape, so builds made in the app
  and through the assistant agree.

## Non-goals

- No new compatibility checks. "More sticks than the board has slots" and
  "more drives than ports" need spec fields project 2 adds.
- No capacity totals (for example "16 GB"): stick size is not known yet.
  Show the count and price only.
- The AI interview keeps suggesting one drive and RAM count 1 (project 3).
- Presets and the seed catalog stay as they are.
- No power-estimate change for extra drives.

## Anti-goals (failure even if it works)

- An existing saved build, shared link or browser draft that no longer opens,
  or opens with a part missing.
- A build that can hold two CPUs, boards, cases, coolers, power supplies or
  graphics cards.
- A total that shows a single stick's price while the count says 2.

## Constraints

- Today `build_selections` has primary key `(build_id, category)` and
  `builder.ValidateSelections` rejects a repeated category. Both change.
- Browser drafts are stored under `shop-assist:draft:v3` with
  `parts: Partial<Record<Category, DraftPart>>`; older keys are still read.
- Signed Digikala quotes (`digikalaToken`) are per unit and per part; a
  quantity must not invalidate the signature.
- Persian and English UI; the i18n check script requires key parity and no
  Persian text in source files.
- Testing rule (CLAUDE.md): verify features with Playwright; Go unit tests
  from TDD steps may stay.

## Approaches considered

- **A. A count on RAM, repeatable storage (chosen).** Matches what can be
  bought in multiples. Small, explicit rules: `quantity` only for memory,
  repeats only for storage.
- **B. Count and repeats for every category.** One uniform model, but allows
  two CPUs or cases and then needs a block per category. Rejected.
- **C. Extra drives nested inside the one storage row.** Smallest database
  change, but extra drives lose their own price, Digikala link and checks.
  Rejected.

The owner chose A.

## Design

### Data model (Go, `internal/builder`)

- `Selection` gains `Quantity int \`json:"quantity,omitempty"\``. Zero or
  missing means 1. Valid: 1–4 for memory, 1 for every other category.
- `ValidateSelections`: storage may appear 1–4 times; every other category
  at most once. Selection order in the slice is meaningful for storage
  (first = main drive).
- `TotalTomans` multiplies each priced selection by its quantity.
- Compatibility rules that read "the" storage or memory part keep working:
  storage has no spec fields today; memory is single.
- `MaxPriceTomans` applies to the unit price; the build total may exceed it
  only as far as it already can.

### Database

Migration `007_drives_and_count.sql`:

- add `position smallint NOT NULL DEFAULT 0` and
  `quantity smallint NOT NULL DEFAULT 1 CHECK (quantity BETWEEN 1 AND 4)`;
- primary key becomes `(build_id, category, position)`;
- check: `position = 0` unless `category = 'storage'`, and
  `position BETWEEN 0 AND 3`;
- check: `quantity = 1` unless `category = 'memory'`.

Existing rows become position 0, quantity 1: every saved build opens as before.
Saving writes storage selections with positions 0.. in list order; loading
orders by category then position.

### API

`/api/compatibility`, `/api/suggestions`, builds and share endpoints take and
return the same selection list, now with optional `quantity` and repeated
storage entries. Old clients that send one storage part and no quantity keep
working.

### MCP

`internal/mcp` tool inputs accept `quantity` on memory and several storage
entries, validated by the same `ValidateSelections`.

### Frontend

- `api.ts`: `Selection.quantity?: number`.
- Draft: storage becomes a list and memory gets a count. New key
  `shop-assist:draft:v4`; v3 and v2 drafts load with their one storage part
  as drive 1 and memory count 1. Shape is the builder's call (for example
  `parts` keeps single categories and a `drives: DraftPart[]` list holds
  storage, with `quantity` on the memory part).
- Memory step: after a stick is chosen, a count control `[−] n [+]` (1–4) and
  the line total.
- Storage step: the chosen drives as a numbered list, each with the same
  per-part actions a part has today (change, price, Digikala, AI read), a
  remove button, and "add another drive" while fewer than 4. Adding a drive
  opens the same picker the storage step uses today.
- Summary, review, copy list, profile, shared page: memory shows "× n" and the
  line total; every drive is listed.
- Case visual: shows the installed drives (one or several); exact art is the
  builder's call.
- Interview "use this build": still sets one drive and memory count 1.
- New i18n keys for count, add drive, remove drive, drive number, in fa and en.

## Calls made after the builder check (author's calls, not the owner's)

- **Old browser tabs must not delete drives.** `SaveBuild` deletes and
  rewrites a build's selections, so a tab still running the old JS could
  open a two-drive build, keep one drive and save it back. Saves therefore
  carry a `schema: 2` field. The server answers a save without it with
  409 `reload_needed` when the stored build has more than one drive or a
  memory count above 1, and the old client's error text tells the visitor
  to reload. Saves of simple builds from old tabs still work.
- **What counts as a part.**
  - The profile progress ("n of 8") counts categories filled, never more
    than 8. Two drives fill storage once.
  - The price breakdown counts rows: each drive is a part, memory × 2 is
    one part whose line total is doubled. Its subtotals add up to the
    total.
  - Missing prices count rows: an unpriced memory × 2 is one missing price.
  - `ListBuilds` counts distinct categories for progress.
- **Keeping an unedited manual price on save.** Today the previous row is
  matched by category. For storage, a drive is matched to a previous drive
  of the same identity: catalog ID, else Digikala product ID, else custom
  name. The first unused match wins, so identical drives pair up in order.
  An unmatched drive is treated as new. Memory and single categories keep
  matching by category.

## Left to the builder

- Exact draft shape and component structure.
- Case-visual art for several drives.
- Whether per-drive AI spec reads run in parallel (they are independent).
- Wording of the new strings.

## Verification

- Go unit tests for validation (repeats, quantity limits), totals, and the
  migration round trip (old rows load; storage order kept) as TDD steps.
- Playwright: add a second drive and set RAM to 2 in the builder, see the
  totals, save, reload from profile, open the shared link, copy the list; and
  an old v3 draft in localStorage loads with its drive and count 1.
