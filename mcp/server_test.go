package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/GiaHuy83/Unified_Query_Search_Library/mcp"
)

func TestMCP_StdioTools(t *testing.T) {
	srv := mcp.NewServer(mcp.Config{GuidePath: "../AI_GUIDE.md", MCPGuidePath: "../MCP_GUIDE.md"})

	input := bytes.NewBufferString(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"build_postgres_sql","arguments":{"spec":{"q":"laptop","filters":[{"field":"price","operator":"gte","value":500}],"page":1,"limit":20},"schema":{"Table":"public.products","FilterableFields":{"price":{"Type":"number"}},"SearchableFields":["name"]}}}}` + "\n",
	)
	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), input, &out); err != nil {
		t.Fatalf("ServeStdio failed: %v", err)
	}

	lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSON-RPC responses, got %d: %s", len(lines), out.String())
	}

	var resp3 map[string]any
	if err := json.Unmarshal(lines[2], &resp3); err != nil {
		t.Fatalf("unmarshal response 3: %v", err)
	}
	if resp3["error"] != nil {
		t.Fatalf("unexpected RPC error: %v", resp3["error"])
	}
}
