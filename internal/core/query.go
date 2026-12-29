package core

import (
	"math"
	"strconv"
	"strings"
)

type pageParams struct {
	Page      int
	PerPage   int
	SkipTotal bool
}

func firstVal(q map[string][]string, key string) string {
	if vals := q[key]; len(vals) > 0 {
		return vals[0]
	}
	return ""
}

func parsePageParams(q map[string][]string) (pageParams, error) {
	p := pageParams{Page: 1, PerPage: DefaultPerPage}

	if s := firstVal(q, "page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return p, &ValidationError{Fields: map[string]string{"page": "Must be a number."}}
		}
		p.Page = n
	}
	if s := firstVal(q, "perPage"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return p, &ValidationError{Fields: map[string]string{"perPage": "Must be a number."}}
		}
		p.PerPage = n
	}
	if s := firstVal(q, "skipTotal"); s != "" {
		b, err := strconv.ParseBool(s)
		if err != nil {
			return p, &ValidationError{Fields: map[string]string{"skipTotal": "Must be a boolean."}}
		}
		p.SkipTotal = b
	}

	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PerPage <= 0 {
		p.PerPage = DefaultPerPage
	} else if p.PerPage > MaxPerPage {
		p.PerPage = MaxPerPage
	}
	return p, nil
}

// slicePage applies offset pagination to an already filtered and sorted slice.
func slicePage(items []map[string]any, p pageParams) (page []map[string]any, total, totalPages int) {
	total = len(items)
	totalPages = int(math.Ceil(float64(total) / float64(p.PerPage)))
	if totalPages < 0 {
		totalPages = 0
	}

	start := (p.Page - 1) * p.PerPage
	if start < 0 || start >= total {
		return []map[string]any{}, total, totalPages
	}
	end := start + p.PerPage
	if end > total {
		end = total
	}
	out := items[start:end]
	if out == nil {
		out = []map[string]any{}
	}
	return out, total, totalPages
}

// applyFields selects the requested comma-separated fields from a record.
func applyFields(rec map[string]any, fieldsParam string) map[string]any {
	fieldsParam = strings.TrimSpace(fieldsParam)
	if fieldsParam == "" {
		return rec
	}
	out := make(map[string]any)
	for _, f := range strings.Split(fieldsParam, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if v, ok := rec[f]; ok {
			out[f] = v
		}
	}
	return out
}
