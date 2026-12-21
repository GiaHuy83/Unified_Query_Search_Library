package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
	"github.com/GiaHuy83/Unified_Query_Search_Library/meilisearch"
	"github.com/GiaHuy83/Unified_Query_Search_Library/postgres"
)

const protocolVersion = "2024-11-05"

// Config configures paths to documentation resources served by the MCP server.
type Config struct {
	GuidePath    string
	MCPGuidePath string
}

// Server implements a Model Context Protocol (MCP) JSON-RPC 2.0 server over stdio
// so AI Agents can understand, validate, and generate Postgres/Meilisearch queries
// using github.com/GiaHuy83/Unified_Query_Search_Library.
type Server struct {
	cfg Config
}

func NewServer(cfg Config) *Server {
	if cfg.GuidePath == "" {
		cfg.GuidePath = "AI_GUIDE.md"
	}
	if cfg.MCPGuidePath == "" {
		cfg.MCPGuidePath = "MCP_GUIDE.md"
	}
	return &Server{cfg: cfg}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeStdio runs newline-delimited JSON-RPC 2.0 over stdin/stdout.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}})
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		if err := enc.Encode(s.HandleRequest(req)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// HandleRequest processes a single MCP JSON-RPC 2.0 request.
func (s *Server) HandleRequest(req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}},
				"serverInfo":      map[string]any{"name": "unified-query-mcp", "version": "1.0.0"},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": toolDefinitions()}}
	case "tools/call":
		return s.handleToolCall(req)
	case "resources/list":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resources": resourceDefinitions()}}
	case "resources/read":
		return s.handleResourceRead(req)
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func toolDefinitions() []map[string]any {
	specSchemaProps := map[string]any{
		"spec":   map[string]any{"type": "object", "description": "QuerySpec JSON ({q, filters, sorts, page, limit})"},
		"schema": map[string]any{"type": "object", "description": "QuerySchema JSON ({Table, Index, SelectColumns, FilterableFields, SortableFields, SearchableFields, UnaccentSchema})"},
	}
	return []map[string]any{
		{
			"name":        "validate_query_spec",
			"description": "Validate a QuerySpec against a FieldWhitelist QuerySchema (returns normalized spec or 400 ValidationError).",
			"inputSchema": map[string]any{"type": "object", "properties": specSchemaProps, "required": []string{"spec", "schema"}},
		},
		{
			"name":        "build_postgres_sql",
			"description": "Translate a QuerySpec + QuerySchema into parameterized PostgreSQL COUNT(*) and SELECT SQL queries (with unaccent + ILIKE).",
			"inputSchema": map[string]any{"type": "object", "properties": specSchemaProps, "required": []string{"spec", "schema"}},
		},
		{
			"name":        "build_meilisearch_payload",
			"description": "Translate a QuerySpec + QuerySchema into a Meilisearch /search JSON payload (filter, sort, page, hitsPerPage).",
			"inputSchema": map[string]any{"type": "object", "properties": specSchemaProps, "required": []string{"spec", "schema"}},
		},
		{
			"name":        "get_integration_guide",
			"description": "Return AI_GUIDE.md with complete Go integration instructions for Unified Query & Search Library.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func resourceDefinitions() []map[string]any {
	return []map[string]any{
		{"uri": "query://guide/ai", "name": "Unified Query Library AI Guide", "mimeType": "text/markdown"},
		{"uri": "query://guide/mcp", "name": "Unified Query Library MCP Guide", "mimeType": "text/markdown"},
	}
}

func (s *Server) handleResourceRead(req rpcRequest) rpcResponse {
	var params struct{ URI string `json:"uri"` }
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}
	}
	var path string
	switch params.URI {
	case "query://guide/ai":
		path = s.cfg.GuidePath
	case "query://guide/mcp":
		path = s.cfg.MCPGuidePath
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown resource URI"}}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: err.Error()}}
	}
	return rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]any{"contents": []map[string]any{{"uri": params.URI, "mimeType": "text/markdown", "text": string(data)}}},
	}
}

func (s *Server) handleToolCall(req rpcRequest) rpcResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid tool call"}}
	}

	var text string
	var isErr bool

	switch params.Name {
	case "validate_query_spec":
		var args struct {
			Spec   query.QuerySpec   `json:"spec"`
			Schema query.QuerySchema `json:"schema"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			text, isErr = err.Error(), true
		} else if err := query.ValidateAndNormalize(&args.Spec, args.Schema); err != nil {
			text, isErr = err.Error(), true
		} else {
			b, _ := json.MarshalIndent(map[string]any{"valid": true, "normalized_spec": args.Spec}, "", "  ")
			text = string(b)
		}
	case "build_postgres_sql":
		var args struct {
			Spec   query.QuerySpec   `json:"spec"`
			Schema query.QuerySchema `json:"schema"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			text, isErr = err.Error(), true
		} else if built, err := postgres.BuildSQL(args.Spec, args.Schema); err != nil {
			text, isErr = err.Error(), true
		} else {
			b, _ := json.MarshalIndent(built, "", "  ")
			text = string(b)
		}
	case "build_meilisearch_payload":
		var args struct {
			Spec   query.QuerySpec   `json:"spec"`
			Schema query.QuerySchema `json:"schema"`
		}
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			text, isErr = err.Error(), true
		} else if payload, err := meilisearch.BuildPayload(args.Spec, args.Schema); err != nil {
			text, isErr = err.Error(), true
		} else {
			b, _ := json.MarshalIndent(payload, "", "  ")
			text = string(b)
		}
	case "get_integration_guide":
		data, err := os.ReadFile(s.cfg.GuidePath)
		if err != nil {
			text, isErr = err.Error(), true
		} else {
			text = string(data)
		}
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown tool: " + params.Name}}
	}

	return rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr},
	}
}
