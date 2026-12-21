package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
	"github.com/GiaHuy83/Unified_Query_Search_Library/meilisearch"
	"github.com/GiaHuy83/Unified_Query_Search_Library/router"
)

type item struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

type stubPostgresExecutor struct {
	calls int
}

func (s *stubPostgresExecutor) Execute(_ context.Context, spec query.QuerySpec, _ query.QuerySchema) (*query.PagedResult[item], error) {
	s.calls++
	return query.NewPagedResult([]item{{ID: "pg_1", Name: "From Postgres", Price: 100}}, spec.Page, spec.Limit, 1, "postgres", false), nil
}

func testSchema() query.QuerySchema {
	return query.QuerySchema{
		Table: "public.products",
		Index: "products",
		FilterableFields: map[string]query.FieldDef{
			"price":  {Type: query.TypeNumber},
			"status": {Type: query.TypeString},
		},
		SortableFields:   map[string]string{"price": "price"},
		SearchableFields: []string{"name"},
	}
}

func TestRouter_RoutesByQAndMeilisearchFilterTranslation(t *testing.T) {
	var captured meilisearch.SearchPayload
	meiliSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&captured)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"hits":      []item{{ID: "m_1", Name: "Laptop", Price: 1200}},
			"totalHits": 154,
		})
	}))
	defer meiliSrv.Close()

	pg := &stubPostgresExecutor{}
	ms := meilisearch.NewAdapter[item](meilisearch.Config{Host: meiliSrv.URL, APIKey: "k", Timeout: 2 * time.Second}, meiliSrv.Client())
	rt := router.New[item](pg, ms, 2*time.Second, nil)

	// 1. Empty Q -> routes directly to Postgres (fallback_triggered = false)
	r1, err := rt.Execute(context.Background(), query.QuerySpec{Page: 1, Limit: 20}, testSchema())
	if err != nil {
		t.Fatalf("empty Q failed: %v", err)
	}
	if r1.Meta.EngineUsed != "postgres" || r1.Meta.FallbackTriggered || pg.calls != 1 {
		t.Fatalf("expected direct postgres route, got %+v calls=%d", r1.Meta, pg.calls)
	}

	// 2. Non-empty Q -> routes to Meilisearch with translated filters & exact pagination
	r2, err := rt.Execute(context.Background(), query.QuerySpec{
		Q: "laptop",
		Filters: []query.FilterRule{
			{Field: "price", Operator: query.OpBetween, Value: []any{500, 2000}},
			{Field: "status", Operator: query.OpIn, Value: []any{"ACTIVE", "FEATURED"}},
		},
		Sorts: []query.SortRule{{Field: "price", Direction: query.SortAsc}},
		Page:  1,
		Limit: 20,
	}, testSchema())
	if err != nil {
		t.Fatalf("meilisearch route failed: %v", err)
	}
	if r2.Meta.EngineUsed != "meilisearch" || r2.Meta.FallbackTriggered {
		t.Fatalf("expected meilisearch without fallback, got %+v", r2.Meta)
	}
	if r2.Pagination.TotalItems != 154 || r2.Pagination.TotalPages != 8 || !r2.Pagination.HasNext {
		t.Fatalf("unexpected pagination: %+v", r2.Pagination)
	}
	wantFilter := `price 500 TO 2000 AND status IN ["ACTIVE", "FEATURED"]`
	if captured.Filter != wantFilter {
		t.Fatalf("meilisearch filter = %q, want %q", captured.Filter, wantFilter)
	}
}

func TestRouter_AutomaticFallbackOnMeilisearchTimeout(t *testing.T) {
	slowMeili := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowMeili.Close()

	pg := &stubPostgresExecutor{}
	ms := meilisearch.NewAdapter[item](meilisearch.Config{Host: slowMeili.URL, Timeout: 50 * time.Millisecond}, nil)
	rt := router.New[item](pg, ms, 50*time.Millisecond, nil)

	res, err := rt.Execute(context.Background(), query.QuerySpec{Q: "shoes", Page: 1, Limit: 20}, testSchema())
	if err != nil {
		t.Fatalf("expected fallback to succeed, got err: %v", err)
	}
	if res.Meta.EngineUsed != "postgres" || !res.Meta.FallbackTriggered {
		t.Fatalf("expected fallback_triggered=true with engine=postgres, got %+v", res.Meta)
	}
}
