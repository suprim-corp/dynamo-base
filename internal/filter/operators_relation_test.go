package filter

import "testing"

func TestEqualValuesDoesNotTreatMapAsRelationID(t *testing.T) {
	if equalValues(map[string]any{"id": "tag123"}, "tag123") {
		t.Fatal("arbitrary map should not equal a relation id")
	}
}

func TestDirectRelationIdentifierUsesRawRelationValue(t *testing.T) {
	ctx := &Context{
		Record:      map[string]any{"author": map[string]any{"id": "author123"}},
		Relations:   map[string]any{"author": map[string]any{"id": "author123", "name": "Ada"}},
		RelationIDs: map[string]any{"author": "author123"},
	}
	for _, expr := range []string{`author = "author123"`, `author != "other"`, `author ~ "123"`, `author !~ "other"`, `author > "author000"`} {
		ok, err := Match(expr, ctx)
		if err != nil || !ok {
			t.Errorf("Match(%q) = %v, %v", expr, ok, err)
		}
	}
}

func TestDirectMultiRelationIdentifierUsesRawIDs(t *testing.T) {
	ctx := &Context{
		Record:      map[string]any{"tags": []string{"tag1", "tag2"}},
		Relations:   map[string]any{"tags": []any{map[string]any{"id": "tag1"}, map[string]any{"id": "tag2"}}},
		RelationIDs: map[string]any{"tags": []string{"tag1", "tag2"}},
	}
	for _, expr := range []string{`tags = "tag2"`, `tags ~ "tag1"`, `tags > "tag0"`} {
		ok, err := Match(expr, ctx)
		if err != nil || !ok {
			t.Errorf("Match(%q) = %v, %v", expr, ok, err)
		}
	}
}
