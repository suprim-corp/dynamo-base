package jshooks

import (
	"fmt"
	"math"
	"reflect"

	"github.com/dop251/goja"
)

const (
	maxExportDepth = 128
	// This is a per-export limit. It counts containers and scalar values, so a
	// large array is accepted only when its complete contents fit the budget.
	maxExportNodes = 100000
)

// exportJSONMap validates and detaches a JavaScript object without invoking
// Goja's general-purpose exporter. That exporter follows arbitrary object
// implementations and can recurse indefinitely on cycles.
func exportJSONMap(value goja.Value) (map[string]any, error) {
	state := &exportState{active: make(map[*goja.Object]bool)}
	if object, ok := value.(*goja.Object); ok {
		state.objectPrototype = object.Prototype()
	}
	out, err := exportJSONValue(value, 0, state)
	if err != nil {
		return nil, err
	}
	result, ok := out.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("event must be a JSON object")
	}
	return result, nil
}

type exportState struct {
	active          map[*goja.Object]bool
	nodes           int
	objectPrototype *goja.Object
}

func exportJSONValue(value goja.Value, depth int, state *exportState) (any, error) {
	if depth > maxExportDepth {
		return nil, fmt.Errorf("value exceeds maximum depth of %d", maxExportDepth)
	}
	if state.nodes >= maxExportNodes {
		return nil, fmt.Errorf("value exceeds maximum node count of %d", maxExportNodes)
	}
	state.nodes++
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
		if state.active[object] {
			return nil, fmt.Errorf("cyclic value")
		}
		state.active[object] = true
		switch object.ClassName() {
		case "Array":
			length := object.Get("length").ToInteger()
			if length < 0 || length > int64(maxExportNodes-state.nodes) {
				return nil, fmt.Errorf("array length exceeds maximum node count of %d", maxExportNodes)
			}
			items := make([]any, length)
			own := make(map[string]struct{}, length)
			for _, key := range object.GetOwnPropertyNames() {
				own[key] = struct{}{}
			}
			for i := int64(0); i < length; i++ {
				if _, ok := own[fmt.Sprintf("%d", i)]; !ok {
					return nil, fmt.Errorf("array index %d is undefined", i)
				}
				item, err := exportJSONValue(object.GetIdx(i), depth+1, state)
				if err != nil {
					return nil, err
				}
				items[i] = item
			}
			delete(state.active, object)
			return items, nil
		case "Object":
			prototype := object.Prototype()
			// Ordinary objects either inherit the VM's intrinsic Object.prototype
			// or have a null prototype. Comparing the intrinsic's constructor
			// identity prevents Object.setPrototypeOf spoofing.
			if prototype != nil && prototype != state.objectPrototype {
				return nil, fmt.Errorf("object with non-plain prototype is not JSON")
			}
			if _, ok := object.Export().(map[string]any); !ok {
				return nil, fmt.Errorf("object object is not JSON")
			}
			result := make(map[string]any)
			for _, key := range object.Keys() {
				item, err := exportJSONValue(object.Get(key), depth+1, state)
				if err != nil {
					return nil, fmt.Errorf("property %q: %w", key, err)
				}
				result[key] = item
			}
			delete(state.active, object)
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

func isObjectPrototype(object *goja.Object) bool {
	if object.ClassName() != "Object" || object.Prototype() == nil {
		return false
	}
	own := make(map[string]struct{}, len(object.GetOwnPropertyNames()))
	for _, key := range object.GetOwnPropertyNames() {
		own[key] = struct{}{}
	}
	for _, key := range []string{"constructor", "__defineGetter__", "__defineSetter__", "hasOwnProperty", "__lookupGetter__", "__lookupSetter__", "isPrototypeOf", "propertyIsEnumerable", "toString", "valueOf", "__proto__", "toLocaleString"} {
		if _, ok := own[key]; !ok {
			return false
		}
	}
	return len(object.GetOwnPropertyNames()) == 12
}
