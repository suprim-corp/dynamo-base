package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// MaxIndexedStringLength caps string values stored in index keys. It keeps
// both the eq partition key (hex-encoded) and the sort key under DynamoDB's
// key size limits even when every byte is escaped.
const MaxIndexedStringLength = 400

var (
	// ErrUnsupportedIndexValue indicates a non-scalar value in an indexed field.
	ErrUnsupportedIndexValue = errors.New("unsupported indexed value")
	// ErrIndexValueTooLarge indicates an indexed string exceeds the key limit.
	ErrIndexValueTooLarge = errors.New("indexed value too large")
)

type indexEntry struct {
	pk   string
	sk   string
	item map[string]types.AttributeValue
}

func indexEntryKey(e indexEntry) string { return e.pk + "\x00" + e.sk }

func indexGSIPK(cid string) string { return "indexes#" + cid }

func genIndexPrefix(cid, gen, kind, field string) string {
	return kind + "#" + cid + "#" + gen + "#" + field
}

func generationPrefix(cid, gen, kind string) string {
	return kind + "#" + cid + "#" + gen + "#"
}

func eqIndexPrefix(cid, gen, field string) string {
	return genIndexPrefix(cid, gen, "idxeq", field) + "#"
}

func sortIndexPrefix(cid, gen, field string) string {
	return genIndexPrefix(cid, gen, "idxsort", field)
}

func sortDescIndexPrefix(cid, gen, field string) string {
	return genIndexPrefix(cid, gen, "idxsortd", field)
}

func eqIndexPK(cid, gen, field, encodedValue string) string {
	return eqIndexPrefix(cid, gen, field) + hex.EncodeToString([]byte(encodedValue))
}

// coerceRecordIndexValue applies the same type rules the query planner uses
// for filter literals, so records written before a field type changed still
// map to the keys later queries look up.
func coerceRecordIndexValue(fieldType string, v any) (any, error) {
	switch fieldType {
	case "number":
		switch x := v.(type) {
		case json.Number:
			f, err := x.Float64()
			if err != nil {
				return nil, fmt.Errorf("%w: invalid number %q", ErrUnsupportedIndexValue, x)
			}
			return f, nil
		case float64:
			return x, nil
		case float32:
			return float64(x), nil
		case int:
			return float64(x), nil
		case int64:
			return float64(x), nil
		case int32:
			return float64(x), nil
		case uint64:
			return float64(x), nil
		case uint32:
			return float64(x), nil
		case string:
			f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				return nil, fmt.Errorf("%w: %q is not a number", ErrUnsupportedIndexValue, x)
			}
			return f, nil
		default:
			return nil, fmt.Errorf("%w: %T is not a number", ErrUnsupportedIndexValue, v)
		}
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("%w: %T is not a boolean", ErrUnsupportedIndexValue, v)
		}
		return b, nil
	default:
		switch x := v.(type) {
		case string:
			return x, nil
		case json.Number:
			return x.String(), nil
		case float64:
			return strconv.FormatFloat(x, 'g', -1, 64), nil
		case float32:
			return strconv.FormatFloat(float64(x), 'g', -1, 32), nil
		case int:
			return strconv.Itoa(x), nil
		case int64:
			return strconv.FormatInt(x, 10), nil
		case int32:
			return strconv.FormatInt(int64(x), 10), nil
		case bool:
			return strconv.FormatBool(x), nil
		default:
			return nil, fmt.Errorf("%w: %T is not a scalar string", ErrUnsupportedIndexValue, v)
		}
	}
}

// encodeIndexValue produces an order-preserving representation of a scalar
// record value:
//
//	nil     -> "\x00"
//	bool    -> "b0" / "b1"
//	number  -> "n" + 16 hex digits of the order-preserving IEEE-754 encoding
//	string  -> "s" + NUL-escaped bytes (0x00 becomes 0x00 0x01)
//
// Index sort keys append "\x00\x00" + record id, which makes a value's key
// range exactly [valuePrefix, valuePrefix+"\xff"] and keeps prefix ordering
// identical to lexicographic (UTF-8 byte) ordering.
func encodeIndexValue(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "\x00", nil
	case string:
		if len(x) > MaxIndexedStringLength {
			return "", ErrIndexValueTooLarge
		}
		return "s" + escapeNUL(x), nil
	case bool:
		if x {
			return "b1", nil
		}
		return "b0", nil
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return "", fmt.Errorf("invalid number %q: %w", x, err)
		}
		return encodeIndexNumber(f), nil
	case float64:
		return encodeIndexNumber(x), nil
	case float32:
		return encodeIndexNumber(float64(x)), nil
	case int:
		return encodeIndexNumber(float64(x)), nil
	case int64:
		return encodeIndexNumber(float64(x)), nil
	case int32:
		return encodeIndexNumber(float64(x)), nil
	case uint64:
		return encodeIndexNumber(float64(x)), nil
	case uint32:
		return encodeIndexNumber(float64(x)), nil
	default:
		return "", fmt.Errorf("%w: %T", ErrUnsupportedIndexValue, v)
	}
}

