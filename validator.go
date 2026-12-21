package query

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	validIdentRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*)?$`)
	uuidRe       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// ValidateAndNormalize checks QuerySpec against QuerySchema's FieldWhitelist,
// coerces filter values to their declared FieldType, and normalizes pagination.
// Rejects any non-whitelisted field or invalid operator/value with *ValidationError (HTTP 400).
func ValidateAndNormalize(spec *QuerySpec, schema QuerySchema) error {
	spec.Normalize()
	spec.Q = strings.TrimSpace(spec.Q)

	for i := range spec.Filters {
		f := &spec.Filters[i]
		f.Field = strings.TrimSpace(f.Field)
		f.Operator = Operator(strings.ToLower(strings.TrimSpace(string(f.Operator))))

		col, def, ok := schema.SQLColumnForFilter(f.Field)
		if !ok {
			return &ValidationError{Field: f.Field, Message: "field is not in filterable_fields whitelist"}
		}
		if !validIdentRe.MatchString(col) {
			return &ValidationError{Field: f.Field, Message: "invalid column identifier in schema"}
		}
		if !f.Operator.IsValid() {
			return &ValidationError{Field: f.Field, Message: fmt.Sprintf("unsupported operator %q", f.Operator)}
		}

		coerced, err := coerceFilterValue(f.Field, f.Operator, def.Type, f.Value)
		if err != nil {
			return err
		}
		f.Value = coerced
	}

	for i := range spec.Sorts {
		sr := &spec.Sorts[i]
		sr.Field = strings.TrimSpace(sr.Field)
		sr.Direction = SortDirection(strings.ToLower(strings.TrimSpace(string(sr.Direction))))
		if sr.Direction == "" {
			sr.Direction = SortAsc
		}
		if sr.Direction != SortAsc && sr.Direction != SortDesc {
			return &ValidationError{Field: sr.Field, Message: fmt.Sprintf("sort direction must be asc or desc, got %q", sr.Direction)}
		}
		col, ok := schema.SQLColumnForSort(sr.Field)
		if !ok {
			return &ValidationError{Field: sr.Field, Message: "field is not in sortable_fields whitelist"}
		}
		if !validIdentRe.MatchString(col) {
			return &ValidationError{Field: sr.Field, Message: "invalid sort column identifier in schema"}
		}
	}

	return nil
}

func coerceFilterValue(field string, op Operator, ft FieldType, raw any) (any, error) {
	switch op {
	case OpIn:
		slice, ok := toAnySlice(raw)
		if !ok || len(slice) == 0 {
			return nil, &ValidationError{Field: field, Message: "operator 'in' requires a non-empty array"}
		}
		out := make([]any, len(slice))
		for i, v := range slice {
			cv, err := coerceScalar(field, ft, v)
			if err != nil {
				return nil, err
			}
			out[i] = cv
		}
		return out, nil

	case OpBetween:
		if ft == TypeBoolean || ft == TypeUUID {
			return nil, &ValidationError{Field: field, Message: fmt.Sprintf("operator 'between' is not supported for type %s", ft)}
		}
		slice, ok := toAnySlice(raw)
		if !ok || len(slice) != 2 {
			return nil, &ValidationError{Field: field, Message: "operator 'between' requires exactly 2 values [min, max]"}
		}
		v1, err := coerceScalar(field, ft, slice[0])
		if err != nil {
			return nil, err
		}
		v2, err := coerceScalar(field, ft, slice[1])
		if err != nil {
			return nil, err
		}
		return []any{v1, v2}, nil

	case OpGt, OpGte, OpLt, OpLte:
		if ft == TypeBoolean || ft == TypeUUID {
			return nil, &ValidationError{Field: field, Message: fmt.Sprintf("operator %q is not supported for type %s", op, ft)}
		}
		return coerceScalar(field, ft, raw)

	default: // eq, neq
		return coerceScalar(field, ft, raw)
	}
}

func coerceScalar(field string, ft FieldType, raw any) (any, error) {
	if raw == nil {
		return nil, &ValidationError{Field: field, Message: "filter value cannot be null"}
	}
	switch ft {
	case TypeString:
		return fmt.Sprint(raw), nil

	case TypeNumber:
		switch v := raw.(type) {
		case int:
			return float64(v), nil
		case int64:
			return float64(v), nil
		case float64:
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return nil, &ValidationError{Field: field, Message: "invalid number"}
			}
			return v, nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				return nil, &ValidationError{Field: field, Message: fmt.Sprintf("expected number, got %q", v)}
			}
			return f, nil
		default:
			return nil, &ValidationError{Field: field, Message: "expected numeric value"}
		}

	case TypeBoolean:
		switch v := raw.(type) {
		case bool:
			return v, nil
		case string:
			b, err := strconv.ParseBool(strings.TrimSpace(strings.ToLower(v)))
			if err != nil {
				return nil, &ValidationError{Field: field, Message: fmt.Sprintf("expected boolean, got %q", v)}
			}
			return b, nil
		default:
			return nil, &ValidationError{Field: field, Message: "expected boolean value"}
		}

	case TypeDate:
		switch v := raw.(type) {
		case time.Time:
			return v.UTC(), nil
		case string:
			s := strings.TrimSpace(v)
			for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02"} {
				if t, err := time.Parse(layout, s); err == nil {
					return t.UTC(), nil
				}
			}
			return nil, &ValidationError{Field: field, Message: fmt.Sprintf("expected ISO-8601 date (RFC3339 or YYYY-MM-DD), got %q", s)}
		default:
			return nil, &ValidationError{Field: field, Message: "expected ISO-8601 date string"}
		}

	case TypeUUID:
		s := strings.TrimSpace(fmt.Sprint(raw))
		if !uuidRe.MatchString(s) {
			return nil, &ValidationError{Field: field, Message: fmt.Sprintf("expected valid UUID, got %q", s)}
		}
		return strings.ToLower(s), nil

	default:
		return nil, &ValidationError{Field: field, Message: fmt.Sprintf("unknown field type %q", ft)}
	}
}

func toAnySlice(raw any) ([]any, bool) {
	switch v := raw.(type) {
	case []any:
		return v, true
	case []string:
		out := make([]any, len(v))
		for i, s := range v {
			out[i] = s
		}
		return out, true
	case []int:
		out := make([]any, len(v))
		for i, n := range v {
			out[i] = n
		}
		return out, true
	case []float64:
		out := make([]any, len(v))
		for i, f := range v {
			out[i] = f
		}
		return out, true
	case string:
		parts := strings.Split(v, ",")
		out := make([]any, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		return out, len(out) > 0
	default:
		return nil, false
	}
}
