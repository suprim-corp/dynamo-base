package core

import "testing"

func TestParseExpandMergesSharedPathsAndRejectsDeepPaths(t *testing.T) {
	tree, err := parseExpand("author,author.org,tags")
	if err != nil {
		t.Fatalf("parseExpand: %v", err)
	}
	author := tree.children["author"]
	if author == nil || author.children["org"] == nil {
		t.Fatalf("expected author.org in tree: %+v", tree.children)
	}
	if tree.children["tags"] == nil {
		t.Fatalf("expected tags in tree")
	}

	if _, err := parseExpand("a.b.c.d.e.f.g"); err == nil {
		t.Fatal("expected max expand depth error")
	}
	if _, err := parseExpand("author."); err == nil {
		t.Fatal("expected invalid expand path error")
	}
}

func TestBuildRelationValueSingleAndMultipleModifiers(t *testing.T) {
	single := FieldDef{Name: "author", Type: "relation", MaxSelect: 1}
	got, msg := buildRelationValue(single, nil, "abc", "")
	if msg != "" || got != "abc" {
		t.Fatalf("single relation = %v %q, want abc", got, msg)
	}

	multi := FieldDef{Name: "tags", Type: "relation", MaxSelect: 2}
	base, msg := buildRelationValue(multi, nil, []any{"t1", "t2"}, "")
	if msg != "" {
		t.Fatalf("multi base error: %s", msg)
	}
	appended, msg := buildRelationValue(multi, base, "t3", "append")
	if msg == "" {
		t.Fatal("expected maxSelect error when appending third id")
	}
	removed, msg := buildRelationValue(multi, base, "t1", "subtract")
	if msg != "" {
		t.Fatalf("subtract error: %s", msg)
	}
	ids := relationIDs(map[string]any{"tags": removed}, "tags")
	if len(ids) != 1 || ids[0] != "t2" {
		t.Fatalf("after subtract ids = %v, want [t2]", ids)
	}
	_ = appended
}
