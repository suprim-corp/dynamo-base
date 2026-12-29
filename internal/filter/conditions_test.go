package filter

import (
	"encoding/json"
	"testing"

	"github.com/ganigeorgiev/fexpr"
)

func TestConjunctsExtractsOnlySafeConditions(t *testing.T) {
	t.Run("pure conjunction", func(t *testing.T) {
		conds := Conjuncts(`views >= 10 && title = "hello" && published = true`)
		if len(conds) != 3 {
			t.Fatalf("len(conds) = %d, want 3: %#v", len(conds), conds)
		}
		if conds[0].Field != "views" || conds[0].Op != fexpr.SignGte {
			t.Fatalf("conds[0] = %#v", conds[0])
		}
		if n, ok := conds[0].Value.(json.Number); !ok || n.String() != "10" {
			t.Fatalf("conds[0].Value = %#v, want json.Number 10", conds[0].Value)
		}
		if conds[1].Field != "title" || conds[1].Value != "hello" {
			t.Fatalf("conds[1] = %#v", conds[1])
		}
		if conds[2].Field != "published" || conds[2].Value != true {
			t.Fatalf("conds[2] = %#v", conds[2])
		}
	})

	t.Run("top-level OR yields nothing", func(t *testing.T) {
		if conds := Conjuncts(`views < 5 || title = "x"`); len(conds) != 0 {
			t.Fatalf("conds = %#v, want none", conds)
		}
	})

	t.Run("OR branch is skipped while sibling AND is kept", func(t *testing.T) {
		conds := Conjuncts(`(views = 1 || views = 2) && title = "x"`)
		if len(conds) != 1 || conds[0].Field != "title" {
			t.Fatalf("conds = %#v, want only title", conds)
		}
	})

	t.Run("nested AND is flattened", func(t *testing.T) {
		conds := Conjuncts(`(views = 1 && title = "x") && published = false`)
		if len(conds) != 3 {
			t.Fatalf("len(conds) = %d, want 3: %#v", len(conds), conds)
		}
	})

	t.Run("dynamic right side is skipped", func(t *testing.T) {
		if conds := Conjuncts(`views = @request.auth.id`); len(conds) != 0 {
			t.Fatalf("conds = %#v, want none", conds)
		}
	})

	t.Run("contains operator is kept but planner ignores it", func(t *testing.T) {
		conds := Conjuncts(`title ~ "hell"`)
		if len(conds) != 1 || conds[0].Op != fexpr.SignLike {
			t.Fatalf("conds = %#v", conds)
		}
	})
}
