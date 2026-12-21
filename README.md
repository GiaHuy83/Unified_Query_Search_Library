# Unified Query & Search Library (Go 1.22)

Reusable Go shared library (`github.com/GiaHuy83/Unified_Query_Search_Library`) that translates a single standardized `QuerySpec` (search, dynamic filters, sorting, and exact total-count pagination) into **PostgreSQL** (`unaccent` + `ILIKE` / `pg_trgm`) or **Meilisearch**, with a **Smart Router & Automatic Fallback**.

## Features
- **Standardized `QuerySpec`**: `Q`, `Filters` (`eq`, `neq`, `gt`, `gte`, `lt`, `lte`, `in`, `between`), `Sorts` (`asc`/`desc`), `Page` (default 1), `Limit` (default 20, max 100), plus `ParseHTTPRequest(*http.Request)`.
- **Strict `FieldWhitelist` (`QuerySchema`)**: Rejects any non-whitelisted filter/sort field or invalid data type (`string`, `number`, `boolean`, `date`, `uuid`) with `*ValidationError` (`HTTP 400`) to prevent SQL Injection and unauthorized data probing.
- **`PostgresAdapter[T]`**: 100% parameterized SQL (`$1, $2, ...`), `unaccent(LOWER(...)) ILIKE` search across `searchable_fields`, exact `COUNT(*)` + paginated `SELECT`.
- **`MeilisearchAdapter[T]`**: Translates the exact same `QuerySpec` into Meilisearch `filter` expressions, `sort` arrays, and exhaustive `hitsPerPage`/`page` pagination.
- **Smart Router & Automatic Fallback**:
  - `Q == ""` → routes directly to PostgreSQL.
  - `Q != ""` → routes to Meilisearch (bounded timeout, default `2s`).
  - On timeout / 5xx / unreachable → logs a warning and falls back to PostgreSQL with `meta.engine_used = "postgres"` and `meta.fallback_triggered = true`.

## Install
```bash
go get github.com/GiaHuy83/Unified_Query_Search_Library
```

## Example Usage
```go
pg := postgres.NewAdapter[Product](db, scanProduct)
ms := meilisearch.NewAdapter[Product](meilisearch.Config{
    Host:    os.Getenv("MEILISEARCH_HOST"),
    APIKey:  os.Getenv("MEILISEARCH_API_KEY"),
    Timeout: 2 * time.Second,
}, nil)

rt := router.New[Product](pg, ms, 2*time.Second, slog.Default())
spec := query.ParseHTTPRequest(r)
result, err := rt.Execute(r.Context(), spec, productSchema)
```

## Run Tests
```bash
go test -v ./...
```
