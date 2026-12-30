package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func TestStagingGSICascadeFallbackWaitsForVisibility(t *testing.T) {
	testdynamo.StagingOnly(t)
	d := testdynamo.New(t, "dynamo_base_stg_cascade")
	ctx := context.Background()
	app := core.New(d)
	rules := map[string]any{"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": ""}
	parents, err := app.CreateCollection(ctx, map[string]any{
		"name": "stg_parents", "type": "base",
		"fields":   []any{map[string]any{"name": "name", "type": "text"}},
		"listRule": rules["listRule"], "viewRule": rules["viewRule"],
		"createRule": rules["createRule"], "updateRule": rules["updateRule"], "deleteRule": rules["deleteRule"],
	})
	if err != nil {
		t.Fatal(err)
	}
	children, err := app.CreateCollection(ctx, map[string]any{
		"name": "stg_children", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "parent", "type": "relation", "collectionId": parents["id"], "maxSelect": 1, "cascadeDelete": true},
		},
		"listRule": rules["listRule"], "viewRule": rules["viewRule"],
		"createRule": rules["createRule"], "updateRule": rules["updateRule"], "deleteRule": rules["deleteRule"],
	})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := app.CreateRecord(ctx, parents, map[string]any{"name": "parent"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	child, err := app.CreateRecord(ctx, children, map[string]any{"title": "child", "parent": parent["id"]}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	childCID, _ := children["id"].(string)
	childID, _ := child["id"].(string)
	immediate, err := d.ListRecords(ctx, childCID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cascade fallback immediate GSI visibility: %d child records after %.3fs", len(immediate), time.Since(start).Seconds())
	deadline := time.Now().Add(30 * time.Second)
	for {
		records, lerr := d.ListRecords(ctx, childCID)
		if lerr != nil {
			t.Fatal(lerr)
		}
		found := false
		for _, rec := range records {
			if rec["id"] == childID {
				found = true
				break
			}
		}
		if found {
			t.Logf("cascade fallback GSI visibility converged after %.3fs", time.Since(start).Seconds())
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("child not visible through GSI within %s", time.Since(start))
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := app.DeleteRecord(ctx, parents, parent["id"].(string), nil); err != nil {
		t.Fatalf("DeleteRecord parent: %v", err)
	}
	if _, err := d.GetRecord(ctx, childCID, childID); err != store.ErrNotFound {
		t.Fatalf("cascade child error = %v, want ErrNotFound", err)
	}
}
