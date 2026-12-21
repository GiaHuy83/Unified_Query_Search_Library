package meilisearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
)

// Config configures the Meilisearch HTTP client.
type Config struct {
	Host    string        // e.g. "https://meili.example.com" or "http://localhost:7700"
	APIKey  string        // Search or Master API key
	Timeout time.Duration // Default: 2s (for fast fallback)
}

// SearchPayload is the Meilisearch POST /indexes/{index}/search request body.
// Uses `hitsPerPage` + `page` so Meilisearch computes exact `totalHits` & `totalPages`.
type SearchPayload struct {
	Q           string   `json:"q"`
	Filter      string   `json:"filter,omitempty"`
	Sort        []string `json:"sort,omitempty"`
	Page        int      `json:"page"`
	HitsPerPage int      `json:"hitsPerPage"`
}

// Adapter implements query.QueryExecutor[T] backed by Meilisearch's REST API.
type Adapter[T any] struct {
	cfg        Config
	httpClient *http.Client
}

// NewAdapter creates a MeilisearchAdapter.
func NewAdapter[T any](cfg Config, httpClient *http.Client) *Adapter[T] {
	cfg.Host = strings.TrimRight(strings.TrimSpace(cfg.Host), "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Second
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.Timeout}
	}
	return &Adapter[T]{cfg: cfg, httpClient: httpClient}
}

// BuildPayload translates a validated QuerySpec + QuerySchema into a Meilisearch SearchPayload.
func BuildPayload(spec query.QuerySpec, schema query.QuerySchema) (*SearchPayload, error) {
	if err := query.ValidateAndNormalize(&spec, schema); err != nil {
		return nil, err
	}

	var exprs []string
	for _, f := range spec.Filters {
		_, def, _ := schema.SQLColumnForFilter(f.Field)
		expr, err := buildFilterExpr(f.Field, f.Operator, def.Type, f.Value)
		if err != nil {
			return nil, err
		}
		exprs = append(exprs, expr)
	}

	sorts := spec.Sorts
	if len(sorts) == 0 {
		sorts = schema.DefaultSort
	}
	var sortArr []string
	for _, sr := range sorts {
		if _, ok := schema.SQLColumnForSort(sr.Field); !ok {
			continue
		}
		dir := "asc"
		if sr.Direction == query.SortDesc {
			dir = "desc"
		}
		sortArr = append(sortArr, sr.Field+":"+dir)
	}

	return &SearchPayload{
		Q:           spec.Q,
		Filter:      strings.Join(exprs, " AND "),
		Sort:        sortArr,
		Page:        spec.Page,
		HitsPerPage: spec.Limit,
	}, nil
}

// Execute calls Meilisearch POST /indexes/{schema.Index}/search and decodes into PagedResult[T].
func (a *Adapter[T]) Execute(ctx context.Context, spec query.QuerySpec, schema query.QuerySchema) (*query.PagedResult[T], error) {
	if a.cfg.Host == "" {
		return nil, fmt.Errorf("meilisearch host is not configured")
	}
	index := strings.TrimSpace(schema.Index)
	if index == "" {
		return nil, &query.ValidationError{Message: "schema.Index is required for meilisearch"}
	}

	payload, err := BuildPayload(spec, schema)
	if err != nil {
		return nil, err
	}

	rawReq, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf("%s/indexes/%s/search", a.cfg.Host, index)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.cfg.APIKey)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("meilisearch request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("meilisearch read failed: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("meilisearch HTTP %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Hits               []T   `json:"hits"`
		TotalHits          int64 `json:"totalHits"`
		EstimatedTotalHits int64 `json:"estimatedTotalHits"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("meilisearch decode failed: %w", err)
	}

	total := parsed.TotalHits
	if total == 0 && parsed.EstimatedTotalHits > 0 {
		total = parsed.EstimatedTotalHits
	}

	spec.Normalize()
	return query.NewPagedResult(parsed.Hits, spec.Page, spec.Limit, total, "meilisearch", false), nil
}

func buildFilterExpr(field string, op query.Operator, ft query.FieldType, val any) (string, error) {
	switch op {
	case query.OpEq:
		return fmt.Sprintf("%s = %s", field, formatMeiliValue(ft, val)), nil
	case query.OpNeq:
		return fmt.Sprintf("%s != %s", field, formatMeiliValue(ft, val)), nil
	case query.OpGt:
		return fmt.Sprintf("%s > %s", field, formatMeiliValue(ft, val)), nil
	case query.OpGte:
		return fmt.Sprintf("%s >= %s", field, formatMeiliValue(ft, val)), nil
	case query.OpLt:
		return fmt.Sprintf("%s < %s", field, formatMeiliValue(ft, val)), nil
	case query.OpLte:
		return fmt.Sprintf("%s <= %s", field, formatMeiliValue(ft, val)), nil
	case query.OpIn:
		arr := val.([]any)
		parts := make([]string, len(arr))
		for i, v := range arr {
			parts[i] = formatMeiliValue(ft, v)
		}
		return fmt.Sprintf("%s IN [%s]", field, strings.Join(parts, ", ")), nil
	case query.OpBetween:
		arr := val.([]any)
		return fmt.Sprintf("%s %s TO %s", field, formatMeiliValue(ft, arr[0]), formatMeiliValue(ft, arr[1])), nil
	default:
		return "", &query.ValidationError{Field: field, Message: fmt.Sprintf("unsupported operator %q", op)}
	}
}

func formatMeiliValue(ft query.FieldType, v any) string {
	switch ft {
	case query.TypeNumber:
		if f, ok := v.(float64); ok {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		return fmt.Sprint(v)
	case query.TypeBoolean:
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b)
		}
		return fmt.Sprint(v)
	case query.TypeDate:
		if t, ok := v.(time.Time); ok {
			return strconv.FormatInt(t.Unix(), 10)
		}
		return quoteMeiliString(fmt.Sprint(v))
	default:
		return quoteMeiliString(fmt.Sprint(v))
	}
}

func quoteMeiliString(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}
