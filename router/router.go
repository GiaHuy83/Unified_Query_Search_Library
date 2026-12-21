package router

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
)

const DefaultSearchTimeout = 2 * time.Second

// Router implements query.QueryExecutor[T] with Smart Engine Routing and Automatic Fallback:
//   - If spec.Q is empty  -> routes directly to PrimaryDB (PostgresAdapter)
//   - If spec.Q is present -> routes to SearchEngine (MeilisearchAdapter) with a bounded timeout
//   - If SearchEngine times out or fails -> logs a warning and falls back to PrimaryDB
//     setting meta.engine_used = "postgres" and meta.fallback_triggered = true.
type Router[T any] struct {
	primaryDB     query.QueryExecutor[T]
	searchEngine  query.QueryExecutor[T]
	searchTimeout time.Duration
	logger        *slog.Logger
}

// New creates a Smart Router with Postgres primary and Meilisearch (or future Typesense) search engine.
func New[T any](
	primaryDB query.QueryExecutor[T],
	searchEngine query.QueryExecutor[T],
	searchTimeout time.Duration,
	logger *slog.Logger,
) *Router[T] {
	if searchTimeout <= 0 {
		searchTimeout = DefaultSearchTimeout
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Router[T]{
		primaryDB:     primaryDB,
		searchEngine:  searchEngine,
		searchTimeout: searchTimeout,
		logger:        logger,
	}
}

// Execute validates QuerySpec against QuerySchema, chooses the optimal engine,
// and performs automatic fallback on search engine failure/timeout.
func (r *Router[T]) Execute(ctx context.Context, spec query.QuerySpec, schema query.QuerySchema) (*query.PagedResult[T], error) {
	// Always validate against FieldWhitelist FIRST so 400 Bad Request is returned consistently.
	if err := query.ValidateAndNormalize(&spec, schema); err != nil {
		return nil, err
	}

	// No full-text keyword or no search engine configured -> go straight to Postgres.
	if strings.TrimSpace(spec.Q) == "" || r.searchEngine == nil {
		return r.primaryDB.Execute(ctx, spec, schema)
	}

	// Q is present -> try Meilisearch with bounded timeout (default 2s).
	searchCtx, cancel := context.WithTimeout(ctx, r.searchTimeout)
	res, err := r.searchEngine.Execute(searchCtx, spec, schema)
	cancel()
	if err == nil {
		return res, nil
	}

	// Never fall back on schema validation errors (400).
	var valErr *query.ValidationError
	if errors.As(err, &valErr) {
		return nil, err
	}

	r.logger.Warn("search engine failed or timed out; falling back to postgres",
		"index", schema.Index,
		"table", schema.Table,
		"timeout", r.searchTimeout.String(),
		"err", err,
	)

	fbRes, fbErr := r.primaryDB.Execute(ctx, spec, schema)
	if fbErr != nil {
		return nil, fbErr
	}
	fbRes.Meta.EngineUsed = "postgres"
	fbRes.Meta.FallbackTriggered = true
	return fbRes, nil
}
