package postgres_test

import (
	"strings"
	"testing"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
	"github.com/GiaHuy83/Unified_Query_Search_Library/postgres"
)

func TestBuildSQL_ParameterizedUnaccentAndAllOperators(t *testing.T) {
	schema := query.QuerySchema{
		Table:          "payments.transactions",
		SelectColumns:  []string{"id", "amount", "status", "created_at"},
		UnaccentSchema: "extensions",
		FilterableFields: map[string]query.FieldDef{
			"amount":     {Type: query.TypeNumber},
			"status":     {Type: query.TypeString},
			"created_at": {Type: query.TypeDate},
		},
		SortableFields: map[string]string{
			"amount":     "amount",
			"created_at": "created_at",
		},
		SearchableFields: []string{"merchant_order_id", "description"},
	}

	spec := query.QuerySpec{
		Q: "cà phê",
		Filters: []query.FilterRule{
			{Field: "amount", Operator: query.OpBetween, Value: []any{10000, 500000}},
			{Field: "status", Operator: query.OpIn, Value: []any{"SUCCEEDED", "PENDING"}},
		},
		Sorts: []query.SortRule{
			{Field: "created_at", Direction: query.SortDesc},
		},
		Page:  2,
		Limit: 25,
	}

	built, err := postgres.BuildSQL(spec, schema)
	if err != nil {
		t.Fatalf("BuildSQL failed: %v", err)
	}

	if !strings.Contains(built.SelectQuery, "extensions.unaccent(LOWER(CAST(merchant_order_id AS TEXT))) ILIKE extensions.unaccent(LOWER($1))") {
		t.Fatalf("expected unaccent ILIKE clause, got: %s", built.SelectQuery)
	}
	if !strings.Contains(built.SelectQuery, "amount BETWEEN $2 AND $3") {
		t.Fatalf("expected BETWEEN clause, got: %s", built.SelectQuery)
	}
	if !strings.Contains(built.SelectQuery, "status IN ($4, $5)") {
		t.Fatalf("expected IN clause, got: %s", built.SelectQuery)
	}
	if !strings.Contains(built.SelectQuery, "ORDER BY created_at DESC LIMIT $6 OFFSET $7") {
		t.Fatalf("expected ORDER BY + LIMIT/OFFSET, got: %s", built.SelectQuery)
	}
	if len(built.CountArgs) != 5 || len(built.SelectArgs) != 7 {
		t.Fatalf("unexpected arg counts: count=%d select=%d", len(built.CountArgs), len(built.SelectArgs))
	}
	if built.SelectArgs[5] != 25 || built.SelectArgs[6] != 25 {
		t.Fatalf("expected LIMIT=25 OFFSET=25, got %v %v", built.SelectArgs[5], built.SelectArgs[6])
	}
}
