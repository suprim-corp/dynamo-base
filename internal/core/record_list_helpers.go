package core

import (
	"errors"
	"math"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func pagesFor(total, perPage int) int {
	if total <= 0 || perPage <= 0 {
		return 0
	}
	return int(math.Ceil(float64(total) / float64(perPage)))
}

func presentRecords(col map[string]any, actor *Actor, records []map[string]any, fieldsParam string) []map[string]any {
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		items = append(items, applyFields(presentRecord(col, rec, actor, false), fieldsParam))
	}
	return items
}

func mapQueryError(err error) error {
	if errors.Is(err, store.ErrInvalidCursor) {
		return &ValidationError{Fields: map[string]string{"cursor": "Invalid cursor."}}
	}
	return err
}
