package query

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var filterParamRe = regexp.MustCompile(`^filter\[([a-zA-Z0-9_.-]+)\](?:\[([a-zA-Z]+)\])?$`)

// ParseHTTPRequest extracts a QuerySpec from standard REST query parameters:
//   - ?q=keyword
//   - ?filter[price][gte]=100&filter[status][in]=ACTIVE,PAID&filter[category]=shoes
//   - ?sort=-created_at,price
//   - ?page=1&limit=20
func ParseHTTPRequest(r *http.Request) QuerySpec {
	q := r.URL.Query()
	spec := QuerySpec{
		Q: strings.TrimSpace(q.Get("q")),
	}

	if p, err := strconv.Atoi(q.Get("page")); err == nil {
		spec.Page = p
	}
	if l, err := strconv.Atoi(q.Get("limit")); err == nil {
		spec.Limit = l
	}

	if sortRaw := strings.TrimSpace(q.Get("sort")); sortRaw != "" {
		for _, part := range strings.Split(sortRaw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			dir := SortAsc
			field := part
			if strings.HasPrefix(part, "-") {
				dir = SortDesc
				field = strings.TrimPrefix(part, "-")
			} else if strings.HasPrefix(part, "+") {
				field = strings.TrimPrefix(part, "+")
			}
			spec.Sorts = append(spec.Sorts, SortRule{Field: field, Direction: dir})
		}
	}

	for key, vals := range q {
		m := filterParamRe.FindStringSubmatch(key)
		if len(m) < 2 || len(vals) == 0 {
			continue
		}
		field := m[1]
		op := OpEq
		if len(m) >= 3 && m[2] != "" {
			op = Operator(strings.ToLower(m[2]))
		}
		var val any = vals[0]
		if op == OpIn || op == OpBetween {
			parts := strings.Split(vals[0], ",")
			arr := make([]any, 0, len(parts))
			for _, p := range parts {
				arr = append(arr, strings.TrimSpace(p))
			}
			val = arr
		}
		spec.Filters = append(spec.Filters, FilterRule{Field: field, Operator: op, Value: val})
	}

	spec.Normalize()
	return spec
}
