# Shop Assist

## Testing (current rule, open for a later decision)

- Verify features with **frontend Playwright tests only** (`web/e2e`, run by `make docker-test` or `npm run test:e2e --prefix web`).
- Go unit tests that already exist, or that a plan's TDD steps add, may stay, but don't spend time on the full Docker Go/PostgreSQL suite as the final check.
- **Decision pending:** whether to keep this rule or return to the full suite (`go test ./...` with PostgreSQL plus Playwright). Ask the owner before changing it.

## Roadmap decisions (agreed 2026-12-06)

- Making the builder smarter is three projects, in this order:
  1. **Digikala pricing**: done, merged to main 2026-12-06. Still to do: confirm the client's field mapping with `DIGIKALA_LIVE=1 go test ./internal/shop/digikala -run TestLive` from a network that reaches Digikala. Spec `docs/specs/2026-12-06-digikala-pricing-design.md`, plan `docs/plans/2026-12-06-digikala-pricing.md`.
  2. **AI spec reading**: an OpenAI model extracts normalized specs (socket, memory type, wattage, etc.) from Digikala product pages, marked as AI-extracted and editable by the user.
  3. **AI needs interview**: the user answers guided steps (use, budget, tier, brands, priorities), and the LLM picks a build. Compatibility stays deterministic (Go rules), never decided by the LLM.
     - **Changed 2026-12-10 (owner):** interview build parts come only from live Digikala searches, not from the curated/seed catalog or other stored part rows. Part data we fetch updates what we store at once.
     - **Changed again 2026-12-10 (owner):** the seed catalog is to be removed, from the manual builder too. Part data grows in our database from Digikala, AI spec reads, web lookups and tool calls. Stored specs are reused with no expiry and given to the LLM directly instead of another tool call; prices are always live. Next: an AI tool loop with Go-run tools and web spec lookup, interview deadline 90 s, web lookups whenever a needed field is missing. Spec `docs/specs/2026-12-10-interview-tool-loop-design.md`.
- **Multi-shop (owner, 2026-12-11):** add Technolife next to Digikala now (Rightech, Exo later). One part with one offer per shop listing (cheapest-shop comparison). Generic: a new shop adds a Go client and config, never a column or CHECK value. Old data may be dropped; don't write data-preserving migrations. Spec `docs/specs/2026-12-11-multi-shop-design.md`.
- **Token use:** prefer `rtk` for noisy commands (a project hook rewrites Bash commands through it), graphify lookups, quiet test reporters.
- Shop Assist is commercial. Don't use `digikala-mcp` / `iran-mcp` (PolyForm Noncommercial) or copy their code. We use our own Go Digikala client.
- OpenAI and Digikala each get a configurable base URL and an optional proxy. OpenAI blocks Iran, and Digikala may block foreign IPs.
- OpenAI access goes through an OpenAI-compatible relay: `OPENAI_BASE_URL=https://dev.xaviro.ir/v1` (owner-provided, 2026-12-07). The key goes in `OPENAI_API_KEY`, server-side only (`.env`, passed through `compose.yaml`). Never put it in the frontend, logs, `.env.example` or commits.

## graphify

This project has a knowledge graph at graphify-out/ with god nodes, community structure, and cross-file relationships.

Rules:
- **Always use graphify.** Every codebase question, exploration, plan, and code change starts with the graph (commands below), not with grep, glob or opening files. This holds for subagents too.
- If graphify-out/graph.json is missing, build it first with `graphify extract . --code-only` (local, no LLM), then `graphify cluster-only . --no-label` for GRAPH_REPORT.md.
- When graphify-out/graph.json exists, use the graph before your first grep, search or source-file read for a codebase question, and put this rule in every subagent prompt that explores code. For a precise structural lookup, run a terse `file:line` command — `graphify def NAME`, `graphify callers NAME` / `graphify callees NAME` (add `--depth 3` for callers of callers), `graphify chain FROM TO`, `graphify importers FILE`, `graphify tests NAME`, or `graphify outline FILE`; `callers` already cross-checks with rg, so do not grep again to confirm. Use `graphify query "<question>"` for a broad question about how a feature spans files. Read raw files only for the lines these commands point to. Use `graphify path "<A>" "<B>"` for relationships and `graphify explain "<concept>"` for focused concepts. When the answer is under a Markdown heading, `graphify section "<heading>"` prints that section's text, so the .md need not be opened. These return a scoped subgraph, usually much smaller than GRAPH_REPORT.md or raw grep output.
- If graphify-out/wiki/index.md exists, use it for broad navigation instead of raw source browsing.
- Read graphify-out/GRAPH_REPORT.md only for broad architecture review or when query/path/explain do not surface enough context.
- After modifying code, run `graphify update .` to keep the graph current (AST-only, no API cost).
- A committed graphify-out/graph.json is rewritten whole on every build, so a large diff to it in a pull request is expected. Do not flag it as churn or suggest skipping the graph rebuild or its hooks.
