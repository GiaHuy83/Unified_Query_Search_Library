package query

import (
	"fmt"
	"net/http"
)

// FieldType defines the expected data type for a whitelisted field.
type FieldType string

const (
	TypeString  FieldType = "string"
	TypeNumber  FieldType = "number"
	TypeBoolean FieldType = "boolean"
	TypeDate    FieldType = "date"
	TypeUUID    FieldType = "uuid"
)

// FieldDef describes a whitelisted field's type and optional SQL column mapping.
type FieldDef struct {
	Type   FieldType // string | number | boolean | date | uuid
	Column string    // Optional SQL column name (defaults to field key if empty)
}

// QuerySchema is the FieldWhitelist security contract every resource/table must register.
// Any filter or sort field not explicitly listed here is rejected with HTTP 400.
type QuerySchema struct {
	Table            string              // Qualified Postgres table name (e.g. "payments.transactions")
	Index            string              // Meilisearch index UID (e.g. "transactions")
	SelectColumns    []string            // Explicit SELECT columns (e.g. []string{"id", "amount", "status"})
	FilterableFields map[string]FieldDef // Whitelist of allowed filter fields + types
	SortableFields   map[string]string   // Whitelist of allowed sort fields -> SQL column (empty = field key)
	SearchableFields []string            // Whitelist of SQL columns searched by Q (unaccent + ILIKE / pg_trgm)
	DefaultSort      []SortRule          // Applied when QuerySpec.Sorts is empty
	UnaccentSchema   string              // Postgres schema where unaccent() lives (e.g. "extensions" on Supabase; "" for public)
}

// SQLColumnForFilter returns the whitelisted SQL column for a filter field.
func (s QuerySchema) SQLColumnForFilter(field string) (string, FieldDef, bool) {
	def, ok := s.FilterableFields[field]
	if !ok {
		return "", FieldDef{}, false
	}
	col := def.Column
	if col == "" {
		col = field
	}
	return col, def, true
}

// SQLColumnForSort returns the whitelisted SQL column for a sort field.
func (s QuerySchema) SQLColumnForSort(field string) (string, bool) {
	col, ok := s.SortableFields[field]
	if !ok {
		return "", false
	}
	if col == "" {
		col = field
	}
	return col, true
}

// ValidationError represents a 400 Bad Request schema/whitelist violation.
type ValidationError struct {
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("invalid query parameter %q: %s", e.Field, e.Message)
	}
	return e.Message
}

// HTTPStatus returns 400 Bad Request so HTTP handlers can map it cleanly.
func (e *ValidationError) HTTPStatus() int {
	return http.StatusBadRequest
}
