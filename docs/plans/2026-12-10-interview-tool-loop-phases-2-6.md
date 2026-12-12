# Interview Tool Loop Phases 2–6 Implementation Plan

> For agentic workers, use superpowers:executing-plans or superpowers:subagent-driven-development. Work through each checkbox and verify the feature by its production entry point.

**Goal** — Give the interview reusable part specs, source links and bounded AI tools while moving the manual builder onto stored Digikala parts.

**Design** — [Interview tool loop](../specs/2026-12-10-interview-tool-loop-design.md#phases). Follow the numbered Phases section for rollout order. Both optional AI features default to off.

## Phase 2 — Part storage

- [x] Add cache tests for an old complete row and a partial row. The former skips every lookup. The latter prompts for gaps and keeps earlier values and provenance.
- [x] Rename the cache through migration 008. Preserve existing rows, derive their provenance, and add listing metadata and verification timestamps.
- [x] Update `specread.Reader` to reuse stored fields by category and add a cache-and-Go-only preview. Persist observations from Digikala searches without storing reusable prices.
- [x] Verify reader and PostgreSQL behavior including concurrent partial writes.

## Phase 3 — Specs in picks

- [x] Assert that the first pick payload carries known specs, title-derived drive fields, and a pairing hint when a dependency cannot match any known candidate.
- [x] Read the bounded candidate set concurrently before the pick, preserving the shared AI budget and capacity for the pick. Retain the current repair path.
- [x] Verify known partial and complete candidates, filtering, and the original timeout behavior.

## Phase 4 — Web spec lookup

- [x] Test the Responses API request, manufacturer-domain filter and response validation.
- [x] Add `llm.Client.Respond`, the `save_specs` schema, and the optional lookup. Accept only requested validated fields from allowlisted HTTPS sources.
- [x] Persist source links and field provenance. Add the environment switch and expose the source in the manual builder and interview.
- [x] Verify both enabled and disabled paths.

## Phase 5 — Agent loop

- [x] Test one-turn completion, tool success, mismatch repair, fallback and time/call limits with a scripted relay.
- [x] Add `search_digikala`, `get_specs`, and `check_build`. Use Go-validated IDs, brand/size/price limits, and the checked fallback.
- [x] Add the server-side flag, 90-second request deadline, fake relay scripts and Playwright coverage.

## Phase 6 — Retire seed and presets

- [x] Test an old saved build against the retirement migration and exercise an empty manual builder.
- [x] Retire seed IDs without breaking existing selections. Source current listings and MCP output from stored Digikala parts, and fetch fresh quotes.
- [x] Remove presets and startup seeding. Verify catalog learning, manual search, and Playwright.
- [x] Refresh graphify and run the complete Docker suite.
- [x] Live check with `INTERVIEW_AGENT=on WEB_SPEC_LOOKUP=on` against the relay and real Digikala (2026-12-11).

## Live check findings and fixes (2026-12-11)

Request: gaming 1440p, 1 TB SSD, 32 GB as 2 sticks.

| Run | Budget | Result | Cause |
| --- | --- | --- | --- |
| 1 | 120M | 200 in 78 s, failed budget, fallback build | budget too low (cheapest set 205M); Digikala 429s in preload; both agent turns timed out |
| 2 | 300M | 200 in 90 s, failed memory_generation | 4 AI spec reads at once in preload: 1 answered, 3 hung 20-25 s; agent turns then timed out |
| 3 | 300M | 503 `ai_slow` in 35 s | relay stalled on both agent turns; no fallback |
| 4 | 300M | 200 in 34 s, passing, 298.6M | all fixes below |

Fixes:

- Hedged AI calls (`internal/interview/hedge.go`): the pick and each agent turn start a twin call after 12 s when the first has not answered; the first answer wins. Each call may run 35 s (raised from 22 s on 2026-12-11 so slower loop steps can finish). A twin takes AI budget like any call.
- Preload uses no AI: it remembers stored and Go-parsed specs; AI reads for the gaps happen only when the pick, `get_specs` or repair needs them.
- Relay calls in flight capped at 3 (was 4).
- When the agent loop gives no build, the single pick runs if there is time for it.
- Digikala client: at most 4 requests in flight; one retry after 429, honoring Retry-After (capped at 2 s).
- Graphics web lookups: card makers' pages often give only a recommended PSU, so the prompt allows the GPU maker's board power (nvidia.com / amd.com / intel.com). Verified live: ASUS Dual RTX 3050 V2 → 130 W from nvidia.com.

Still seen: the relay stalls on some single calls (a request that answers in 7 s on one try can hang 90 s on another). Hedging and the fallbacks hide this, but it costs extra calls.

## Web lookup first, chip power, background fill (2026-12-11)

- Spec order: stored specs → Go parse of the Digikala table → graphics chip power → maker-site web lookup (inline for the builder and the agent's `get_specs`, queued for interview reads that cannot wait) → AI read of the Digikala table, only for fields a table can hold. A graphics card's board power is never read from the table.
- `gpu_chip_power` (migration 010) keeps board power per chip and memory size (`rtx 3050 6gb` 70 W, `rtx 3050 8gb` 130 W), saved only from nvidia.com, amd.com or intel.com.
- Interview previews queue web lookups for candidates with missing fields; one background worker fills them. A lookup that found nothing is not repeated for 24 h (in memory).
- The fallback single pick runs when at least 10 s are left.
- Live: first interview 33 s, passing, RTX 3050 at 130 W from nvidia.com; the same interview again took 16 s with no AI table reads.

## Stored lookup misses and Digikala fallback (2026-12-11)

- `digikala_parts.web_miss_at` / `web_miss_key` (migration 011): a maker-site lookup that found nothing is stored with the part and not repeated for 30 days, or until the allowed-site list changes (the key is a fingerprint of the list).
- After a miss, the background queue reads Digikala's own table for the gaps, once (`table_read_at`), including a graphics card's board power. A table read that ran is not repeated by later interviews.
- Live: unbranded A200 cooler — web found nothing, Digikala's table gave its sockets; both marks stored.
