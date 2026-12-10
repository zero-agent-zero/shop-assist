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
- [x] Refresh graphify and run the complete Docker suite. (Not yet done: check the live relay with explicit feature settings.)
