package store

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type cursorPayload map[string]string

func encodeCursor(attrs map[string]types.AttributeValue) (string, error) {
	if len(attrs) == 0 {
		return "", nil
	}
	payload := make(cursorPayload, len(attrs))
	for name, av := range attrs {
		s, ok := av.(*types.AttributeValueMemberS)
		if !ok {
			return "", fmt.Errorf("cursor attribute %q is not a string", name)
		}
		payload[name] = s.Value
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeCursor(token string, allowed map[string]bool) (map[string]types.AttributeValue, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	var payload cursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil || len(payload) == 0 {
		return nil, ErrInvalidCursor
	}
	out := make(map[string]types.AttributeValue, len(payload))
	for name, value := range payload {
		if !allowed[name] || value == "" {
			return nil, ErrInvalidCursor
		}
		out[name] = sAttr(value)
	}
	return out, nil
}

func attrString(item map[string]types.AttributeValue, name string) string {
	av, ok := item[name].(*types.AttributeValueMemberS)
	if !ok {
		return ""
	}
	return av.Value
}

// indexQueryCondition builds the partition key and sort key condition for an
// eq or range query. The returned bool reports an unsatisfiable range.
func indexQueryCondition(q RecordQuery) (pk, sortCond string, names map[string]string, values map[string]types.AttributeValue, empty bool, err error) {
	names = map[string]string{}
	values = map[string]types.AttributeValue{}

	switch q.Mode {
	case QueryEq:
		if q.EqValue == nil {
			return "", "", nil, nil, false, ErrUnsupportedIndexValue
		}
		enc, err := encodeIndexValue(q.EqValue)
		if err != nil {
			return "", "", nil, nil, false, err
		}
		// The eq index partition is already a single value; sk ordering gives
		// created order.
		return eqIndexPK(q.CollectionID, q.IndexGen, q.Field, enc), "", names, values, false, nil

	case QueryRange:
		if !q.Ascending {
			return indexDescRangeCondition(q, names, values)
		}
		pk = sortIndexPrefix(q.CollectionID, q.IndexGen, q.Field)
		if q.EqValue != nil {
			prefix, err := indexValuePrefix(q.EqValue)
			if err != nil {
				return "", "", nil, nil, false, err
			}
			names["#sk"] = "sk"
			values[":prefix"] = sAttr(prefix)
			return pk, "begins_with(#sk, :prefix)", names, values, false, nil
		}

		var lowKey, highKey string
		var hasLow, hasHigh bool
		if q.Lower != nil {
			prefix, err := indexValuePrefix(q.Lower.Value)
			if err != nil {
				return "", "", nil, nil, false, err
			}
			lowKey = prefix
			if !q.Lower.Inclusive {
				lowKey = prefix + "\xff"
			}
			hasLow = true
			names["#sk"] = "sk"
			values[":low"] = sAttr(lowKey)
		}
		if q.Upper != nil {
			prefix, err := indexValuePrefix(q.Upper.Value)
			if err != nil {
				return "", "", nil, nil, false, err
			}
			highKey = prefix
			if q.Upper.Inclusive {
				highKey = prefix + "\xff"
			}
			hasHigh = true
			names["#sk"] = "sk"
			values[":high"] = sAttr(highKey)
		}
		switch {
		case hasLow && hasHigh:
			if lowKey > highKey {
				return "", "", nil, nil, true, nil
			}
			return pk, "#sk BETWEEN :low AND :high", names, values, false, nil
		case hasLow:
			return pk, "#sk >= :low", names, values, false, nil
		case hasHigh:
			return pk, "#sk <= :high", names, values, false, nil
		default:
			return pk, "", names, values, false, nil
		}
	default:
		return "", "", nil, nil, false, fmt.Errorf("unsupported query mode %q", q.Mode)
	}
}

// indexDescRangeCondition translates logical value bounds into key bounds on
// the descending sort partition. Logical lower bounds become upper sort-key
// bounds and vice versa; ties within one value stay in created order.
func indexDescRangeCondition(q RecordQuery, names map[string]string, values map[string]types.AttributeValue) (pk, sortCond string, outNames map[string]string, outValues map[string]types.AttributeValue, empty bool, err error) {
	pk = sortDescIndexPrefix(q.CollectionID, q.IndexGen, q.Field)
	if q.EqValue != nil {
		prefix, err := descIndexValuePrefix(q.EqValue)
		if err != nil {
			return "", "", nil, nil, false, err
		}
		names["#sk"] = "sk"
		values[":prefix"] = sAttr(prefix)
		return pk, "begins_with(#sk, :prefix)", names, values, false, nil
	}

	var lowKey, highKey string
	var hasLow, hasHigh bool
	if q.Upper != nil {
		prefix, err := descIndexValuePrefix(q.Upper.Value)
		if err != nil {
			return "", "", nil, nil, false, err
		}
		lowKey = prefix
		if !q.Upper.Inclusive {
			lowKey = prefix + "\x7f"
		}
		hasLow = true
		names["#sk"] = "sk"
		values[":low"] = sAttr(lowKey)
	}
	if q.Lower != nil {
		prefix, err := descIndexValuePrefix(q.Lower.Value)
		if err != nil {
			return "", "", nil, nil, false, err
		}
		highKey = prefix
		if q.Lower.Inclusive {
			highKey = prefix + "\x7f"
		}
		hasHigh = true
		names["#sk"] = "sk"
		values[":high"] = sAttr(highKey)
	}
	switch {
	case hasLow && hasHigh:
		if lowKey > highKey {
			return "", "", nil, nil, true, nil
		}
		return pk, "#sk BETWEEN :low AND :high", names, values, false, nil
	case hasLow:
		return pk, "#sk >= :low", names, values, false, nil
	case hasHigh:
		return pk, "#sk <= :high", names, values, false, nil
	default:
		return pk, "", names, values, false, nil
	}
}
