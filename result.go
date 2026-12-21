package query

import (
	"context"
	"math"
)

// Pagination holds exact total-count pagination metadata.
type Pagination struct {
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	TotalItems int64 `json:"total_items"`
	TotalPages int   `json:"total_pages"`
	HasNext    bool  `json:"has_next"`
	HasPrev    bool  `json:"has_prev"`
}

// QueryMeta reports which engine executed the query and whether fallback occurred.
type QueryMeta struct {
	EngineUsed        string `json:"engine_used"`
	FallbackTriggered bool   `json:"fallback_triggered"`
}

// PagedResult is the unified JSON response envelope returned by every QueryExecutor.
type PagedResult[T any] struct {
	Items      []T        `json:"items"`
	Pagination Pagination `json:"pagination"`
	Meta       QueryMeta  `json:"meta"`
}

// NewPagedResult computes exact total_pages, has_next, and has_prev from totalItems.
func NewPagedResult[T any](items []T, page, limit int, totalItems int64, engine string, fallback bool) *PagedResult[T] {
	if items == nil {
		items = []T{}
	}
	if page < 1 {
		page = DefaultPage
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	totalPages := 0
	if totalItems > 0 {
		totalPages = int(math.Ceil(float64(totalItems) / float64(limit)))
	}
	return &PagedResult[T]{
		Items: items,
		Pagination: Pagination{
			Page:       page,
			Limit:      limit,
			TotalItems: totalItems,
			TotalPages: totalPages,
			HasNext:    page < totalPages,
			HasPrev:    page > 1 && totalPages > 0,
		},
		Meta: QueryMeta{
			EngineUsed:        engine,
			FallbackTriggered: fallback,
		},
	}
}

// QueryExecutor is the Hexagonal Port implemented by PostgresAdapter, MeilisearchAdapter,
// future TypesenseAdapter, and the Smart Router.
type QueryExecutor[T any] interface {
	Execute(ctx context.Context, spec QuerySpec, schema QuerySchema) (*PagedResult[T], error)
}
