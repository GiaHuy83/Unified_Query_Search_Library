# Unified Query & Search Library — MCP Server Guide

Build the local stdio MCP server so AI agents can validate `QuerySpec` payloads, preview generated parameterized PostgreSQL SQL & Meilisearch filter JSON, and read integration guides:

```bash
go build -o bin/unified-query-mcp ./cmd/mcp
```

Add to your IDE `mcp.json` (see `mcp.example.json`):
```json
{
  "mcpServers": {
    "unified-query": {
      "command": "/path/to/bin/unified-query-mcp"
    }
  }
}
```

## Available MCP Tools
- `validate_query_spec` — Validate `QuerySpec` against `QuerySchema` whitelist
- `build_postgres_sql` — Preview parameterized PostgreSQL `COUNT(*)` + `SELECT` SQL
- `build_meilisearch_payload` — Preview Meilisearch `/search` JSON payload
- `get_integration_guide` — Read `AI_GUIDE.md`
