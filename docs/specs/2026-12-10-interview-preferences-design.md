# Interview preferences: tappable answers, tier, brand and priorities

Date: 2026-12-10. Status: draft for owner approval.

## Why

The "Help me choose" interview asks up to 3 free-text questions (use, budget,
resolution, Wi-Fi, size) and returns `Needs`. It cannot say "economy or
premium", "Intel or AMD", "Nvidia or AMD", or the concerns Iranian buyers raise
in buying guides and forums: unstable power and outages, upgrading later
(especially the GPU), a quiet or small PC, RGB looks, Nvidia for CUDA work
(rendering, AI, editing). A brand mentioned today only survives as loose search
text, so it can be silently ignored.

## Goals

- Every AI question can come with 2–4 tappable answers; free text still works.
- `Needs` carries structured preferences: tier, CPU brand, GPU brand, priorities.
- Brand choices are **enforced in Go**, not left to the model.
- Tier and priorities steer budget shares and the pick, and add deterministic tips.
- The first question (what the PC is for) costs no AI call.

## Non-goals

- Reusing parts the visitor already owns (needs unknown-spec handling; later).
- Used/"stock" parts and warranty filtering (Digikala listings carry no reliable
  warranty field we read today).
- Monitors, UPS or peripherals as build categories.

## Anti-goals

- The LLM deciding compatibility or overriding a brand choice.
- More than one extra AI call per interview compared with today.
- A long form that feels like a questionnaire instead of a chat.

## Approaches considered

- **A. Tappable answers in the chat (chosen).** AI questions carry options;
  structured fields in `Needs`; Go enforces brand. Conversational and enforceable.
- B. Preference card before the chat. Most predictable, but feels like a form.
- C. Bigger prompt only, more questions. Cheapest, but brand is not enforced and
  costs more AI calls.

## Design

### Chat contract (`internal/interview/chat.go`)

- `ChatReply` gains `Options []string` (0–4 items, each 1–40 runes, trimmed,
  de-duplicated; invalid ones dropped, never an error).
- Prompt reply shape for a question: `{"ask": "...", "options": ["...", "..."]}`.
- Prompt topics, one per turn, skipping what the visitor already said: use (if
  missing), budget, tier (economy / balanced / premium), brand preference (only
  when it matters: gaming or work builds; always offer "no preference"),
  priorities (quiet, upgrade later, power cuts, small case, RGB, Wi-Fi).
- `maxQuestions` 3 → 4. Transcript limits grow to match: `maxTurns` 7 → 9,
  `maxVisitorTurns` 4 → 5. Frontend `maxAsks` 3 → 4.
- Final JSON adds `tier`, `cpuBrand`, `gpuBrand`, `priorities` to `needs`.

### Needs (`internal/interview/needs.go`, `web/src/lib/api.ts`)

```
Tier       string   `json:"tier"`       // "economy" | "balanced" | "premium"; default "balanced"
CPUBrand   string   `json:"cpuBrand"`   // "intel" | "amd" | ""
GPUBrand   string   `json:"gpuBrand"`   // "nvidia" | "amd" | "intel" | ""
Priorities []string `json:"priorities"` // subset of quiet, upgrade, power_cuts, small, rgb, wifi
```

`Normalize` lower-cases, drops unknown values and duplicates, defaults the
tier, and clears `GPUBrand` when `NeedsGraphics` is false. Because the browser
sends `Needs` back to `/suggest`, all of this validation lives in `Normalize`.

### Budget shares (Go, after the model's shares)

Small deterministic nudges, applied once in `Suggester.Suggest` after
`Normalize` (not inside `Normalize`, which runs twice and must stay
idempotent), then renormalized:

- `premium`: power ×1.25, motherboard ×1.15.
- `economy`: case ×0.8, cooler ×0.8 (frees money for CPU/GPU).
- `upgrade`: power ×1.2, motherboard ×1.15.
- `power_cuts`: power ×1.2.
- `quiet`: cooler ×1.3, case ×1.1.

### Brand enforcement (`candidates.go`)

- Search text: when a brand is set and the query does not already name it, Go
  appends the Persian/English brand word (e.g. "پردازنده اینتل",
  "کارت گرافیک انویدیا") to the Digikala search.
- Filter: a CPU candidate must match its brand by title/manufacturer keywords
  (Intel / Core / اینتل; AMD / Ryzen / ای ام دی). A GPU candidate by chipset
  keywords (Nvidia: GeForce, RTX, GTX, انویدیا; AMD: Radeon, RX; Intel: Arc).
- Because the search text already names the brand, no extra search is made.
  If filtering leaves a category empty, the suggestion fails with
  `ErrBrandUnavailable`, which the API returns as 422 `brand_unavailable`
  (an error code, like `budget_needed`), rather than silently using another
  brand.
- Motherboard follows automatically from existing socket rules.

### Pick prompt (`pick.go`)

`pickPayload` includes `tier` and `priorities`. Prompt adds: economy → best
price/performance, no premium extras; premium → trusted brands, quality PSU
and motherboard; and one line per priority (e.g. quiet → prefer larger coolers
and quiet cases; rgb → prefer RGB when the price is close).

### Tips (deterministic, shown with the result)

`Result.Tips []string` of ids, rendered by i18n in the UI:
`power_cuts` → "consider a UPS or voltage protector"; `upgrade` → "PSU sized
for a stronger graphics card later"; `economy` with spare budget → "money left
over". No AI involved.

### UI (`web/src/pages/builder/Interview.tsx`, i18n fa/en)

- The opening message shows deterministic chips: Gaming / Work (editing,
  rendering, AI) / Office & study / Mixed. Tapping sends the label as the
  visitor's first message.
- Each AI question renders its `options` as chips under the bubble; tapping
  sends that text. Chips disappear once answered. The text box stays.
- The result shows a small preferences line (tier, brands) and the tips.

### Tests

- Go unit tests (TDD steps): option parsing/limits, `Normalize` of new fields,
  share nudges, brand filter keywords, `brand_unavailable`.
- Playwright (`web/e2e/interview.spec.ts`), with the AI mocked as today: opening
  chips send a message; question chips render and send; result shows tips; a
  brand choice reaches `/suggest`.

## Left to the builder

- Exact Persian wording of chips, prompt lines and tips.
- Exact keyword lists, as long as both scripts (Persian and Latin) are covered.
- Whether option chips stay tappable after a later free-text answer (suggest: no).
