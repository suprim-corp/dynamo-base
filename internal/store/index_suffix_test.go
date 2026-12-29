package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInvertASCIISuffixReversesOrderAndStaysValidUTF8(t *testing.T) {
	samples := []string{"", "a", "aa", "ab", "b", "2026-01-01 00:00:01.000Z\x00rec000000000001", "2026-01-01 00:00:01.000Z\x00rec000000000002"}
	encoded := make([]string, len(samples))
	for i, s := range samples {
		e, err := invertASCIISuffix(s)
		if err != nil {
			t.Fatalf("invertASCIISuffix(%q): %v", s, err)
		}
		if !utf8.ValidString(e) {
			t.Fatalf("invertASCIISuffix(%q) produced invalid UTF-8 %x", s, e)
		}
		encoded[i] = e
	}
	for i := range samples {
		for j := range samples {
			if i == j || samples[i] >= samples[j] {
				continue
			}
			if encoded[i] <= encoded[j] {
				t.Fatalf("order not reversed: %q < %q but encoded %x >= %x", samples[i], samples[j], encoded[i], encoded[j])
			}
		}
	}
}

func TestMaxLengthDescSortKeyFitsAndIsUTF8(t *testing.T) {
	value := strings.Repeat("\x00", MaxIndexedStringLength)
	enc, err := encodeIndexValue(value)
	if err != nil {
		t.Fatalf("encodeIndexValue: %v", err)
	}
	created := "2026-01-01 00:00:01.000Z"
	rid := "rec000000000001"
	asc := indexSortKey(enc, created, rid)
	desc, err := indexDescSortKey(enc, created, rid)
	if err != nil {
		t.Fatalf("indexDescSortKey: %v", err)
	}
	if len(desc) > maxSortKeyBytes {
		t.Fatalf("desc sort key length = %d, limit %d", len(desc), maxSortKeyBytes)
	}
	if !utf8.ValidString(asc) || !utf8.ValidString(desc) {
		t.Fatalf("sort keys are not valid UTF-8: asc=%t desc=%t", utf8.ValidString(asc), utf8.ValidString(desc))
	}
	if err := validateIndexKeys(sortDescIndexPrefix("cid", "gen", "field"), desc); err != nil {
		t.Fatalf("validateIndexKeys: %v", err)
	}
}