func escapeNUL(s string) string {
	if strings.IndexByte(s, 0) < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		c := s[i]
		b.WriteByte(c)
		if c == 0 {
			b.WriteByte(1)
		}
	}
	return b.String()
}

func encodeIndexNumber(f float64) string {
	if f == 0 {
		f = 0 // collapse -0 into +0 for equality lookups
	}
	bits := math.Float64bits(f)
	if f < 0 {
		bits = ^bits
	} else {
		bits ^= 1 << 63
	}
	buf := make([]byte, 8)
	for i := range 8 {
		buf[i] = byte(bits >> (56 - 8*i))
	}
	return "n" + hex.EncodeToString(buf)
}

// indexValuePrefix returns the prefix shared by every ascending sort key
// holding value.
func indexValuePrefix(v any) (string, error) {
	enc, err := encodeIndexValue(v)
	if err != nil {
		return "", err
	}
	return enc + "\x00\x00", nil
}

// encodeDescSortValue reverses the lexicographic order of enc while keeping
// different values prefix-free. Each byte maps to two printable ASCII bytes
// in '0'..'?' (inverted nibbles) so keys stay valid UTF-8; a '~' terminator
// makes a shorter value sort after its longer extensions.
func encodeDescSortValue(enc string) string {
	const nibbleBase = 0x30
	var b strings.Builder
	b.Grow(len(enc)*2 + 1)
	for i := range len(enc) {
		c := enc[i]
		b.WriteByte(nibbleBase + (15 - c>>4))
		b.WriteByte(nibbleBase + (15 - c&0x0f))
	}
	b.WriteByte('~')
	return b.String()
}

func descIndexValuePrefix(v any) (string, error) {
	enc, err := encodeIndexValue(v)
	if err != nil {
		return "", err
	}
	return encodeDescSortValue(enc), nil
}

func indexSortKey(enc, created, rid string) string {
	return enc + "\x00\x00" + created + "\x00" + rid
}

func indexDescSortKey(enc, created, rid string) string {
	return encodeDescSortValue(enc) + created + "\x00" + rid
}

// buildIndexEntries returns the eq and sort index items for rec in the given
// generation. Every indexed field gets a sort entry (nil values use the null
// encoding so sorting covers records missing the field); eq entries are
// omitted for nil values.
func (d *Dynamo) buildIndexEntries(cid, gen string, rec map[string]any, fields []IndexField) ([]indexEntry, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	rid := fmt.Sprint(rec["id"])
	created := fmt.Sprint(rec["created"])
	gpk := indexGSIPK(cid)

	entries := make([]indexEntry, 0, len(fields)*3)
	for _, field := range fields {
		var v any
		var err error
		raw, present := rec[field.Name]
		if present && raw != nil {
			v, err = coerceRecordIndexValue(field.Type, raw)
			if err != nil {
				return nil, fmt.Errorf("index field %q: %w", field.Name, err)
			}
		}
		enc, err := encodeIndexValue(v)
		if err != nil {
			return nil, fmt.Errorf("index field %q: %w", field.Name, err)
		}
		if v != nil {
			pk := eqIndexPK(cid, gen, field.Name, enc)
			sk := created + "#" + rid
			entries = append(entries, indexEntry{
				pk: pk,
				sk: sk,
				item: map[string]types.AttributeValue{
					"pk":     sAttr(pk),
					"sk":     sAttr(sk),
					"rid":    sAttr(rid),
					"gsi1pk": sAttr(gpk),
					"gsi1sk": sAttr(pk),
				},
			})
		}

		pk := sortIndexPrefix(cid, gen, field.Name)
		sk := indexSortKey(enc, created, rid)
		entries = append(entries, indexEntry{
			pk: pk,
			sk: sk,
			item: map[string]types.AttributeValue{
				"pk":     sAttr(pk),
				"sk":     sAttr(sk),
				"rid":    sAttr(rid),
				"gsi1pk": sAttr(gpk),
				"gsi1sk": sAttr(pk),
			},
		})

		descPK := sortDescIndexPrefix(cid, gen, field.Name)
		descSK := indexDescSortKey(enc, created, rid)
		entries = append(entries, indexEntry{
			pk: descPK,
			sk: descSK,
			item: map[string]types.AttributeValue{
				"pk":     sAttr(descPK),
				"sk":     sAttr(descSK),
				"rid":    sAttr(rid),
				"gsi1pk": sAttr(gpk),
				"gsi1sk": sAttr(descPK),
			},
		})
	}
	return entries, nil
}

// indexEntriesByKey maps entries by primary key for diffing old and new state.
func indexEntriesByKey(entries []indexEntry) map[string]indexEntry {
	out := make(map[string]indexEntry, len(entries))
	for _, e := range entries {
		out[indexEntryKey(e)] = e
	}
	return out
}

// indexScopePrefixes are the base table key prefixes for collection index
// items (all generations), used to clean them up on truncate/delete.
func indexScopePrefixes(cid string) []string {
	return []string{"idxeq#" + cid + "#", "idxsort#" + cid + "#", "idxsortd#" + cid + "#"}
}

func recordScopePrefix(cid string) string { return "record#" + cid + "#" }
