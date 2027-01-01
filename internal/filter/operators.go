package filter

import (
	"reflect"

	"github.com/ganigeorgiev/fexpr"
)

func unAny(op fexpr.SignOp) fexpr.SignOp {
	switch op {
	case fexpr.SignAnyEq:
		return fexpr.SignEq
	case fexpr.SignAnyNeq:
		return fexpr.SignNeq
	case fexpr.SignAnyLike:
		return fexpr.SignLike
	case fexpr.SignAnyNlike:
		return fexpr.SignNlike
	case fexpr.SignAnyLt:
		return fexpr.SignLt
	case fexpr.SignAnyLte:
		return fexpr.SignLte
	case fexpr.SignAnyGt:
		return fexpr.SignGt
	case fexpr.SignAnyGte:
		return fexpr.SignGte
	}
	return op
}

// applyOp implements PocketBase filter operator semantics. Multi-valued
// operands (relations, multi-selects, JSON arrays) match when any element
// satisfies the comparison, mirroring PocketBase's multi-match subqueries.
func applyOp(op fexpr.SignOp, left, right any) bool {
	base := unAny(op)

	if eachElement(left, func(el any) bool { return applyOp(base, el, right) }) {
		return true
	}
	if isArray(left) {
		return false
	}
	if eachElement(right, func(el any) bool { return applyOp(base, left, el) }) {
		return true
	}
	if isArray(right) {
		return false
	}

	switch base {
	case fexpr.SignEq:
		return equalValues(left, right)
	case fexpr.SignNeq:
		return !equalValues(left, right)
	case fexpr.SignLike:
		return likeValues(left, right)
	case fexpr.SignNlike:
		return !likeValues(left, right)
	case fexpr.SignLt, fexpr.SignLte, fexpr.SignGt, fexpr.SignGte:
		if left == nil || right == nil {
			return false
		}
		cmp, ok := compareValues(left, right)
		if !ok {
			return false
		}
		switch base {
		case fexpr.SignLt:
			return cmp < 0
		case fexpr.SignLte:
			return cmp <= 0
		case fexpr.SignGt:
			return cmp > 0
		case fexpr.SignGte:
			return cmp >= 0
		}
	}
	return false
}

func isArray(v any) bool {
	if v == nil {
		return false
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Array || rv.Kind() == reflect.Slice
}

func eachElement(v any, fn func(any) bool) bool {
	if !isArray(v) {
		return false
	}
	rv := reflect.ValueOf(v)
	for i := 0; i < rv.Len(); i++ {
		if fn(rv.Index(i).Interface()) {
			return true
		}
	}
	return false
}
