package query_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
)

func sampleSchema() query.QuerySchema {
	return query.QuerySchema{
		Table: "public.products",
		Index: "products",
		FilterableFields: map[string]query.FieldDef{
			"price":      {Type: query.TypeNumber},
			"status":     {Type: query.TypeString},
			"in_stock":   {Type: query.TypeBoolean},
			"created_at": {Type: query.TypeDate},
			"tenant_id":  {Type: query.TypeUUID},
		},
		SortableFields: map[string]string{
			"price":      "price",
			"created_at": "created_at",
		},
		SearchableFields: []string{"name", "description"},
	}
}

func TestFieldWhitelist_RejectsSQLInjectionAndUnknownFields(t *testing.T) {
	schema := sampleSchema()

	// 1. Unknown filter field (SQLi attempt) -> 400 ValidationError
	spec := query.QuerySpec{
		Filters: []query.FilterRule{
			{Field: "1=1; DROP TABLE users;--", Operator: query.OpEq, Value: "x"},
		},
	}
	err := query.ValidateAndNormalize(&spec, schema)
	var valErr *query.ValidationError
	if !errors.As(err, &valErr) || valErr.HTTPStatus() != http.StatusBadRequest {
		t.Fatalf("expected 400 ValidationError for non-whitelisted filter, got %v", err)
	}

	// 2. Unknown sort field -> 400 ValidationError
	spec2 := query.QuerySpec{
		Sorts: []query.SortRule{{Field: "password_hash", Direction: query.SortDesc}},
	}
	if err := query.ValidateAndNormalize(&spec2, schema); !errors.As(err, &valErr) {
		t.Fatalf("expected 400 ValidationError for non-whitelisted sort, got %v", err)
	}

	// 3. Invalid UUID -> 400 ValidationError
	spec3 := query.QuerySpec{
		Filters: []query.FilterRule{{Field: "tenant_id", Operator: query.OpEq, Value: "not-a-uuid"}},
	}
	if err := query.ValidateAndNormalize(&spec3, schema); !errors.As(err, &valErr) {
		t.Fatalf("expected 400 ValidationError for invalid UUID, got %v", err)
	}
}

func TestPaginationMathAndHTTPBinding(t *testing.T) {
	res := query.NewPagedResult([]string{"a", "b"}, 1, 20, 154, "meilisearch", false)
	if res.Pagination.TotalPages != 8 || !res.Pagination.HasNext || res.Pagination.HasPrev {
		t.Fatalf("unexpected pagination: %+v", res.Pagination)
	}

	lastPage := query.NewPagedResult([]string{"z"}, 8, 20, 154, "postgres", true)
	if lastPage.Pagination.HasNext || !lastPage.Pagination.HasPrev || !lastPage.Meta.FallbackTriggered {
		t.Fatalf("unexpected last page: %+v %+v", lastPage.Pagination, lastPage.Meta)
	}

	req := httptest.NewRequest(http.MethodGet, "/products?q=ao+thun&filter[price][between]=100,500&filter[status][in]=ACTIVE,SALE&sort=-created_at,price&page=2&limit=500", nil)
	spec := query.ParseHTTPRequest(req)
	if spec.Q != "ao thun" || spec.Page != 2 || spec.Limit != query.MaxLimit {
		t.Fatalf("unexpected parsed spec: %+v", spec)
	}
	if len(spec.Sorts) != 2 || spec.Sorts[0].Field != "created_at" || spec.Sorts[0].Direction != query.SortDesc {
		t.Fatalf("unexpected parsed sorts: %+v", spec.Sorts)
	}
}
