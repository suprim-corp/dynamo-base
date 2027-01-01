package core

import (
	"encoding/json"
	"fmt"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

// validateIndexedRecord checks that indexed fields contain scalar values that
// fit DynamoDB index keys before a write reaches storage.
func validateIndexedRecord(col, rec map[string]any) error {
	var verr *ValidationError
	for _, f := range collectionFields(col) {
		if !f.Indexed {
			continue
		}
		v, ok := rec[f.Name]
		if !ok || v == nil {
			continue
		}
		if f.Type == "relation" && f.MaxSelect > 1 {
			values, ok := v.([]any)
			if !ok {
				if verr == nil {
					verr = newValidationError()
				}
				verr.add(f.Name, "Must be an array of record ids to be indexed.")
				continue
			}
			for _, value := range values {
				if _, ok := value.(string); !ok {
					if verr == nil {
						verr = newValidationError()
					}
					verr.add(f.Name, "Must be an array of record ids to be indexed.")
					break
				}
			}
			continue
		}
		switch x := v.(type) {
		case string:
			if len(x) > store.MaxIndexedStringLength {
				if verr == nil {
					verr = newValidationError()
				}
				verr.add(f.Name, fmt.Sprintf("Must be at most %d characters to be indexed.", store.MaxIndexedStringLength))
			}
		case bool, json.Number:
		case int, int64, float64:
			// Accepted by the store encoder; records normally hold json.Number.
		default:
			if verr == nil {
				verr = newValidationError()
			}
			verr.add(f.Name, "Must be a string, number or boolean to be indexed.")
		}
	}
	if verr != nil {
		return verr
	}
	return nil
}
