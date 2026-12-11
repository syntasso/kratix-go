package kratix

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"

	jsonpatch "github.com/evanphx/json-patch/v5"
	k8sjson "k8s.io/apimachinery/pkg/util/json"
)

// mergeStatuses follows JSON merge patch (RFC 7386), except for `conditions`,
// which are merged by `type` so a pipeline cannot drop conditions it did not write.
func mergeStatuses(existing map[string]any, incoming map[string]any) (map[string]any, error) {
	existing, incoming = maps.Clone(existing), maps.Clone(incoming)

	existingConditions, existingOK := existing["conditions"].([]any)
	incomingConditions, incomingOK := incoming["conditions"].([]any)
	mergeConditionsByType := existingOK && incomingOK
	if mergeConditionsByType {
		delete(existing, "conditions")
		delete(incoming, "conditions")
	}

	merged, err := mergePatch(existing, incoming)
	if err != nil {
		return nil, err
	}

	if mergeConditionsByType {
		merged["conditions"] = mergeConditions(existingConditions, incomingConditions)
	}
	return merged, nil
}

func mergePatch(existing, incoming map[string]any) (map[string]any, error) {
	existingJSON, err := json.Marshal(existing)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal existing status: %w", err)
	}
	incomingJSON, err := json.Marshal(incoming)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal incoming status: %w", err)
	}

	mergedJSON, err := jsonpatch.MergePatch(existingJSON, incomingJSON)
	if err != nil {
		return nil, fmt.Errorf("failed to merge statuses: %w", err)
	}

	merged := map[string]any{}
	if err := k8sjson.Unmarshal(mergedJSON, &merged); err != nil {
		return nil, fmt.Errorf("failed to unmarshal merged status: %w", err)
	}
	return merged, nil
}

func mergeConditions(existing, incoming []any) []any {
	merged := make(map[string]any)

	for _, cond := range existing {
		if condMap, ok := cond.(map[string]any); ok {
			if condType, typeOk := condMap["type"].(string); typeOk {
				merged[condType] = condMap
			}
		}
	}

	for _, cond := range incoming {
		if condMap, ok := cond.(map[string]any); ok {
			if condType, typeOk := condMap["type"].(string); typeOk {
				merged[condType] = condMap
			}
		}
	}

	types := make([]string, 0, len(merged))
	for condType := range merged {
		types = append(types, condType)
	}
	sort.Strings(types)

	result := make([]any, 0, len(merged))
	for _, condType := range types {
		result = append(result, merged[condType])
	}

	return result
}
