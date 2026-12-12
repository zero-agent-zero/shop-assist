# Interview tool loop: ideas (draft, not agreed)

Status: brainstorm, 2026-12-10. The design is now `2026-12-10-interview-tool-loop-design.md`.

## Problem with today's flow

`internal/interview` runs: Digikala search per slot → one AI pick from **titles and prices only** →
AI spec read per picked part → Go compatibility check → Go repair (at most 3 extra reads,
`maxRepairReads`). The AI picks without seeing specs, so mismatches are common, repair is
limited, and every step waits on the one before it (20–40 s).

## Idea A: Go spec parser first (foundation)

Digikala's spec table (`pricing.ProductSpecs.Rows`) is key/value. Map the common rows
(socket, DDR type, form factor, wattage, sockets list) in Go, with no AI. The AI reads only the fields
Go could not. This cuts most spec-read AI calls and makes everything below fast.

## Idea B: specs before the pick

Read candidate specs (Go parser, then cache, then AI) before the pick and put the key
fields into `pickPayload` next to title and price. Go drops impossible combinations
before the AI sees them.

## Idea C: agent loop with tool calls (owner's direction)

`internal/llm/client.go` already supports `Tool` / `ToolCalls`. Give the AI tools that Go
runs:

| Tool | Go returns |
|---|---|
| `search_digikala(category, query, max_price)` | In-stock results: title, price, Go-parsed key specs |
| `get_specs(ids[])` | Full specs for several parts in one call; cache when fresh, otherwise read and save |
| `check_build(picks)` | Go's compatibility and budget verdict: failures, total, over-budget amount |

Loop: search (parallel calls) → pick → `check_build` → on a failure, search again with a
better query (e.g. "AM5 motherboard") → finish only when Go passes or turns run out.

- Compatibility stays in Go: `check_build` is the gate, and the final build must pass it.
- Guardrails: about 5 turns at most, cap on AI and tool calls (like `aiBudget`), a time limit,
  small tool results, progress streamed to the UI.
- Fallback: if the loop runs out of turns or time, use today's pipeline (one pick, then Go repair).
- To check: whether the `dev.xaviro.ir` relay passes `tools` and parallel tool calls through.

## Idea D: web search to confirm specs (owner's addition, being worked out)

A `web_search` / `fetch_page` tool so the AI can look up a part's maker specs when
Digikala's table is missing a field or contradicts itself. See the notes in the
conversation of 2026-12-10; to be expanded by the owner.

### Relay test, 2026-12-10 (`dev.xaviro.ir/v1`, model from `OPENAI_MODEL`)

| Test | Result |
|---|---|
| Responses API (`/v1/responses`) with built-in `{"type":"web_search"}` | Works. HTTP 200 in about 9 s. Searched `site:msi.com`, answered LGA1700 / DDR5 for MSI PRO B760M-A WIFI with the msi.com URL as a citation. |
| Chat Completions with function tools | Works. HTTP 200 in about 5 s, `finish_reason: tool_calls`, **3 parallel calls** in one turn. |
| Responses API: `web_search` plus our own function tool in one request | Works. HTTP 200 in about 10 s. From a Persian Digikala title it searched msi.com, then called `save_specs` with `AM5 / DDR5 / MATX` and the msi.com spec URL. |

So the relay does support built-in web search, and no separate search API is needed. Notes:
- The built-in search runs on the provider's side. We don't see the pages, only the answer and its citation URLs. Go must still validate the returned values (`NormalizeSpecs`) and store the source URL.
- Our client (`internal/llm`) speaks Chat Completions only; this would need a Responses API call path.
- Untested so far: domain filters (`allowed_domains`), cost per search on the relay, behavior on rate limits.
- In the parallel-call test the model wrote English queries; Digikala queries may need to be in Persian.

## Other ideas

- Stream progress (server-sent events): searching, reading specs, checking.
- Warm the spec cache in the background for top search results (`specverify.Learner`).
- When a brand or size is not available, offer the closest alternative instead of an error.
- Show AI-read fields (`AIFields`) in the UI so the user can edit them.

Suggested order: A → B/C → D.
