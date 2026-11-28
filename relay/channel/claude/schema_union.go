package claude

import (
	"encoding/json"
	"reflect"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

var claudeTopLevelUnionKeys = []string{"oneOf", "anyOf", "allOf"}

// flattenClaudeTopLevelUnion rewrites top-level schema combinators that
// Anthropic rejects while retaining every unrelated top-level keyword. A
// schema without those combinators is returned byte-for-byte.
func flattenClaudeTopLevelUnion(schema json.RawMessage) (json.RawMessage, bool, error) {
	root := gjson.ParseBytes(schema)
	flattenedKeys := make([]string, 0, len(claudeTopLevelUnionKeys))
	for _, key := range claudeTopLevelUnionKeys {
		if root.Get(key).Exists() {
			flattenedKeys = append(flattenedKeys, key)
		}
	}
	if len(flattenedKeys) == 0 {
		return schema, false, nil
	}

	propertyNames := make([]string, 0)
	propertyVariants := make(map[string][]json.RawMessage)
	addProperties := func(object gjson.Result) {
		object.Get("properties").ForEach(func(name, value gjson.Result) bool {
			propertyName := name.String()
			variants, seen := propertyVariants[propertyName]
			if !seen {
				propertyNames = append(propertyNames, propertyName)
			}
			candidate := json.RawMessage(value.Raw)
			var decodedCandidate any
			if err := common.Unmarshal(candidate, &decodedCandidate); err != nil {
				decodedCandidate = string(candidate)
			}
			duplicate := false
			for _, variant := range variants {
				var decodedVariant any
				if err := common.Unmarshal(variant, &decodedVariant); err != nil {
					decodedVariant = string(variant)
				}
				if reflect.DeepEqual(decodedVariant, decodedCandidate) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				propertyVariants[propertyName] = append(variants, candidate)
			}
			return true
		})
	}

	required := claudeSchemaStringArray(root.Get("required"))
	addProperties(root)
	for _, key := range flattenedKeys {
		var branchRequired []string
		firstBranch := true
		for _, branch := range root.Get(key).Array() {
			addProperties(branch)
			branchNames := claudeSchemaStringArray(branch.Get("required"))
			switch {
			case key == "allOf":
				branchRequired = appendClaudeSchemaMissing(branchRequired, branchNames...)
			case firstBranch:
				branchRequired = branchNames
			default:
				branchRequired = slices.DeleteFunc(branchRequired, func(name string) bool {
					return !slices.Contains(branchNames, name)
				})
			}
			firstBranch = false
		}
		required = appendClaudeSchemaMissing(required, branchRequired...)
	}

	properties := []byte{'{'}
	for index, name := range propertyNames {
		if index > 0 {
			properties = append(properties, ',')
		}
		encodedName, err := common.Marshal(name)
		if err != nil {
			return nil, false, err
		}
		properties = append(properties, encodedName...)
		properties = append(properties, ':')
		variants := propertyVariants[name]
		if len(variants) == 1 {
			properties = append(properties, variants[0]...)
		} else {
			encodedVariants, err := common.Marshal(map[string][]json.RawMessage{"anyOf": variants})
			if err != nil {
				return nil, false, err
			}
			properties = append(properties, encodedVariants...)
		}
	}
	properties = append(properties, '}')

	out := slices.Clone([]byte(schema))
	var err error
	for _, key := range flattenedKeys {
		out, err = sjson.DeleteBytes(out, key)
		if err != nil {
			return nil, false, err
		}
	}
	if out, err = sjson.SetRawBytes(out, "type", []byte(`"object"`)); err != nil {
		return nil, false, err
	}
	if out, err = sjson.SetRawBytes(out, "properties", properties); err != nil {
		return nil, false, err
	}
	if len(required) == 0 {
		out, err = sjson.DeleteBytes(out, "required")
	} else {
		var encodedRequired []byte
		if encodedRequired, err = common.Marshal(required); err == nil {
			out, err = sjson.SetRawBytes(out, "required", encodedRequired)
		}
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(out), true, nil
}

func claudeSchemaStringArray(value gjson.Result) []string {
	values := make([]string, 0)
	for _, item := range value.Array() {
		if item.Type == gjson.String {
			values = appendClaudeSchemaMissing(values, item.String())
		}
	}
	return values
}

func appendClaudeSchemaMissing(values []string, items ...string) []string {
	for _, item := range items {
		if !slices.Contains(values, item) {
			values = append(values, item)
		}
	}
	return values
}
