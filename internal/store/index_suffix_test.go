package store

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInvertTieSuffixReversesOrderAndStaysValidUTF8(t *testing.T) {
	samples := []string{
		"",
		"\x00",
		"\x00\x00",
		"\x00\x01",
		"a",
		"aa",
		"ab",
		"b",
		"é000000000000",
		"你000000000000",
		"\xff",
		"\xff\x00",
		"2026-01-01 00:00:01.000Z\x00rec000000000001",
		"2026-01-01 00:00:01.000Z\x00rec000000000002",
		"2026-01-01 00:00:01.000Z\x00é000000000000",
	}
	encoded := make([]string, len(samples))
	for i, s := range samples {
		e := invertTieSuffix(s)
		if !utf8.ValidString(e) {
			t.Fatalf("invertTieSuffix(%q) produced invalid UTF-8 %x", s, e)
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

func TestValidateIndexGenerationMatchesCoreLength(t *testing.T) {
	if len(indexValidationGen) != IndexGenerationLength || IndexGenerationLength != 15 {
		t.Fatalf("validation generation %q has length %d, want %d", indexValidationGen, len(indexValidationGen), IndexGenerationLength)
	}
}

func TestMaxLengthDescSortKeyFitsAndIsUTF8(t *testing.T) {
	value := strings.Repeat("\x00", MaxIndexedStringLength)
	enc, err := encodeIndexValue(value)
	if err != nil {
		t.Fatalf("encodeIndexValue: %v", err)
	}
	created := "2026-01-01 00:00:01.000Z"
	for _, rid := range []string{"rec000000000001", "é000000000000", "你000000000000"} {
		asc := indexSortKey(enc, created, rid)
		desc := indexDescSortKey(enc, created, rid)
		if len(desc) > maxSortKeyBytes {
			t.Fatalf("desc sort key for %q length = %d, limit %d", rid, len(desc), maxSortKeyBytes)
		}
		if !utf8.ValidString(asc) || !utf8.ValidString(desc) {
			t.Fatalf("sort keys for %q are not valid UTF-8: asc=%t desc=%t", rid, utf8.ValidString(asc), utf8.ValidString(desc))
		}
		if err := validateIndexKeys(sortDescIndexPrefix("cid", "gen", "field"), desc); err != nil {
			t.Fatalf("validateIndexKeys(%q): %v", rid, err)
		}
	}
}
