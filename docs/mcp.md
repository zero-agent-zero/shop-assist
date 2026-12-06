# Shop Assist MCP server

Shop Assist ships a [Model Context Protocol](https://modelcontextprotocol.io) server in the same binary as the web app. An MCP client such as Claude Desktop, Claude Code or Cursor can then search the parts catalog, load the ready builds and check a build against the same rules the website uses.

All tools are read-only. They never touch accounts, saved builds or prices stored on the server.

## Tools

| Tool | What it does |
| --- | --- |
| `list_categories` | Part categories in physical assembly order and the spec fields each uses |
| `search_parts` | Search the catalog by category, text, socket or memory generation |
| `get_presets` | The ready builds (starter, compact, gaming, enthusiast) with their review and power estimate |
| `check_build` | Check a full or partial build: five compatibility rules, price total, power estimate and missing categories |
| `suggest_parts` | Catalog parts in one category that don't conflict with the parts already chosen |

Selections use the same shape as the web API: `{"category": "cpu", "catalogId": "amd-ryzen-5-7600"}` for a catalog part, or `{"category": "cpu", "customName": "…", "specs": {"socket": "AM5", "powerWatts": 120}}` for a part that is not in the catalog. `priceTomans` is optional on both.

## Run it locally over stdio (recommended)

The stdio server reads the catalog compiled into the binary, so it needs no database and no environment variables.

From a checkout with Go installed:

```sh
go run ./cmd/shop-assist mcp
# or build once and point your client at the binary
go build -o bin/shop-assist ./cmd/shop-assist && ./bin/shop-assist mcp
```

From the Docker image:

```sh
docker compose build app
docker run -i --rm shop-assist:local mcp
```

### Claude Desktop

Add one of these to `claude_desktop_config.json` (Settings → Developer → Edit config), then restart Claude Desktop.

```json
{
  "mcpServers": {
    "shop-assist": {
      "command": "/absolute/path/to/shop-assist/bin/shop-assist",
      "args": ["mcp"]
    }
  }
}
```

```json
{
  "mcpServers": {
    "shop-assist": {
      "command": "docker",
      "args": ["run", "-i", "--rm", "shop-assist:local", "mcp"]
    }
  }
}
```

### Claude Code

```sh
claude mcp add shop-assist -- /absolute/path/to/shop-assist/bin/shop-assist mcp
```

## Run it over HTTP

Set `MCP_HTTP=true` and the running app also serves the Streamable HTTP transport at `PUBLIC_ORIGIN/mcp`, using the live database catalog. With the local defaults that is `http://127.0.0.1:3000/mcp`.

- The endpoint is stateless and answers each POST with a JSON response. GET returns 405 because the server never pushes messages.
- Requests that carry a browser `Origin` header must match `PUBLIC_ORIGIN`. This blocks DNS-rebinding attacks from web pages. Command-line clients send no Origin header and are accepted.
- The endpoint has no authentication. It only exposes public catalog data, but keep it off (`MCP_HTTP=false`) on public servers unless you need it.

Quick check:

```sh
curl -s http://127.0.0.1:3000/mcp -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_build","arguments":{"selections":[{"category":"cpu","catalogId":"intel-core-i5-14400f"},{"category":"motherboard","catalogId":"asrock-b650m-pro-rs"}]}}}'
```

The reply reports `cpu_socket` as a `mismatch` (LGA1700 processor, AM5 board).

## Digikala prices

The web app can now price a part from Digikala: the Go server searches Digikala's (unofficial) API, signs each quote, and saves the price with its source and time. See the Digikala section of [deployment.md](deployment.md) for the settings. The MCP server is unchanged: it serves only the curated catalog and does not look up or return Digikala prices. The reviews that `check_build` and `get_presets` return include a `prices` breakdown, and every price in it is manual: MCP never returns Digikala prices.
