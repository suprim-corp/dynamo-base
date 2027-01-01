package core

func mergeRelationValue(dst map[string]any, key string, value any) {
	incomingMap, incomingIsMap := value.(map[string]any)
	currentMap, currentIsMap := dst[key].(map[string]any)
	if incomingIsMap && currentIsMap {
		for child, childValue := range incomingMap {
			mergeRelationValue(currentMap, child, childValue)
		}
		return
	}
	incomingList, incomingIsList := value.([]any)
	currentList, currentIsList := dst[key].([]any)
	if incomingIsList && currentIsList {
		incomingHasMaps := relationListHasMaps(incomingList)
		currentHasMaps := relationListHasMaps(currentList)
		if incomingHasMaps != currentHasMaps {
			if incomingHasMaps {
				dst[key] = incomingList
			}
			return
		}
		for _, incomingItem := range incomingList {
			incomingRecord, ok := incomingItem.(map[string]any)
			if !ok {
				continue
			}
			merged := false
			for index, currentItem := range currentList {
				currentRecord, ok := currentItem.(map[string]any)
				if !ok || strVal(currentRecord, "id") != strVal(incomingRecord, "id") || strVal(currentRecord, "id") == "" {
					continue
				}
				for child, childValue := range incomingRecord {
					mergeRelationValue(currentRecord, child, childValue)
				}
				currentList[index] = currentRecord
				merged = true
				break
			}
			if !merged {
				currentList = append(currentList, incomingItem)
			}
		}
		dst[key] = currentList
		return
	}
	if !incomingIsMap && !incomingIsList {
		if currentIsMap {
			return
		}
		dst[key] = value
		return
	}
	if incomingIsMap {
		dst[key] = incomingMap
		return
	}
	if _, exists := dst[key]; !exists {
		dst[key] = value
	}
}

func cloneRecord(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func relationListHasMaps(items []any) bool {
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			return true
		}
	}
	return false
}
