package jshooks

import (
	"fmt"
	"math"
	"reflect"

	"github.com/dop251/goja"
)

const maxExportDepth = 128

// exportJSONMap validates and detaches a JavaScript object without invoking
// Goja's general-purpose exporter. That exporter follows arbitrary object
// implementations and can recurse indefinitely on cycles.
func exportJSONMap(value goja.Value) (map[string]any, error) {
	visited := make(map[*goja.Object]bool)
	out, err := exportJSONValue(value, 0, visited)
	if err != nil {
		return nil, err
	}
	result, ok := out.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("event must be a JSON object")
	}
	return result, nil
}

func exportJSONValue(value goja.Value, depth int, visited map[*goja.Object]bool) (any, error) {
	if depth > maxExportDepth {
		return nil, fmt.Errorf("value exceeds maximum depth of %d", maxExportDepth)
	}
	if goja.IsNull(value) {
		return nil, nil
	}
	if goja.IsUndefined(value) {
		return nil, fmt.Errorf("undefined is not JSON")
	}
	if _, isSymbol := value.(*goja.Symbol); isSymbol {
		return nil, fmt.Errorf("symbol is not JSON")
	}
	if object, ok := value.(*goja.Object); ok {
		if visited[object] {
			return nil, fmt.Errorf("cyclic value")
		}
		visited[object] = true
		defer delete(visited, object)
		switch object.ClassName() {
		case "Array":
			lengthValue := object.Get("length")
			length := lengthValue.ToInteger()
			if length < 0 || length > int64(maxExportDepth*maxExportDepth) {
				return nil, fmt.Errorf("array length is invalid: %d", length)
			}
			items := make([]any, length)
			for i := int64(0); i < length; i++ {
				item, err := exportJSONValue(object.GetIdx(i), depth+1, visited)
				if err != nil {
					return nil, err
				}
				items[i] = item
			}
			return items, nil
		case "Object":
			result := make(map[string]any)
			for _, key := range object.Keys() {
				item, err := exportJSONValue(object.Get(key), depth+1, visited)
				if err != nil {
					return nil, fmt.Errorf("property %q: %w", key, err)
				}
				result[key] = item
			}
			return result, nil
		default:
			return nil, fmt.Errorf("%s object is not JSON", object.ClassName())
		}
	}
	if value.ExportType() == nil {
		return nil, fmt.Errorf("unsupported JavaScript value")
	}
	exported := value.Export()
	switch x := exported.(type) {
	case string, bool, int64:
		return x, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("non-finite number is not JSON")
		}
		return x, nil
	default:
		if reflect.TypeOf(exported) == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("%T is not JSON", exported)
	}
}
