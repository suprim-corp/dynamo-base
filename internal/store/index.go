package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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

func eqIndexPrefix(cid, field string) string   { return "idxeq#" + cid + "#" + field + "#" }
func sortIndexPrefix(cid, field string) string { return "idxsort#" + cid + "#" + field }

func eqIndexPK(cid, field, encodedValue string) string {
	return eqIndexPrefix(cid, field) + hex.EncodeToString([]byte(encodedValue))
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

// indexValuePrefix returns the prefix shared by every sort key holding value.
func indexValuePrefix(v any) (string, error) {
	enc, err := encodeIndexValue(v)
	if err != nil {
		return "", err
	}
	return enc + "\x00\x00", nil
}

func indexSortKey(enc, rid string) string { return enc + "\x00\x00" + rid }

// buildIndexEntries returns the eq and sort index items for rec. Every indexed
// field gets a sort entry (nil values use the null encoding so sorting covers
// records missing the field); eq entries are omitted for nil values.
func (d *Dynamo) buildIndexEntries(cid string, rec map[string]any, indexFields []string) ([]indexEntry, error) {
	if len(indexFields) == 0 {
		return nil, nil
	}
	rid := fmt.Sprint(rec["id"])
	created := fmt.Sprint(rec["created"])
	gpk := indexGSIPK(cid)

	entries := make([]indexEntry, 0, len(indexFields)*2)
	for _, field := range indexFields {
		v := rec[field]
		enc, err := encodeIndexValue(v)
		if err != nil {
			return nil, fmt.Errorf("index field %q: %w", field, err)
		}
		if v != nil {
			pk := eqIndexPK(cid, field, enc)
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

		pk := sortIndexPrefix(cid, field)
		sk := indexSortKey(enc, rid)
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
// items, used to clean them up on truncate/delete/rebuild.
func indexScopePrefixes(cid string) []string {
	return []string{"idxeq#" + cid + "#", "idxsort#" + cid + "#"}
}

func recordScopePrefix(cid string) string { return "record#" + cid + "#" }
