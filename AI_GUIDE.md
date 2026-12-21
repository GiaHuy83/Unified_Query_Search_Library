# Unified Query & Search Library — AI Agent Integration Guide

Package: `github.com/GiaHuy83/Unified_Query_Search_Library` (Go 1.22).

## 1. Install
```bash
go get github.com/GiaHuy83/Unified_Query_Search_Library
```

## 2. Define a Strict FieldWhitelist (`QuerySchema`)
Every resource/table MUST register a `QuerySchema`. Any filter/sort field not in the whitelist is rejected with `*query.ValidationError` (`HTTP 400`).
```go
var ProductSchema = query.QuerySchema{
    Table:          "public.products",
    Index:          "products",
    SelectColumns:  []string{"id", "name", "price", "status", "created_at"},
    UnaccentSchema: "extensions", // Supabase installs unaccent in `extensions`
    FilterableFields: map[string]query.FieldDef{
        "price":      {Type: query.TypeNumber},
        "status":     {Type: query.TypeString},
        "in_stock":   {Type: query.TypeBoolean},
        "created_at": {Type: query.TypeDate},
        "tenant_id":  {Type: query.TypeUUID},
    },
    SortableFields:   map[string]string{"price": "price", "created_at": "created_at"},
    SearchableFields: []string{"name", "description"},
    DefaultSort:      []query.SortRule{{Field: "created_at", Direction: query.SortDesc}},
}
```

## 3. Wire PostgresAdapter + MeilisearchAdapter + Smart Router
```go
pg := postgres.NewAdapter[Product](db, scanProduct)
ms := meilisearch.NewAdapter[Product](meilisearch.Config{
    Host:    os.Getenv("MEILISEARCH_HOST"),
    APIKey:  os.Getenv("MEILISEARCH_API_KEY"),
    Timeout: 2 * time.Second,
}, nil)
rt := router.New[Product](pg, ms, 2*time.Second, slog.Default())

// Inside HTTP handler:
spec := query.ParseHTTPRequest(r)
result, err := rt.Execute(r.Context(), spec, ProductSchema)
```

## 4. Supported HTTP Query Syntax (`ParseHTTPRequest`)
- `?q=ao+thun` (routes to Meilisearch; falls back to Postgres `unaccent` + `ILIKE` on timeout/5xx)
- `?filter[price][between]=100,500&filter[status][in]=ACTIVE,SALE&filter[in_stock]=true`
- `?sort=-created_at,price&page=1&limit=20`
