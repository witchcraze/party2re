package openapitest

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"
)

// CheckPayload checks the schema constraints used by the OpenAPI contract fixtures.
func CheckPayload(schemas map[string]any, schema map[string]any, value any) error {
	if ref, ok := schema["$ref"].(string); ok {
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		target := schemas[name].(map[string]any)
		if err := CheckPayload(schemas, target, value); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if branches, ok := schema["allOf"].([]any); ok {
		for _, branch := range branches {
			if err := CheckPayload(schemas, branch.(map[string]any), value); err != nil {
				return err
			}
		}
	}
	if condition, ok := schema["if"].(map[string]any); ok && CheckPayload(schemas, condition, value) == nil {
		if consequence, ok := schema["then"].(map[string]any); ok {
			if err := CheckPayload(schemas, consequence, value); err != nil {
				return err
			}
		}
	}
	if excluded, ok := schema["not"].(map[string]any); ok && CheckPayload(schemas, excluded, value) == nil {
		return errors.New("value matches excluded schema (not)")
	}
	kind := "null"
	switch value.(type) {
	case map[string]any:
		kind = "object"
	case []any:
		kind = "array"
	case string:
		kind = "string"
	case bool:
		kind = "boolean"
	case json.Number:
		kind = "number"
		if n, ok := new(big.Rat).SetString(string(value.(json.Number))); ok && n.IsInt() {
			kind = "integer"
		}
	}
	allowed := schema["type"] == nil || schema["type"] == kind || (schema["type"] == "number" && kind == "integer")
	if types, ok := schema["type"].([]any); ok {
		for _, candidate := range types {
			allowed = allowed || candidate == kind || (candidate == "number" && kind == "integer")
		}
	}
	if !allowed {
		return fmt.Errorf("got %s, want %v", kind, schema["type"])
	}
	if expected, ok := schema["const"]; ok && !reflect.DeepEqual(expected, value) {
		return fmt.Errorf("value %v, want const %v", value, expected)
	}
	if choices, ok := schema["enum"].([]any); ok {
		found := false
		for _, choice := range choices {
			found = found || reflect.DeepEqual(choice, value)
		}
		if !found {
			return fmt.Errorf("value %v outside enum", value)
		}
	}
	switch value := value.(type) {
	case string:
		if minimum, ok := schema["minLength"].(json.Number); ok {
			length, err := minimum.Int64()
			if err != nil {
				return err
			}
			if int64(utf8.RuneCountInString(value)) < length {
				return fmt.Errorf("string violates minLength")
			}
		}
		if pattern, ok := schema["pattern"].(string); ok {
			matched, err := regexp.MatchString(pattern, value)
			if err != nil {
				return err
			}
			if !matched {
				return fmt.Errorf("string violates pattern")
			}
		}
	case map[string]any:
		if required, ok := schema["required"].([]any); ok {
			for _, key := range required {
				if _, ok := value[key.(string)]; !ok {
					return fmt.Errorf("missing required property %s", key)
				}
			}
		}
		properties, _ := schema["properties"].(map[string]any)
		for key, child := range value {
			childSchema, ok := properties[key].(map[string]any)
			if !ok {
				switch additional := schema["additionalProperties"].(type) {
				case map[string]any:
					childSchema = additional
				case bool:
					if additional {
						continue
					}
					return fmt.Errorf("undocumented property %s", key)
				default:
					continue
				}
			}
			if err := CheckPayload(schemas, childSchema, child); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	case []any:
		for _, bound := range []string{"minItems", "maxItems"} {
			if n, ok := schema[bound].(json.Number); ok {
				limit, err := n.Int64()
				if err != nil {
					return err
				}
				if bound == "minItems" && int64(len(value)) < limit || bound == "maxItems" && int64(len(value)) > limit {
					return fmt.Errorf("array violates %s", bound)
				}
			}
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for i, child := range value {
				if err := CheckPayload(schemas, items, child); err != nil {
					return fmt.Errorf("[%d]: %w", i, err)
				}
			}
		}
	case json.Number:
		n, ok := new(big.Rat).SetString(string(value))
		if !ok {
			return fmt.Errorf("invalid number %s", value)
		}
		for _, bound := range []string{"minimum", "maximum"} {
			if raw, ok := schema[bound].(json.Number); ok {
				limit, ok := new(big.Rat).SetString(string(raw))
				if !ok {
					return fmt.Errorf("invalid bound %s", raw)
				}
				if bound == "minimum" && n.Cmp(limit) < 0 || bound == "maximum" && n.Cmp(limit) > 0 {
					return fmt.Errorf("number violates %s", bound)
				}
			}
		}
	}
	for _, keyword := range []string{"anyOf", "oneOf"} {
		alternatives, ok := schema[keyword].([]any)
		if !ok {
			continue
		}
		var failures []error
		matches := 0
		for _, alternative := range alternatives {
			if err := CheckPayload(schemas, alternative.(map[string]any), value); err != nil {
				failures = append(failures, err)
			} else {
				matches++
				if keyword == "anyOf" {
					break
				}
			}
		}
		if matches == 0 {
			return fmt.Errorf("value matches no %s alternative: %w", keyword, errors.Join(failures...))
		}
		if keyword == "oneOf" && matches > 1 {
			return fmt.Errorf("value matches %d oneOf alternatives", matches)
		}
	}
	return nil
}
