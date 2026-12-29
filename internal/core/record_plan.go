package core

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/ganigeorgiev/fexpr"
	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type listPlan struct {
	query      store.RecordQuery
	sortSpec   string
	sortFields []filter.SortField
	// ordered is true when the storage query returns candidates already in the
	// final requested order, allowing streaming pagination and cursors.
	ordered bool
}

type indexConditions struct {
	def   FieldDef
	eq    []any
	lower *store.Bound
	upper *store.Bound
}

func normalizeSort(sortExpr string) ([]filter.SortField, string, error) {
	fields, err := filter.ParseSort(sortExpr)
	if err != nil {
		return nil, "", err
	}
	if len(fields) == 0 {
		fields = []filter.SortField{{Name: "created"}}
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		if f.Desc {
			parts = append(parts, "-"+f.Name)
		} else {
			parts = append(parts, f.Name)
		}
	}
	return fields, strings.Join(parts, ","), nil
}

// buildListPlan pushes down at most one indexed condition (or the indexed sort)
// to DynamoDB. Any remaining filter conditions and API rules are always
// evaluated in memory, so the plan only narrows the candidate set.
func buildListPlan(col map[string]any, filterExpr string, sortFields []filter.SortField, sortSpec string) listPlan {
	plan := listPlan{
		query: store.RecordQuery{
			CollectionID: collectionID(col),
			IndexGen:     strVal(col, "indexGen"),
		},
		sortSpec:   sortSpec,
		sortFields: sortFields,
	}

	infos := map[string]*indexConditions{}
	var order []string
	if indexesReady(col) {
		for _, f := range collectionFields(col) {
			if !f.Indexed {
				continue
			}
			infos[f.Name] = &indexConditions{def: f}
			order = append(order, f.Name)
		}
	}

	for _, c := range filter.Conjuncts(filterExpr) {
		ic, ok := infos[c.Field]
		if !ok {
			continue
		}
		switch c.Op {
		case fexpr.SignEq:
			v, ok := coerceIndexValue(ic.def, c.Value)
			if !ok {
				continue
			}
			// PocketBase treats NULL as equal to ""; an eq-index lookup would
			// miss records with no value, so leave empty-string matches to the
			// in-memory evaluator.
			if s, isString := v.(string); isString && s == "" {
				continue
			}
			// In-memory equality compares numeric-looking strings numerically
			// ("10" = "10.0"), which an exact index key cannot represent.
			if isStringIndexType(ic.def.Type) && isNumericString(v) {
				continue
			}
			if len(ic.eq) == 0 {
				ic.eq = append(ic.eq, v)
			}
		case fexpr.SignLt, fexpr.SignLte, fexpr.SignGt, fexpr.SignGte:
			if ic.def.Type == "bool" {
				continue
			}
			// String indexes are byte-ordered while in-memory comparison orders
			// numeric-looking strings numerically; leave ranges to memory.
			if isStringIndexType(ic.def.Type) {
				continue
			}
			v, ok := coerceIndexValue(ic.def, c.Value)
			if !ok {
				continue
			}
			inclusive := c.Op == fexpr.SignLte || c.Op == fexpr.SignGte
			if c.Op == fexpr.SignGt || c.Op == fexpr.SignGte {
				ic.lower = tightenLower(ic.lower, v, inclusive)
			} else {
				ic.upper = tightenUpper(ic.upper, v, inclusive)
			}
		}
	}

	singleSort := len(sortFields) == 1
	first := sortFields[0]

	if singleSort {
		if ic, ok := infos[first.Name]; ok && !isStringIndexType(ic.def.Type) {
			plan.query.Mode = store.QueryRange
			plan.query.Field = first.Name
			plan.query.Ascending = !first.Desc
			if len(ic.eq) > 0 {
				plan.query.EqValue = ic.eq[0]
			} else {
				plan.query.Lower = ic.lower
				plan.query.Upper = ic.upper
			}
			plan.ordered = true
			return plan
		}
	}

	if singleSort && first.Name == "created" {
		for _, name := range order {
			ic := infos[name]
			if len(ic.eq) > 0 {
				plan.query.Mode = store.QueryEq
				plan.query.Field = name
				plan.query.EqValue = ic.eq[0]
				plan.query.Ascending = !first.Desc
				plan.ordered = true
				return plan
			}
		}
		for _, name := range order {
			ic := infos[name]
			if ic.lower != nil || ic.upper != nil {
				plan.query.Mode = store.QueryRange
				plan.query.Field = name
				plan.query.Lower = ic.lower
				plan.query.Upper = ic.upper
				plan.query.Ascending = true
				plan.ordered = false
				return plan
			}
		}
		plan.query.Mode = store.QueryAll
		plan.query.Ascending = !first.Desc
		plan.ordered = true
		return plan
	}

	for _, name := range order {
		ic := infos[name]
		if len(ic.eq) > 0 {
			plan.query.Mode = store.QueryEq
			plan.query.Field = name
			plan.query.EqValue = ic.eq[0]
			plan.query.Ascending = true
			plan.ordered = false
			return plan
		}
	}
	for _, name := range order {
		ic := infos[name]
		if ic.lower != nil || ic.upper != nil {
			plan.query.Mode = store.QueryRange
			plan.query.Field = name
			plan.query.Lower = ic.lower
			plan.query.Upper = ic.upper
			plan.query.Ascending = true
			plan.ordered = false
			return plan
		}
	}
	plan.query.Mode = store.QueryAll
	plan.query.Ascending = true
	plan.ordered = false
	return plan
}

func isStringIndexType(ftype string) bool {
	switch ftype {
	case "text", "email", "url", "editor", "select", "relation":
		return true
	}
	return false
}

func isNumericString(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func coerceIndexValue(def FieldDef, v any) (any, bool) {
	switch def.Type {
	case "number":
		switch x := v.(type) {
		case json.Number:
			f, err := x.Float64()
			return f, err == nil
		case float64:
			return x, true
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			return f, err == nil
		}
		return nil, false
	case "bool":
		b, ok := v.(bool)
		return b, ok
	default:
		s, ok := v.(string)
		return s, ok
	}
}

func compareBoundValues(a, b any) int {
	if af, ok := a.(float64); ok {
		bf, _ := b.(float64)
		switch {
		case af < bf:
			return -1
		case af > bf:
			return 1
		default:
			return 0
		}
	}
	as, _ := a.(string)
	bs, _ := b.(string)
	return strings.Compare(as, bs)
}

func tightenLower(cur *store.Bound, v any, inclusive bool) *store.Bound {
	if cur == nil {
		return &store.Bound{Value: v, Inclusive: inclusive}
	}
	cmp := compareBoundValues(v, cur.Value)
	if cmp > 0 {
		return &store.Bound{Value: v, Inclusive: inclusive}
	}
	if cmp == 0 && !inclusive {
		cur.Inclusive = false
	}
	return cur
}

func tightenUpper(cur *store.Bound, v any, inclusive bool) *store.Bound {
	if cur == nil {
		return &store.Bound{Value: v, Inclusive: inclusive}
	}
	cmp := compareBoundValues(v, cur.Value)
	if cmp < 0 {
		return &store.Bound{Value: v, Inclusive: inclusive}
	}
	if cmp == 0 && !inclusive {
		cur.Inclusive = false
	}
	return cur
}
