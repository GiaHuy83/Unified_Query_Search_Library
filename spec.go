package query

// Operator represents a supported filter comparison operator.
type Operator string

const (
	OpEq      Operator = "eq"
	OpNeq     Operator = "neq"
	OpGt      Operator = "gt"
	OpGte     Operator = "gte"
	OpLt      Operator = "lt"
	OpLte     Operator = "lte"
	OpIn      Operator = "in"
	OpBetween Operator = "between"
)

// IsValid returns true if the operator is one of the 8 supported operators.
func (o Operator) IsValid() bool {
	switch o {
	case OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpIn, OpBetween:
		return true
	default:
		return false
	}
}

// SortDirection represents ascending or descending sort order.
type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

// FilterRule defines a single dynamic filter predicate.
type FilterRule struct {
	Field    string   `json:"field"`
	Operator Operator `json:"operator"`
	Value    any      `json:"value"` // Scalar for eq/neq/gt/gte/lt/lte; []any for in; [min, max] (len 2) for between
}

// SortRule defines a single sort directive.
type SortRule struct {
	Field     string        `json:"field"`
	Direction SortDirection `json:"direction"`
}

// QuerySpec is the standardized query input model shared across Postgres and Meilisearch adapters.
type QuerySpec struct {
	Q       string       `json:"q,omitempty"`
	Filters []FilterRule `json:"filters,omitempty"`
	Sorts   []SortRule   `json:"sorts,omitempty"`
	Page    int          `json:"page"`
	Limit   int          `json:"limit"`
}

const (
	DefaultPage  = 1
	DefaultLimit = 20
	MaxLimit     = 100
)

// Normalize applies safe pagination defaults (Page >= 1, 1 <= Limit <= 100).
func (s *QuerySpec) Normalize() {
	if s.Page < 1 {
		s.Page = DefaultPage
	}
	if s.Limit <= 0 {
		s.Limit = DefaultLimit
	}
	if s.Limit > MaxLimit {
		s.Limit = MaxLimit
	}
}

// Offset returns the SQL OFFSET for the current Page and Limit.
func (s QuerySpec) Offset() int {
	page := s.Page
	if page < 1 {
		page = 1
	}
	limit := s.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	return (page - 1) * limit
}
