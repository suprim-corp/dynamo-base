package core

import "testing"

func TestMergeRelationValueKeepsResolvedMapOverShallowScalar(t *testing.T) {
	out := map[string]any{}
	mergeRelationValue(out, "author", map[string]any{
		"id":  "author123456789",
		"org": map[string]any{"id": "org123456789", "name": "Acme"},
	})
	mergeRelationValue(out, "author", "author123456789")

	author, ok := out["author"].(map[string]any)
	if !ok || strVal(author, "id") != "author123456789" {
		t.Fatalf("author = %#v, want resolved map", out["author"])
	}
	org, ok := author["org"].(map[string]any)
	if !ok || strVal(org, "name") != "Acme" {
		t.Fatalf("author.org = %#v, want nested resolved map", author["org"])
	}
}

func TestRelationResolverViewRuleGuardStopsCyclesAndDepth(t *testing.T) {
	r := newRelationResolver(nil)
	entered, leave := r.enterViewRule("posts/post123456789")
	if !entered {
		t.Fatal("first view-rule evaluation should enter")
	}
	defer leave()
	if entered, _ := r.enterViewRule("posts/post123456789"); entered {
		t.Fatal("mutually recursive view-rule evaluation should stop at the active record")
	}

	for i := range maxViewRuleDepth - 1 {
		entered, _ := r.enterViewRule("posts/child" + string(rune('a'+i)))
		if !entered {
			t.Fatalf("enterViewRule stopped at depth %d", i)
		}
	}
	if entered, _ := r.enterViewRule("posts/depth-limit"); entered {
		t.Fatal("view-rule recursion should stop at the depth limit")
	}
}

func TestValidatePathAllowsSystemFieldTerminals(t *testing.T) {
	r := &relationResolver{}
	col := map[string]any{"fields": []any{map[string]any{"name": "title", "type": "text"}}}
	for _, name := range []string{"id", "created", "updated", "collectionId", "collectionName"} {
		if err := r.validatePath(nil, col, []string{name}, "filter"); err != nil {
			t.Errorf("validatePath(%q): %v", name, err)
		}
	}
	if err := r.validatePath(nil, col, []string{"bogus"}, "filter"); err == nil {
		t.Error("validatePath(bogus) succeeded")
	}
}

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

func TestBuildRelationValueEnforcesMinSelectForSingle(t *testing.T) {
	single := FieldDef{Name: "author", Type: "relation", MaxSelect: 1, MinSelect: 1}
	if _, msg := buildRelationValue(single, nil, "", ""); msg == "" {
		t.Fatal("expected minSelect error for empty single relation")
	}
	if _, msg := buildRelationValue(single, "abc", "abc", "subtract"); msg == "" {
		t.Fatal("expected minSelect error when subtracting the last single relation id")
	}
}

func TestRelationTargetsCollectionAcceptsLegacyName(t *testing.T) {
	target := map[string]any{"id": "target000000001", "name": "authors"}
	legacy := FieldDef{Type: "relation", CollectionID: "authors"}
	byID := FieldDef{Type: "relation", CollectionID: "target000000001"}
	other := FieldDef{Type: "relation", CollectionID: "other"}
	if !relationTargetsCollection(legacy, target) {
		t.Fatal("legacy name relation should match target collection")
	}
	if !relationTargetsCollection(byID, target) {
		t.Fatal("id relation should match target collection")
	}
	if relationTargetsCollection(other, target) {
		t.Fatal("unrelated relation should not match")
	}
}
