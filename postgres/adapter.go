package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	query "github.com/GiaHuy83/Unified_Query_Search_Library"
)

var safeIdentRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)?$`)

// RowScanner scans a single *sql.Rows row into a typed domain struct T.
type RowScanner[T any] func(rows *sql.Rows) (T, error)

// BuiltSQL contains the fully parameterized SELECT and COUNT queries and their positional args.
type BuiltSQL struct {
	CountQuery  string
	CountArgs   []any
	SelectQuery string
	SelectArgs  []any
}

// Adapter implements query.QueryExecutor[T] backed by PostgreSQL (database/sql + lib/pq).
type Adapter[T any] struct {
	db      *sql.DB
	scanner RowScanner[T]
}

// NewAdapter creates a PostgresAdapter bound to db and a typed RowScanner[T].
func NewAdapter[T any](db *sql.DB, scanner RowScanner[T]) *Adapter[T] {
	return &Adapter[T]{db: db, scanner: scanner}
}

// BuildSQL translates a validated QuerySpec + QuerySchema into 100% parameterized PostgreSQL queries.
// For Q, uses `unaccent(LOWER(CAST(col AS TEXT))) ILIKE unaccent(LOWER($N))` across SearchableFields.
func BuildSQL(spec query.QuerySpec, schema query.QuerySchema) (*BuiltSQL, error) {
	if err := query.ValidateAndNormalize(&spec, schema); err != nil {
		return nil, err
	}
	if !safeIdentRe.MatchString(schema.Table) {
		return nil, &query.ValidationError{Message: fmt.Sprintf("invalid table identifier %q", schema.Table)}
	}

	selectCols := "*"
	if len(schema.SelectColumns) > 0 {
		for _, c := range schema.SelectColumns {
			if !safeIdentRe.MatchString(c) {
				return nil, &query.ValidationError{Message: fmt.Sprintf("invalid select column %q", c)}
			}
		}
		selectCols = strings.Join(schema.SelectColumns, ", ")
	}

	var whereClauses []string
	var args []any
	nextArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	// 1. Full-text / fuzzy substring search across SearchableFields using unaccent + ILIKE (pg_trgm compatible)
	if spec.Q != "" && len(schema.SearchableFields) > 0 {
		unaccentFn := "unaccent"
		if schema.UnaccentSchema != "" && safeIdentRe.MatchString(schema.UnaccentSchema) {
			unaccentFn = schema.UnaccentSchema + ".unaccent"
		}
		ph := nextArg("%" + spec.Q + "%")
		var orParts []string
		for _, col := range schema.SearchableFields {
			if !safeIdentRe.MatchString(col) {
				return nil, &query.ValidationError{Message: fmt.Sprintf("invalid searchable column %q", col)}
			}
			orParts = append(orParts, fmt.Sprintf("%s(LOWER(CAST(%s AS TEXT))) ILIKE %s(LOWER(%s))", unaccentFn, col, unaccentFn, ph))
		}
		whereClauses = append(whereClauses, "("+strings.Join(orParts, " OR ")+")")
	}

	// 2. Dynamic Filters (all fields already validated against FieldWhitelist)
	for _, f := range spec.Filters {
		col, _, _ := schema.SQLColumnForFilter(f.Field)
		switch f.Operator {
		case query.OpEq:
			whereClauses = append(whereClauses, fmt.Sprintf("%s = %s", col, nextArg(f.Value)))
		case query.OpNeq:
			whereClauses = append(whereClauses, fmt.Sprintf("%s <> %s", col, nextArg(f.Value)))
		case query.OpGt:
			whereClauses = append(whereClauses, fmt.Sprintf("%s > %s", col, nextArg(f.Value)))
		case query.OpGte:
			whereClauses = append(whereClauses, fmt.Sprintf("%s >= %s", col, nextArg(f.Value)))
		case query.OpLt:
			whereClauses = append(whereClauses, fmt.Sprintf("%s < %s", col, nextArg(f.Value)))
		case query.OpLte:
			whereClauses = append(whereClauses, fmt.Sprintf("%s <= %s", col, nextArg(f.Value)))
		case query.OpIn:
			vals := f.Value.([]any)
			phs := make([]string, len(vals))
			for i, v := range vals {
				phs[i] = nextArg(v)
			}
			whereClauses = append(whereClauses, fmt.Sprintf("%s IN (%s)", col, strings.Join(phs, ", ")))
		case query.OpBetween:
			vals := f.Value.([]any)
			whereClauses = append(whereClauses, fmt.Sprintf("%s BETWEEN %s AND %s", col, nextArg(vals[0]), nextArg(vals[1])))
		}
	}

	whereSQL := ""
	if len(whereClauses) > 0 {
		whereSQL = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	countArgs := make([]any, len(args))
	copy(countArgs, args)
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM %s%s", schema.Table, whereSQL)

	// 3. Sorting (whitelisted fields or schema.DefaultSort)
	sorts := spec.Sorts
	if len(sorts) == 0 {
		sorts = schema.DefaultSort
	}
	orderSQL := ""
	if len(sorts) > 0 {
		var orderParts []string
		for _, sr := range sorts {
			col, ok := schema.SQLColumnForSort(sr.Field)
			if !ok {
				continue
			}
			dir := "ASC"
			if sr.Direction == query.SortDesc {
				dir = "DESC"
			}
			orderParts = append(orderParts, fmt.Sprintf("%s %s", col, dir))
		}
		if len(orderParts) > 0 {
			orderSQL = " ORDER BY " + strings.Join(orderParts, ", ")
		}
	}

	// 4. Pagination (LIMIT / OFFSET)
	limitPH := nextArg(spec.Limit)
	offsetPH := nextArg(spec.Offset())
	selectQuery := fmt.Sprintf("SELECT %s FROM %s%s%s LIMIT %s OFFSET %s",
		selectCols, schema.Table, whereSQL, orderSQL, limitPH, offsetPH)

	return &BuiltSQL{
		CountQuery:  countQuery,
		CountArgs:   countArgs,
		SelectQuery: selectQuery,
		SelectArgs:  args,
	}, nil
}

// Execute runs both the exact COUNT(*) and paginated SELECT query against PostgreSQL.
func (a *Adapter[T]) Execute(ctx context.Context, spec query.QuerySpec, schema query.QuerySchema) (*query.PagedResult[T], error) {
	if a.db == nil || a.scanner == nil {
		return nil, fmt.Errorf("postgres adapter requires non-nil *sql.DB and RowScanner")
	}

	built, err := BuildSQL(spec, schema)
	if err != nil {
		return nil, err
	}
	spec.Normalize()

	var total int64
	if err := a.db.QueryRowContext(ctx, built.CountQuery, built.CountArgs...).Scan(&total); err != nil {
		return nil, fmt.Errorf("postgres count query failed: %w", err)
	}

	items := make([]T, 0, spec.Limit)
	if total > 0 {
		rows, err := a.db.QueryContext(ctx, built.SelectQuery, built.SelectArgs...)
		if err != nil {
			return nil, fmt.Errorf("postgres select query failed: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			item, err := a.scanner(rows)
			if err != nil {
				return nil, fmt.Errorf("postgres row scan failed: %w", err)
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return query.NewPagedResult(items, spec.Page, spec.Limit, total, "postgres", false), nil
}
