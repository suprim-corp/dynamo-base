package filter

import "testing"

func TestEqualValuesMatchesResolvedRelationRecordID(t *testing.T) {
	if !equalValues(map[string]any{"id": "tag123"}, "tag123") {
		t.Fatal("resolved relation record should equal its id")
	}
	if !equalValues("tag123", map[string]any{"id": "tag123"}) {
		t.Fatal("relation id should equal resolved record")
	}
}
