package openapitest

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// SceneSource reports why the scene of one kind and location does not publish a
// declared x-source list whose rows give the input's value, label and price. The spec
// is the decoded OpenAPI document.
func SceneSource(spec map[string]any, kind, location string, list, input map[string]any) error {
	path, _ := list["list"].(string)
	w, nodes := resolve(spec, kind, location, path)
	rows := w.items(nodes)
	if len(rows) == 0 {
		return fmt.Errorf("%s/%s publishes no list %s", kind, location, path)
	}
	value, _ := list["value"].(string)
	values := w.at(rows, value)
	if want := w.types([]map[string]any{input}); len(values) == 0 || !slices.Equal(w.types(values), want) {
		return fmt.Errorf("%s/%s list %s: value %q is %v, the input %v", kind, location, path, value, w.types(values), want)
	}
	labels, _ := list["label"].([]any)
	for _, label := range labels {
		field := w.items(w.at(rows, label.(string)))
		if types := w.types(field); len(types) != 1 || types[0] != "string" && types[0] != "integer" {
			return fmt.Errorf("%s/%s list %s: label %q does not resolve", kind, location, path, label)
		}
	}
	if price, ok := list["price"].(map[string]any); ok {
		field, _ := price["field"].(string)
		if !slices.Equal(w.types(w.at(rows, field)), []string{"integer"}) {
			return fmt.Errorf("%s/%s list %s: price %q is not an integer", kind, location, path, field)
		}
	}
	if entry, ok := input["additionalProperties"].(map[string]any); ok {
		current, _ := list["current"].(string)
		if got, want := w.types(w.at(rows, current)), w.types([]map[string]any{entry}); !slices.Equal(got, want) {
			return fmt.Errorf("%s/%s list %s: current %q is %v, the input %v", kind, location, path, current, got, want)
		}
	}
	return nil
}

// SceneCurrent reports why the scene of one kind and location does not publish
// an input's current value at its declared x-current path.
func SceneCurrent(spec map[string]any, kind, location, path string, input map[string]any) error {
	w, nodes := resolve(spec, kind, location, path)
	if got, want := w.types(nodes), w.types([]map[string]any{input}); !slices.Equal(got, want) {
		return fmt.Errorf("%s/%s publishes %v at %s, the input is %v", kind, location, got, path, want)
	}
	return nil
}

// resolve follows a path in the context observed at one kind and location.
func resolve(spec map[string]any, kind, location, path string) (schemaWalker, []map[string]any) {
	w := schemaWalker{spec["components"].(map[string]any)["schemas"].(map[string]any)}
	nodes := []map[string]any{{"properties": map[string]any{
		"character": map[string]any{"$ref": "#/components/schemas/CharacterSnapshot"},
		"scene":     map[string]any{"properties": map[string]any{"data": map[string]any{"anyOf": w.sceneData(kind, location)}}},
	}}}
	return w, w.at(nodes, strings.TrimPrefix(path, "/"))
}

// HasScene reports whether the spec gives a kind and location their own scene data.
func HasScene(spec map[string]any, kind, location string) bool {
	schemas := spec["components"].(map[string]any)["schemas"].(map[string]any)
	named, _ := schemaWalker{schemas}.conditions(kind, location)
	return len(named) > 0
}

type schemaWalker struct{ schemas map[string]any }

// sceneData collects the scene data schemas SceneSnapshot selects for a kind and
// location; a condition naming the location replaces the kind's catch-all.
func (w schemaWalker) sceneData(kind, location string) []any {
	named, rest := w.conditions(kind, location)
	if kind == "activity" || len(named) == 0 {
		return append(named, rest...)
	}
	return named
}

func (w schemaWalker) conditions(kind, location string) (named, rest []any) {
	for _, raw := range w.schemas["SceneSnapshot"].(map[string]any)["allOf"].([]any) {
		when := raw.(map[string]any)["if"].(map[string]any)["properties"].(map[string]any)
		then, _ := raw.(map[string]any)["then"].(map[string]any)["properties"].(map[string]any)
		data, ok := then["data"]
		if !ok || !allows(when["kind"], kind) {
			continue
		}
		if when["location_id"] == nil {
			rest = append(rest, data)
		} else if allows(when["location_id"], location) {
			named = append(named, data)
		}
	}
	return named, rest
}

func allows(raw any, value string) bool {
	schema, _ := raw.(map[string]any)
	values, _ := schema["enum"].([]any)
	return schema["const"] == value || slices.Contains(values, any(value))
}

// expand follows references and alternatives to concrete, non-null schemas.
func (w schemaWalker) expand(node map[string]any) []map[string]any {
	if ref, ok := node["$ref"].(string); ok {
		return w.expand(w.schemas[ref[strings.LastIndex(ref, "/")+1:]].(map[string]any))
	}
	out := []map[string]any{}
	if node["type"] != "null" {
		out = append(out, node)
	}
	for _, keyword := range []string{"anyOf", "oneOf", "allOf"} {
		alternatives, _ := node[keyword].([]any)
		for _, alternative := range alternatives {
			out = append(out, w.expand(alternative.(map[string]any))...)
		}
	}
	return out
}

// at follows property names and array indexes; "*" steps into every child of an array or object.
func (w schemaWalker) at(nodes []map[string]any, path string) []map[string]any {
	if path == "" {
		return nodes
	}
	for step := range strings.SplitSeq(path, "/") {
		next := []map[string]any{}
		for _, node := range nodes {
			for _, schema := range w.expand(node) {
				properties, _ := schema["properties"].(map[string]any)
				_, notIndex := strconv.ParseUint(step, 10, 32)
				if items, ok := schema["items"].(map[string]any); ok && (step == "*" || notIndex == nil) {
					next = append(next, items)
				} else if step == "*" {
					for _, child := range properties {
						next = append(next, child.(map[string]any))
					}
				} else if child, ok := properties[step].(map[string]any); ok {
					next = append(next, child)
				}
			}
		}
		nodes = next
	}
	return nodes
}

// items replaces each array by its items; any other schema is a row itself.
func (w schemaWalker) items(nodes []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, node := range nodes {
		for _, schema := range w.expand(node) {
			if items, ok := schema["items"].(map[string]any); ok {
				out = append(out, items)
			} else {
				out = append(out, schema)
			}
		}
	}
	return out
}

// types lists the distinct non-null types of the schemas.
func (w schemaWalker) types(nodes []map[string]any) []string {
	out := []string{}
	for _, node := range nodes {
		for _, schema := range w.expand(node) {
			names, ok := schema["type"].([]any)
			if !ok {
				names = []any{schema["type"]}
			}
			for _, name := range names {
				if name, ok := name.(string); ok && name != "null" && !slices.Contains(out, name) {
					out = append(out, name)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}
